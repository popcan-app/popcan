package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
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
)

var fallbackModels = []string{"claude-sonnet-5-5", "claude-opus-5-5", "claude-opus-5", "claude-fable-5-1", "claude-fable-5-2"}

type Anthropic struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
	Retries int
	Backoff func(attempt int) time.Duration
}

func (a *Anthropic) Name() string { return "anthropic" }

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

func encodeBlock(b Block) any {
	if len(b.Raw) > 0 {
		return b.Raw
	}
	switch b.Type {
	case BlockText:
		return anthropicBlock{Type: "text", Text: b.Text}
	case BlockToolUse:
		in := b.Input
		if t := bytes.TrimSpace(in); len(t) == 0 || t[0] != '{' {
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
}

type anthropicResponse struct {
	Model      string            `json:"model"`
	StopReason string            `json:"stop_reason"`
	Content    []json.RawMessage `json:"content"`
	Usage      struct {
		Input      int64 `json:"input_tokens"`
		Output     int64 `json:"output_tokens"`
		CacheRead  int64 `json:"cache_read_input_tokens"`
		CacheWrite int64 `json:"cache_creation_input_tokens"`
	} `json:"usage"`
}

func (a *Anthropic) body(req Request) ([]byte, bool, error) {
	ar := anthropicRequest{Model: req.Model, MaxTokens: req.MaxTokens, System: req.System, Messages: make([]anthropicMessage, 0, len(req.Messages))}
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

func retryable(code int) bool {
	return code == http.StatusTooManyRequests || code == 529 || code >= 500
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
	retries := a.Retries
	switch {
	case retries == 0 || retries > 5:
		retries = 2
	case retries < 0:
		retries = 0
	}
	for attempt := 0; ; attempt++ {
		if err := modelhttp.Check(ctx); err != nil {
			return Response{}, err
		}
		hr, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/messages", bytes.NewReader(body))
		if err != nil {
			return Response{}, ErrRequest
		}
		hr.Header.Set("content-type", "application/json")
		hr.Header.Set("x-api-key", a.APIKey)
		hr.Header.Set("anthropic-version", AnthropicVersion)
		if fallback {
			hr.Header.Set("anthropic-beta", fallbackBeta)
		}
		resp, err := client.Do(hr)
		if err != nil {
			if ctx.Err() != nil {
				return Response{}, ctx.Err()
			}
			if attempt < retries && a.wait(ctx, attempt, "") == nil {
				continue
			}
			return Response{}, ErrProvider
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
		_ = resp.Body.Close()
		if err != nil || len(raw) > maxResponseBytes {
			return Response{}, ErrResponse
		}
		switch {
		case resp.StatusCode == http.StatusOK:
			return decodeResponse(raw)
		case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
			return Response{}, ErrAuth
		case retryable(resp.StatusCode):
			if attempt < retries && a.wait(ctx, attempt, resp.Header.Get("retry-after")) == nil {
				continue
			}
			if resp.StatusCode == http.StatusTooManyRequests {
				return Response{}, ErrRateLimited
			}
			return Response{}, fmt.Errorf("%w: status %d", ErrProvider, resp.StatusCode)
		default:
			return Response{}, fmt.Errorf("%w: status %d", ErrRequest, resp.StatusCode)
		}
	}
}

func (a *Anthropic) wait(ctx context.Context, attempt int, retryAfter string) error {
	d := time.Duration(1<<attempt) * time.Second
	if a.Backoff != nil {
		d = a.Backoff(attempt)
	}
	if s, err := strconv.Atoi(retryAfter); err == nil && s >= 0 && a.Backoff == nil {
		d = time.Duration(min(s, 30)) * time.Second
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
