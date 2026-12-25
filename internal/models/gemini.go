package models

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/modelhttp"
	"github.com/popcan-app/popcan/internal/usage"
)

const GeminiURL = "https://generativelanguage.googleapis.com/v1beta"

// noSignature is what Google documents for a function call another model made.
const noSignature = "skip_thought_signature_validator"

// Gemini speaks generateContent, which keeps nothing at Google between calls, unlike the Interactions API's default.
type Gemini struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
	Backoff func(int) time.Duration
}

func (g *Gemini) Name() string { return agent.ProviderGemini }

func (g *Gemini) request(model, method string, v any, most int64, retry bool) (modelhttp.Request, error) {
	if g.APIKey == "" {
		return modelhttp.Request{}, agent.ErrAuth
	}
	body, err := json.Marshal(v)
	if err != nil {
		return modelhttp.Request{}, agent.ErrRequest
	}
	base := cmp.Or(strings.TrimRight(g.BaseURL, "/"), GeminiURL)
	u := base + "/models/" + url.PathEscape(strings.TrimPrefix(model, "models/")) + ":" + method
	return modelhttp.Request{URL: u, Header: map[string]string{"x-goog-api-key": g.APIKey}, Type: "application/json", Body: body, Max: most, Retry: retry}, nil
}

func (g *Gemini) post(ctx context.Context, model, method string, v any, most int64, retry bool) ([]byte, error) {
	r, err := g.request(model, method, v, most, retry)
	if err != nil {
		return nil, err
	}
	b, _, err := modelhttp.Post(ctx, client(g.HTTP, g.BaseURL), r, g.Backoff)
	return b, agent.ProviderError(err)
}

type geminiData struct {
	MIME string `json:"mimeType"`
	Data []byte `json:"data"`
}

type geminiCall struct {
	ID   string          `json:"id,omitempty"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args,omitempty"`
}

type geminiResult struct {
	ID       string            `json:"id,omitempty"`
	Name     string            `json:"name"`
	Response map[string]string `json:"response"`
}

