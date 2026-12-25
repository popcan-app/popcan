package models

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/modelhttp"
)

const OpenAIURL = "https://api.openai.com/v1"

const (
	maxChatAnswer  = 16 << 20
	maxImageAnswer = 24 << 20
	maxTextAnswer  = 4 << 20
	maxEmbedAnswer = 24 << 20
)

// OpenAI speaks OpenAI's HTTP API, to OpenAI itself or to a server that copies it.
type OpenAI struct {
	BaseURL    string
	APIKey     string
	Compatible bool
	HTTP       *http.Client
	Backoff    func(int) time.Duration
}

func (o *OpenAI) Name() string {
	if o.Compatible {
		return agent.ProviderCompatible
	}
	return agent.ProviderOpenAI
}

func (o *OpenAI) request(path, kind string, body []byte, most int64, retry bool) (modelhttp.Request, error) {
	if o.APIKey == "" && !o.Compatible {
		return modelhttp.Request{}, agent.ErrAuth
	}
	base := cmp.Or(strings.TrimRight(o.BaseURL, "/"), OpenAIURL)
	h := map[string]string{}
	if o.APIKey != "" {
		h["Authorization"] = "Bearer " + o.APIKey
	}
	return modelhttp.Request{URL: base + path, Header: h, Type: kind, Body: body, Max: most, Retry: retry}, nil
}

func (o *OpenAI) post(ctx context.Context, path, kind string, body []byte, most int64, retry bool) ([]byte, error) {
	r, err := o.request(path, kind, body, most, retry)
	if err != nil {
		return nil, err
	}
	b, _, err := modelhttp.Post(ctx, client(o.HTTP, o.BaseURL), r, o.Backoff)
	return b, agent.ProviderError(err)
}

func (o *OpenAI) postJSON(ctx context.Context, path string, v any, most int64, retry bool) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, agent.ErrRequest
	}
	return o.post(ctx, path, "application/json", b, most, retry)
}

type openAICall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type openAIMessage struct {
	Role       string       `json:"role"`
	Content    any          `json:"content"`
	ToolCalls  []openAICall `json:"tool_calls,omitempty"`
	ToolCallID string       `json:"tool_call_id,omitempty"`
}

type openAIPart struct {
	Type     string     `json:"type"`
	Text     string     `json:"text,omitempty"`
	ImageURL *openAIURL `json:"image_url,omitempty"`
}

type openAIURL struct {
	URL string `json:"url"`
}

