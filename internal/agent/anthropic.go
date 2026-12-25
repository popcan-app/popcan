package agent

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/modelhttp"
)

const (
	AnthropicURL     = "https://api.anthropic.com"
	AnthropicVersion = "2026-10-21"
	fallbackBeta     = "server-side-fallback-2026-07-01"
	maxResponseBytes = 16 << 20
	ChatTimeout      = 10 * time.Minute
	maxModelList     = 4 << 20
	firstModel       = "claude-sonnet-5-5"
)

var fallbackModels = []string{"claude-sonnet-5-5", "claude-opus-5-5", "claude-opus-5", "claude-fable-5-1", "claude-fable-5-2"}

type Anthropic struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
	Backoff func(attempt int) time.Duration
}

func (a *Anthropic) Name() string { return "anthropic" }

// FirstModel takes firstModel when the key opens it, else the newest Sonnet, else the newest model of all.
func (a *Anthropic) FirstModel(ctx context.Context) (string, error) {
	if a.APIKey == "" {
		return "", ErrAuth
	}
	base := cmp.Or(strings.TrimRight(a.BaseURL, "/"), AnthropicURL)
	c := a.HTTP
	if c == nil {
		c = modelhttp.New(a.BaseURL, ChatTimeout)
	}
	b, err := modelhttp.Get(ctx, c, modelhttp.Request{URL: base + "/v1/models?limit=1000", Header: map[string]string{"x-api-key": a.APIKey, "anthropic-version": AnthropicVersion}, Max: maxModelList, Retry: true}, a.Backoff)
	if err != nil {
		return "", ProviderError(err)
	}
	var out struct {
		Data []struct {
			ID      string    `json:"id"`
			Created time.Time `json:"created_at"`
		} `json:"data"`
	}
	if json.Unmarshal(b, &out) != nil {
		return "", ErrResponse
	}
	best, sonnet, at := "", false, time.Time{}
	for _, m := range out.Data {
		if m.ID == firstModel {
			return firstModel, nil
		}
		if !strings.HasPrefix(m.ID, "claude-") {
			continue
		}
		isSonnet := strings.HasPrefix(m.ID, "claude-sonnet-")
		if best == "" || isSonnet && !sonnet || isSonnet == sonnet && m.Created.After(at) {
			best, sonnet, at = m.ID, isSonnet, m.Created
		}
	}
	if best == "" {
		return "", ErrPickModel
	}
	return best, nil
}

type anthropicSource struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type"`
	Data      []byte `json:"data"`
}

type anthropicBlock struct {
	Type      string           `json:"type"`
	Text      string           `json:"text,omitempty"`
	ID        string           `json:"id,omitempty"`
	Name      string           `json:"name,omitempty"`
	Input     json.RawMessage  `json:"input,omitempty"`
	ToolUseID string           `json:"tool_use_id,omitempty"`
	IsError   bool             `json:"is_error,omitempty"`
	Content   []any            `json:"content,omitempty"`
	Source    *anthropicSource `json:"source,omitempty"`
}

// callID keeps to the letters Anthropic takes; other providers name their calls as they like.
func callID(id string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			return r
		}
		return '_'
	}, id)
}

func isObject(in json.RawMessage) bool {
	t := bytes.TrimSpace(in)
	return len(t) > 0 && t[0] == '{'
}

func encodeBlock(b Block) any {
	if len(b.Raw) > 0 && (b.Type != BlockToolUse || isObject(b.Input)) {
		return b.Raw
	}
	switch b.Type {
	case BlockText:
		return anthropicBlock{Type: "text", Text: b.Text}
	case BlockToolUse:
		in := b.Input
		if !isObject(in) {
			in = json.RawMessage("{}")
		}
		return anthropicBlock{Type: "tool_use", ID: callID(b.ID), Name: b.Name, Input: in}
	case BlockImage:
		return anthropicBlock{Type: "image", Source: &anthropicSource{Type: "base64", MediaType: b.MIME, Data: b.Data}}
	case BlockToolResult:
		content := make([]any, 0, len(b.Content))
		for _, c := range b.Content {
			content = append(content, encodeBlock(c))
		}
		return anthropicBlock{Type: "tool_result", ToolUseID: callID(b.ToolUseID), IsError: b.IsError, Content: content}
	}
	return anthropicBlock{Type: "text", Text: b.Text}
}

type anthropicTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type anthropicMessage struct {
	Role    string `json:"role"`
	Content []any  `json:"content"`
}

type cacheControl struct {
	Type string `json:"type"`
	TTL  string `json:"ttl,omitempty"`
}