type geminiPart struct {
	Text      string        `json:"text,omitempty"`
	Thought   bool          `json:"thought,omitempty"`
	Signature string        `json:"thoughtSignature,omitempty"`
	Inline    *geminiData   `json:"inlineData,omitempty"`
	Call      *geminiCall   `json:"functionCall,omitempty"`
	Result    *geminiResult `json:"functionResponse,omitempty"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

func geminiContents(msgs []agent.Message) []geminiContent {
	names := map[string]string{}
	out := make([]geminiContent, 0, len(msgs))
	for _, m := range msgs {
		c := geminiContent{Role: "user"}
		if m.Role == "assistant" {
			c.Role = "model"
		}
		called := false
		var pictures []geminiPart
		for _, b := range m.Content {
			switch b.Type {
			case agent.BlockText:
				if b.Text != "" {
					c.Parts = append(c.Parts, geminiPart{Text: b.Text, Signature: b.Sig})
				}
			case agent.BlockImage:
				c.Parts = append(c.Parts, geminiPart{Inline: &geminiData{MIME: b.MIME, Data: b.Data}})
			case agent.BlockToolUse:
				names[b.ID] = b.Name
				p := geminiPart{Call: &geminiCall{ID: b.ID, Name: b.Name, Args: object(b.Input)}, Signature: b.Sig}
				if !called && p.Signature == "" {
					p.Signature = noSignature
				}
				called = true
				c.Parts = append(c.Parts, p)
			case agent.BlockToolResult:
				text, ps := toolOutput(b)
				c.Parts = append(c.Parts, geminiPart{Result: &geminiResult{ID: b.ToolUseID, Name: names[b.ToolUseID], Response: map[string]string{"result": text}}})
				for _, p := range ps {
					pictures = append(pictures, geminiPart{Inline: &geminiData{MIME: p.MIME, Data: p.Data}})
				}
			}
		}
		if c.Parts = append(c.Parts, pictures...); len(c.Parts) > 0 {
			out = append(out, c)
		}
	}
	return out
}

func object(in json.RawMessage) json.RawMessage {
	if t := bytes.TrimSpace(in); len(t) > 0 && t[0] == '{' {
		return in
	}
	return json.RawMessage("{}")
}

type geminiUsage struct {
	Prompt     int64 `json:"promptTokenCount"`
	Cached     int64 `json:"cachedContentTokenCount"`
	Candidates int64 `json:"candidatesTokenCount"`
	Thoughts   int64 `json:"thoughtsTokenCount"`
}

func (u geminiUsage) usage() agent.Usage {
	cached := min(max(u.Cached, 0), max(u.Prompt, 0))
	return agent.Usage{Input: max(u.Prompt, 0) - cached, Output: min(max(u.Candidates, 0), usage.MaxTokens) + min(max(u.Thoughts, 0), usage.MaxTokens), CacheRead: cached}
}

type geminiCandidate struct {
	Content geminiContent `json:"content"`
	Finish  string        `json:"finishReason"`
}

type geminiAnswer struct {
	Model      string            `json:"modelVersion"`
	Candidates []geminiCandidate `json:"candidates"`
	Feedback   struct {
		Block string `json:"blockReason"`
	} `json:"promptFeedback"`
	Usage geminiUsage `json:"usageMetadata"`
}

func readGemini(raw []byte) (geminiAnswer, error) {
	var a geminiAnswer
	if json.Unmarshal(raw, &a) != nil || len(a.Candidates) == 0 && a.Feedback.Block == "" {
		return geminiAnswer{}, agent.ErrResponse
	}
	return a, nil
}

func (a geminiAnswer) stop() string {
	if len(a.Candidates) == 0 {
		return agent.StopRefusal
	}
	switch a.Candidates[0].Finish {
	case "MAX_TOKENS":
		return agent.StopMaxTokens
	case "SAFETY", "BLOCKLIST", "PROHIBITED_CONTENT", "SPII", "RECITATION", "IMAGE_SAFETY", "IMAGE_PROHIBITED_CONTENT", "IMAGE_RECITATION":
		return agent.StopRefusal
	}
	return agent.StopEnd
}

func (a geminiAnswer) inline(prefix string) (geminiData, error) {
	if a.stop() == agent.StopRefusal {
		return geminiData{}, ai.ErrRefused
	}
	for _, p := range a.Candidates[0].Content.Parts {
		if !p.Thought && p.Inline != nil && strings.HasPrefix(strings.ToLower(p.Inline.MIME), prefix) && len(p.Inline.Data) > 0 {
			return *p.Inline, nil
		}
	}
	return geminiData{}, agent.ErrResponse
}

func decodeGemini(raw []byte) (agent.Response, error) {
	a, err := readGemini(raw)
	if err != nil {
		return agent.Response{}, err
	}
	return a.response()
}

func (a geminiAnswer) response() (agent.Response, error) {
	out := agent.Response{Model: a.Model, Usage: a.Usage.usage(), StopReason: a.stop()}
	if len(a.Candidates) == 0 {
		return out, nil
	}
	for _, p := range a.Candidates[0].Content.Parts {
		switch {
		case p.Thought:
		case p.Call != nil:
			if p.Call.Name == "" {
				return agent.Response{}, agent.ErrResponse
			}
			out.Content = append(out.Content, agent.Block{Type: agent.BlockToolUse, ID: cmp.Or(p.Call.ID, ids.New("call_")), Name: p.Call.Name, Input: object(p.Call.Args), Sig: p.Signature})
			if out.StopReason == agent.StopEnd {
				out.StopReason = agent.StopToolUse
			}
		case p.Text != "":
			out.Content = append(out.Content, agent.Block{Type: agent.BlockText, Text: p.Text, Sig: p.Signature})
		}
	}
	return out, nil
}

func (g *Gemini) Complete(ctx context.Context, req agent.Request) (agent.Response, error) {
	config := map[string]any{"maxOutputTokens": cmp.Or(max(req.MaxTokens, 0), 16000)}
	if len(req.Schema) > 0 {
		config["responseMimeType"] = "application/json"
	}
	body := map[string]any{"contents": geminiContents(req.Messages), "generationConfig": config}
	if req.System != "" {
		body["systemInstruction"] = geminiContent{Parts: []geminiPart{{Text: req.System}}}
	}
	if len(req.Tools) > 0 {
		fns := make([]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			fns = append(fns, map[string]any{"name": t.Name, "description": t.Description, "parametersJsonSchema": t.Schema})
		}
		body["tools"] = []any{map[string]any{"functionDeclarations": fns}}
	}
	if req.Said != nil {
		return g.stream(ctx, req, body)
	}
	raw, err := g.post(ctx, req.Model, "generateContent", body, maxChatAnswer, true)
	if err != nil {
		return agent.Response{}, err
	}
	return decodeGemini(raw)
}

func said(parts ...geminiPart) []geminiContent {
	return []geminiContent{{Role: "user", Parts: parts}}
}

var geminiShapes = map[string]string{"": "1:1", "square": "1:1", "wide": "16:9", "tall": "9:16"}

func (g *Gemini) Image(ctx context.Context, model string, r ai.ImageCall) ([]byte, agent.Usage, error) {
	raw, err := g.post(ctx, model, "generateContent", map[string]any{
		"contents":         said(geminiPart{Text: r.Prompt}),
		"generationConfig": map[string]any{"responseModalities": []string{"TEXT", "IMAGE"}, "imageConfig": map[string]string{"aspectRatio": geminiShapes[r.Shape]}},
	}, maxImageAnswer, false)
	if err != nil {
		return nil, agent.Usage{}, err
	}
	a, err := readGemini(raw)
	if err != nil {
		return nil, agent.Usage{}, err
	}
	d, err := a.inline("image/")
	return d.Data, a.Usage.usage(), err
}

func (g *Gemini) Transcribe(ctx context.Context, model string, r ai.AudioCall) (string, agent.Usage, error) {
	parts := []geminiPart{{Inline: &geminiData{MIME: audioTypes[ai.AudioFormat(r.Audio)], Data: r.Audio}}}
	config := map[string]any{"maxOutputTokens": ai.MaxTokens}
	if strings.Contains(model, "transcribe") {
		languages := []string{}
		if r.Language != "" {
			languages = append(languages, r.Language)
		}
		config = map[string]any{"audioTranscriptionConfig": map[string]any{"languageCodes": languages}}
	} else {
		ask := "Write down word for word what is said in this recording, and nothing else. If nobody speaks, answer with nothing at all."
		if r.Language != "" {
			ask += " The language is " + r.Language + "."
		}
		parts = append([]geminiPart{{Text: ask}}, parts...)
	}
	raw, err := g.post(ctx, model, "generateContent", map[string]any{"contents": said(parts...), "generationConfig": config}, maxTextAnswer, false)
	if err != nil {
		return "", agent.Usage{}, err
	}
	resp, err := decodeGemini(raw)
	switch {
	case err != nil:
		return "", agent.Usage{}, err
	case resp.StopReason == agent.StopRefusal:
		return "", resp.Usage, ai.ErrRefused
	case resp.StopReason == agent.StopMaxTokens:
		return "", resp.Usage, ai.ErrCut
	}
	return textOf(resp), resp.Usage, nil
}

func (g *Gemini) Speak(ctx context.Context, model string, r ai.SpeechCall) (ai.Audio, agent.Usage, error) {
	raw, err := g.post(ctx, model, "generateContent", map[string]any{
		"contents":         said(geminiPart{Text: r.Text}),
		"generationConfig": map[string]any{"responseModalities": []string{"AUDIO"}, "speechConfig": map[string]any{"voiceConfig": map[string]string{"voice": cmp.Or(r.Voice, "Kore")}}},
	}, maxImageAnswer, false)
	if err != nil {
		return ai.Audio{}, agent.Usage{}, err
	}
	a, err := readGemini(raw)
	if err != nil {
		return ai.Audio{}, agent.Usage{}, err
	}
	d, err := a.inline("audio/")
	if err != nil {
		return ai.Audio{}, a.Usage.usage(), err
	}
	if kind, params, err := mime.ParseMediaType(d.MIME); err == nil && kind == "audio/l16" && ai.AudioFormat(d.Data) == "" {
		rate, _ := strconv.Atoi(params["rate"])
		d.Data = wav(d.Data, rate)
	}
	format := ai.AudioFormat(d.Data)
	if format == "" {
		return ai.Audio{}, a.Usage.usage(), agent.ErrResponse
	}
	return ai.Audio{Format: format, Data: d.Data}, a.Usage.usage(), nil
}

// wav puts a header before 16-bit mono samples.
func wav(pcm []byte, rate int) []byte {
	if rate < 8000 || rate > 96000 {
		rate = 24000
	}
	b := make([]byte, 0, 44+len(pcm))
	b = append(b, "RIFF"...)
	b = binary.LittleEndian.AppendUint32(b, uint32(36+len(pcm)))
	b = append(b, "WAVEfmt "...)
	b = binary.LittleEndian.AppendUint32(b, 16)
	b = binary.LittleEndian.AppendUint16(b, 1)
	b = binary.LittleEndian.AppendUint16(b, 1)
	b = binary.LittleEndian.AppendUint32(b, uint32(rate))
	b = binary.LittleEndian.AppendUint32(b, uint32(rate*2))
	b = binary.LittleEndian.AppendUint16(b, 2)
	b = binary.LittleEndian.AppendUint16(b, 16)
	b = append(b, "data"...)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(pcm)))
	return append(b, pcm...)
}

func (g *Gemini) Embed(ctx context.Context, model string, texts []string) ([][]float64, agent.Usage, error) {
	name := "models/" + strings.TrimPrefix(model, "models/")
	reqs := make([]any, 0, len(texts))
	for _, t := range texts {
		reqs = append(reqs, map[string]any{"model": name, "content": geminiContent{Parts: []geminiPart{{Text: t}}}})
	}
	raw, err := g.post(ctx, model, "batchEmbedContents", map[string]any{"requests": reqs}, maxEmbedAnswer, false)
	if err != nil {
		return nil, agent.Usage{}, err
	}
	return decodeGeminiVectors(raw, len(texts))
}

func decodeGeminiVectors(raw []byte, n int) ([][]float64, agent.Usage, error) {
	var r struct {
		Embeddings []struct {
			Values []float64 `json:"values"`
		} `json:"embeddings"`
		Usage geminiUsage `json:"usageMetadata"`
	}
	if json.Unmarshal(raw, &r) != nil || len(r.Embeddings) != n {
		return nil, agent.Usage{}, agent.ErrResponse
	}
	out := make([][]float64, 0, n)
	for _, e := range r.Embeddings {
		out = append(out, e.Values)
	}
	if !vectors(out) {
		return nil, agent.Usage{}, agent.ErrResponse
	}
	return out, r.Usage.usage(), nil
}