func openAIImage(mime string, data []byte) openAIPart {
	return openAIPart{Type: "image_url", ImageURL: &openAIURL{URL: "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)}}
}

// openAIMessages: results of tools may hold text only, so their pictures follow in a message of the user.
func openAIMessages(m agent.Message) []openAIMessage {
	if m.Role == "assistant" {
		out := openAIMessage{Role: "assistant"}
		var text strings.Builder
		for _, b := range m.Content {
			switch b.Type {
			case agent.BlockText:
				text.WriteString(b.Text)
			case agent.BlockToolUse:
				c := openAICall{ID: b.ID, Type: "function"}
				c.Function.Name, c.Function.Arguments = b.Name, cmp.Or(string(b.Input), "{}")
				out.ToolCalls = append(out.ToolCalls, c)
			}
		}
		if text.Len() > 0 {
			out.Content = text.String()
		}
		if out.Content == nil && len(out.ToolCalls) == 0 {
			return nil
		}
		return []openAIMessage{out}
	}
	var out []openAIMessage
	var parts []openAIPart
	for _, b := range m.Content {
		switch b.Type {
		case agent.BlockText:
			parts = append(parts, openAIPart{Type: "text", Text: b.Text})
		case agent.BlockImage:
			parts = append(parts, openAIImage(b.MIME, b.Data))
		case agent.BlockToolResult:
			text, pictures := toolOutput(b)
			out = append(out, openAIMessage{Role: "tool", ToolCallID: b.ToolUseID, Content: text})
			for _, p := range pictures {
				parts = append(parts, openAIImage(p.MIME, p.Data))
			}
		}
	}
	if len(parts) > 0 {
		out = append(out, openAIMessage{Role: "user", Content: parts})
	}
	return out
}

func toolOutput(b agent.Block) (string, []agent.Block) {
	var text []string
	var pictures []agent.Block
	for _, c := range b.Content {
		switch c.Type {
		case agent.BlockText:
			text = append(text, c.Text)
		case agent.BlockImage:
			pictures = append(pictures, c)
		}
	}
	out := strings.Join(text, "\n")
	if len(pictures) > 0 {
		out = strings.TrimSpace(out + "\n(pictures follow)")
	}
	if b.IsError {
		out = "Error: " + out
	}
	return out, pictures
}

func (o *OpenAI) chat(req agent.Request) map[string]any {
	msgs := []openAIMessage{}
	if req.System != "" {
		msgs = append(msgs, openAIMessage{Role: "system", Content: req.System})
	}
	for _, m := range req.Messages {
		msgs = append(msgs, openAIMessages(m)...)
	}
	limit := "max_completion_tokens"
	if o.Compatible {
		limit = "max_tokens"
	}
	body := map[string]any{"model": req.Model, "messages": msgs, limit: cmp.Or(max(req.MaxTokens, 0), 16000)}
	if len(req.Tools) > 0 {
		tools := make([]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			tools = append(tools, map[string]any{"type": "function", "function": map[string]any{"name": t.Name, "description": t.Description, "parameters": t.Schema}})
		}
		body["tools"] = tools
	}
	if len(req.Schema) > 0 {
		body["response_format"] = map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": "answer", "schema": req.Schema, "strict": false}}
	}
	return body
}

// openAIUsage has one name per API; some servers fill in both.
type openAIUsage struct {
	Prompt     int64 `json:"prompt_tokens"`
	Completion int64 `json:"completion_tokens"`
	Details    struct {
		Cached int64 `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	Input  int64 `json:"input_tokens"`
	Output int64 `json:"output_tokens"`
}

func (u openAIUsage) usage() agent.Usage {
	cached := min(max(u.Details.Cached, 0), max(u.Prompt, 0))
	return agent.Usage{Input: max(u.Prompt, u.Input, 0) - cached, Output: max(u.Completion, u.Output, 0), CacheRead: cached}
}

type openAIAnswer struct {
	Model   string         `json:"model"`
	Choices []openAIChoice `json:"choices"`
	Usage   openAIUsage    `json:"usage"`
}

type openAIChoice struct {
	Finish  string `json:"finish_reason"`
	Message struct {
		Content   *string      `json:"content"`
		Refusal   *string      `json:"refusal"`
		ToolCalls []openAICall `json:"tool_calls"`
	} `json:"message"`
}

func decodeOpenAIChat(raw []byte) (agent.Response, error) {
	var r openAIAnswer
	if json.Unmarshal(raw, &r) != nil || len(r.Choices) == 0 {
		return agent.Response{}, agent.ErrResponse
	}
	return r.response()
}

func (r openAIAnswer) response() (agent.Response, error) {
	c := r.Choices[0]
	out := agent.Response{Model: r.Model, Usage: r.Usage.usage(), StopReason: agent.StopEnd}
	switch c.Finish {
	case "length":
		out.StopReason = agent.StopMaxTokens
	case "content_filter":
		out.StopReason = agent.StopRefusal
	}
	if t := c.Message.Content; t != nil && *t != "" {
		out.Content = append(out.Content, agent.Block{Type: agent.BlockText, Text: *t})
	}
	if t := c.Message.Refusal; t != nil && *t != "" {
		out.StopReason = agent.StopRefusal
		out.Content = append(out.Content, agent.Block{Type: agent.BlockText, Text: *t})
	}
	for _, t := range c.Message.ToolCalls {
		if t.ID == "" || t.Function.Name == "" {
			return agent.Response{}, agent.ErrResponse
		}
		out.Content = append(out.Content, agent.Block{Type: agent.BlockToolUse, ID: t.ID, Name: t.Function.Name, Input: arguments(t.Function.Arguments)})
		if out.StopReason == agent.StopEnd {
			out.StopReason = agent.StopToolUse
		}
	}
	return out, nil
}

// arguments a model wrote may be no JSON at all; then the tool gets them as one string and says what it wants instead.
func arguments(s string) json.RawMessage {
	if strings.TrimSpace(s) == "" {
		return json.RawMessage("{}")
	}
	if json.Valid([]byte(s)) {
		return json.RawMessage(s)
	}
	b, _ := json.Marshal(s)
	return b
}

func (o *OpenAI) Complete(ctx context.Context, req agent.Request) (agent.Response, error) {
	if req.Said != nil {
		resp, err := o.stream(ctx, req)
		if !o.Compatible || !errors.Is(err, agent.ErrRequest) {
			return resp, err
		}
		// Some servers refuse a stream, or one with its usage.
	}
	raw, err := o.postJSON(ctx, "/chat/completions", o.chat(req), maxChatAnswer, true)
	if err != nil {
		return agent.Response{}, err
	}
	return decodeOpenAIChat(raw)
}

var openAISizes = map[string]string{"": "1024x1024", "square": "1024x1024", "wide": "1536x1024", "tall": "1024x1536"}

func (o *OpenAI) Image(ctx context.Context, model string, r ai.ImageCall) ([]byte, agent.Usage, error) {
	body := map[string]any{"model": model, "prompt": r.Prompt, "n": 1, "size": openAISizes[r.Shape]}
	if o.Compatible {
		body["response_format"] = "b64_json"
	}
	raw, err := o.postJSON(ctx, "/images/generations", body, maxImageAnswer, false)
	if err != nil {
		return nil, agent.Usage{}, err
	}
	return decodeOpenAIImage(raw)
}

func decodeOpenAIImage(raw []byte) ([]byte, agent.Usage, error) {
	var out struct {
		Data []struct {
			B64 []byte `json:"b64_json"`
		} `json:"data"`
		Usage openAIUsage `json:"usage"`
	}
	if json.Unmarshal(raw, &out) != nil || len(out.Data) == 0 || len(out.Data[0].B64) == 0 {
		return nil, agent.Usage{}, agent.ErrResponse
	}
	return out.Data[0].B64, out.Usage.usage(), nil
}

func (o *OpenAI) Transcribe(ctx context.Context, model string, r ai.AudioCall) (string, agent.Usage, error) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	format := ai.AudioFormat(r.Audio)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="file"; filename="audio.`+format+`"`)
	h.Set("Content-Type", audioTypes[format])
	part, err := w.CreatePart(h)
	if err == nil {
		_, err = part.Write(r.Audio)
	}
	fields := [][2]string{{"model", model}, {"response_format", "json"}}
	if r.Language != "" {
		fields = append(fields, [2]string{"language", r.Language})
	}
	for _, f := range fields {
		if err == nil {
			err = w.WriteField(f[0], f[1])
		}
	}
	if err != nil || w.Close() != nil {
		return "", agent.Usage{}, agent.ErrRequest
	}
	raw, err := o.post(ctx, "/audio/transcriptions", w.FormDataContentType(), b.Bytes(), maxTextAnswer, false)
	if err != nil {
		return "", agent.Usage{}, err
	}
	return decodeOpenAITranscript(raw)
}

func decodeOpenAITranscript(raw []byte) (string, agent.Usage, error) {
	var out struct {
		Text  *string     `json:"text"`
		Usage openAIUsage `json:"usage"`
	}
	if json.Unmarshal(raw, &out) != nil || out.Text == nil {
		return "", agent.Usage{}, agent.ErrResponse
	}
	return *out.Text, out.Usage.usage(), nil
}

// Speak asks a compatible server for WAV, the one format they all have.
func (o *OpenAI) Speak(ctx context.Context, model string, r ai.SpeechCall) (ai.Audio, agent.Usage, error) {
	format := "mp3"
	if o.Compatible || r.WAV {
		format = "wav"
	}
	raw, err := o.postJSON(ctx, "/audio/speech", map[string]any{"model": model, "input": r.Text, "voice": cmp.Or(r.Voice, "alloy"), "response_format": format}, ai.MaxAudio, false)
	if err != nil {
		return ai.Audio{}, agent.Usage{}, err
	}
	got := ai.AudioFormat(raw)
	if got == "" {
		return ai.Audio{}, agent.Usage{}, agent.ErrResponse
	}
	return ai.Audio{Format: got, Data: raw}, agent.Usage{}, nil
}

func (o *OpenAI) Embed(ctx context.Context, model string, texts []string) ([][]float64, agent.Usage, error) {
	raw, err := o.postJSON(ctx, "/embeddings", map[string]any{"model": model, "input": texts, "encoding_format": "float"}, maxEmbedAnswer, false)
	if err != nil {
		return nil, agent.Usage{}, err
	}
	return decodeOpenAIVectors(raw, len(texts))
}

func decodeOpenAIVectors(raw []byte, n int) ([][]float64, agent.Usage, error) {
	var r struct {
		Data []struct {
			Index  int       `json:"index"`
			Vector []float64 `json:"embedding"`
		} `json:"data"`
		Usage openAIUsage `json:"usage"`
	}
	if json.Unmarshal(raw, &r) != nil || len(r.Data) != n {
		return nil, agent.Usage{}, agent.ErrResponse
	}
	out := make([][]float64, n)
	for _, d := range r.Data {
		if d.Index < 0 || d.Index >= n || out[d.Index] != nil {
			return nil, agent.Usage{}, agent.ErrResponse
		}
		out[d.Index] = d.Vector
	}
	if !vectors(out) {
		return nil, agent.Usage{}, agent.ErrResponse
	}
	return out, r.Usage.usage(), nil
}

// vectors of one answer have one length.
func vectors(vs [][]float64) bool {
	return len(vs) > 0 && len(vs[0]) > 0 && len(vs[0]) <= ai.MaxDimensions && !slices.ContainsFunc(vs, func(v []float64) bool { return len(v) != len(vs[0]) })
}