type anthropicRequest struct {
	Model        string             `json:"model"`
	MaxTokens    int                `json:"max_tokens"`
	System       string             `json:"system,omitempty"`
	Messages     []anthropicMessage `json:"messages"`
	Tools        []anthropicTool    `json:"tools,omitempty"`
	CacheControl *cacheControl      `json:"cache_control,omitempty"`
	Fallbacks    string             `json:"fallbacks,omitempty"`
	Stream       bool               `json:"stream,omitempty"`
}

type anthropicUsage struct {
	Input      int64 `json:"input_tokens"`
	Output     int64 `json:"output_tokens"`
	CacheRead  int64 `json:"cache_read_input_tokens"`
	CacheWrite int64 `json:"cache_creation_input_tokens"`
}

type anthropicResponse struct {
	Model      string            `json:"model"`
	StopReason string            `json:"stop_reason"`
	Content    []json.RawMessage `json:"content"`
	Usage      anthropicUsage    `json:"usage"`
}

func (a *Anthropic) body(req Request) ([]byte, bool, error) {
	ar := anthropicRequest{Model: req.Model, MaxTokens: req.MaxTokens, System: req.System, Stream: req.Said != nil, Messages: make([]anthropicMessage, 0, len(req.Messages))}
	if req.CacheTTL != NoCache {
		ar.CacheControl = &cacheControl{Type: "ephemeral"}
	}
	if req.CacheTTL == "1h" {
		ar.CacheControl.TTL = "1h"
	}
	if ar.MaxTokens <= 0 {
		ar.MaxTokens = 16000
	}
	fallback := slices.Contains(fallbackModels, req.Model)
	if fallback {
		ar.Fallbacks = "default"
	}
	for _, m := range req.Messages {
		am := anthropicMessage{Role: m.Role, Content: make([]any, 0, len(m.Content))}
		for _, b := range m.Content {
			am.Content = append(am.Content, encodeBlock(b))
		}
		ar.Messages = append(ar.Messages, am)
	}
	for _, t := range req.Tools {
		ar.Tools = append(ar.Tools, anthropicTool{Name: t.Name, Description: t.Description, InputSchema: t.Schema})
	}
	b, err := json.Marshal(ar)
	return b, fallback, err
}

func decodeResponse(raw []byte) (Response, error) {
	var ar anthropicResponse
	if err := json.Unmarshal(raw, &ar); err != nil {
		return Response{}, ErrResponse
	}
	return ar.response()
}

func (ar anthropicResponse) response() (Response, error) {
	out := Response{StopReason: ar.StopReason, Model: ar.Model, Usage: Usage{Input: ar.Usage.Input, Output: ar.Usage.Output, CacheRead: ar.Usage.CacheRead, CacheWrite: ar.Usage.CacheWrite}}
	for _, c := range ar.Content {
		var ab anthropicBlock
		if err := json.Unmarshal(c, &ab); err != nil {
			return Response{}, ErrResponse
		}
		b := Block{Type: BlockOpaque, Raw: c}
		switch ab.Type {
		case "text":
			b.Type, b.Text = BlockText, ab.Text
		case "tool_use":
			if ab.ID == "" || ab.Name == "" {
				return Response{}, ErrResponse
			}
			b.Type, b.ID, b.Name, b.Input = BlockToolUse, ab.ID, ab.Name, ab.Input
		}
		out.Content = append(out.Content, b)
	}
	return out, nil
}

func (a *Anthropic) Complete(ctx context.Context, req Request) (Response, error) {
	if a.APIKey == "" {
		return Response{}, ErrAuth
	}
	body, fallback, err := a.body(req)
	if err != nil {
		return Response{}, ErrRequest
	}
	base := strings.TrimRight(a.BaseURL, "/")
	if base == "" {
		base = AnthropicURL
	}
	client := a.HTTP
	if client == nil {
		client = modelhttp.New(a.BaseURL, ChatTimeout)
	}
	h := map[string]string{"x-api-key": a.APIKey, "anthropic-version": AnthropicVersion}
	if fallback {
		h["anthropic-beta"] = fallbackBeta
	}
	hr := modelhttp.Request{URL: base + "/v1/messages", Header: h, Type: "application/json", Body: body, Max: maxResponseBytes, Retry: true}
	var raw []byte
	st := anthropicStream{said: req.Said}
	if req.Said == nil {
		raw, _, err = modelhttp.Post(ctx, client, hr, a.Backoff)
	} else {
		raw, err = modelhttp.Stream(ctx, client, hr, a.Backoff, st.event)
	}
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return Response{}, ErrProvider
	}
	if err != nil {
		return Response{}, ProviderError(err)
	}
	if req.Said != nil && raw == nil {
		return st.response()
	}
	return decodeResponse(raw)
}
