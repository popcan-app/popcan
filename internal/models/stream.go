package models

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/modelhttp"
)

const maxStreamedCalls = 256

type openAIPiece struct {
	Model   string `json:"model"`
	Choices []struct {
		Index  int    `json:"index"`
		Finish string `json:"finish_reason"`
		Delta  struct {
			Content   string `json:"content"`
			Refusal   string `json:"refusal"`
			ToolCalls []struct {
				Index int `json:"index"`
				openAICall
			} `json:"tool_calls"`
		} `json:"delta"`
	} `json:"choices"`
	Usage *openAIUsage    `json:"usage"`
	Error json.RawMessage `json:"error"`
}

type openAIStream struct {
	said          func(block int, text string)
	model, finish string
	usage         openAIUsage
	text, refusal strings.Builder
	calls         []*streamedCall
	done          bool
}

type streamedCall struct {
	index    int
	id, name string
	args     strings.Builder
}

func (s *openAIStream) event(data []byte) error {
	if string(data) == "[DONE]" {
		s.done = true
		return nil
	}
	var p openAIPiece
	if json.Unmarshal(data, &p) != nil {
		return agent.ErrResponse
	}
	if len(p.Error) > 0 && string(p.Error) != "null" {
		return agent.ErrProvider
	}
	if p.Model != "" {
		s.model = p.Model
	}
	if p.Usage != nil {
		s.usage = *p.Usage
	}
	for _, c := range p.Choices {
		if c.Index != 0 {
			continue
		}
		if c.Finish != "" {
			s.finish, s.done = c.Finish, true
		}
		s.say(&s.text, 0, c.Delta.Content)
		s.say(&s.refusal, 1, c.Delta.Refusal)
		for _, t := range c.Delta.ToolCalls {
			call := s.call(t.Index, t.ID)
			if call == nil {
				return agent.ErrResponse
			}
			if call.name == "" {
				call.name = t.Function.Name
			}
			call.args.WriteString(t.Function.Arguments)
		}
	}
	return nil
}

func (s *openAIStream) say(to *strings.Builder, block int, text string) {
	if text != "" {
		to.WriteString(text)
		s.said(block, text)
	}
}

// call finds the call a piece belongs to. Some servers give all calls the same index and tell them apart by id only.
func (s *openAIStream) call(index int, id string) *streamedCall {
	for _, c := range slices.Backward(s.calls) {
		if c.index != index {
			continue
		}
		if id == "" || c.id == "" || c.id == id {
			if c.id == "" {
				c.id = id
			}
			return c
		}
		break
	}
	if len(s.calls) >= maxStreamedCalls {
		return nil
	}
	c := &streamedCall{index: index, id: id}
	s.calls = append(s.calls, c)
	return c
}

func (s *openAIStream) response() (agent.Response, error) {
	if !s.done {
		return agent.Response{}, agent.ErrResponse
	}
	text, refusal := s.text.String(), s.refusal.String()
	c := openAIChoice{Finish: s.finish}
	c.Message.Content, c.Message.Refusal = &text, &refusal
	for _, t := range s.calls {
		call := openAICall{ID: t.id}
		call.Function.Name, call.Function.Arguments = t.name, t.args.String()
		c.Message.ToolCalls = append(c.Message.ToolCalls, call)
	}
	return openAIAnswer{Model: s.model, Choices: []openAIChoice{c}, Usage: s.usage}.response()
}

func (o *OpenAI) stream(ctx context.Context, req agent.Request) (agent.Response, error) {
	body := o.chat(req)
	body["stream"], body["stream_options"] = true, map[string]any{"include_usage": true}
	b, err := json.Marshal(body)
	if err != nil {
		return agent.Response{}, agent.ErrRequest
	}
	r, err := o.request("/chat/completions", "application/json", b, maxChatAnswer, true)
	if err != nil {
		return agent.Response{}, err
	}
	s := &openAIStream{said: req.Said}
	whole, err := modelhttp.Stream(ctx, client(o.HTTP, o.BaseURL), r, o.Backoff, s.event)
	switch {
	case err != nil:
		return agent.Response{}, agent.ProviderError(err)
	case whole != nil:
		return decodeOpenAIChat(whole)
	}
	return s.response()
}

type geminiStream struct {
	said   func(block int, text string)
	answer geminiAnswer
}

func (s *geminiStream) event(data []byte) error {
	var p struct {
		geminiAnswer
		Usage *geminiUsage    `json:"usageMetadata"`
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(data, &p) != nil {
		return agent.ErrResponse
	}
	if len(p.Error) > 0 && string(p.Error) != "null" {
		return agent.ErrProvider
	}
	a := &s.answer
	if p.Model != "" {
		a.Model = p.Model
	}
	if p.Usage != nil {
		a.Usage = *p.Usage
	}
	if p.Feedback.Block != "" {
		a.Feedback = p.Feedback
	}
	if len(p.Candidates) == 0 {
		return nil
	}
	if len(a.Candidates) == 0 {
		a.Candidates = make([]geminiCandidate, 1)
	}
	c, got := &a.Candidates[0], p.Candidates[0]
	if got.Finish != "" {
		c.Finish = got.Finish
	}
	for _, part := range got.Content.Parts {
		s.add(c, part)
	}
	return nil
}

func plainText(p geminiPart) bool { return !p.Thought && p.Call == nil && p.Inline == nil }

func (s *geminiStream) add(c *geminiCandidate, p geminiPart) {
	if p.Thought {
		return
	}
	if n := len(c.Content.Parts); plainText(p) && n > 0 && plainText(c.Content.Parts[n-1]) && c.Content.Parts[n-1].Signature == "" {
		last := &c.Content.Parts[n-1]
		last.Text += p.Text
		last.Signature = p.Signature
	} else {
		c.Content.Parts = append(c.Content.Parts, p)
	}
	if plainText(p) && p.Text != "" {
		s.said(len(c.Content.Parts)-1, p.Text)
	}
}

func (s *geminiStream) response() (agent.Response, error) {
	a := s.answer
	if a.Feedback.Block == "" && (len(a.Candidates) == 0 || a.Candidates[0].Finish == "") {
		return agent.Response{}, agent.ErrResponse
	}
	return a.response()
}

func (g *Gemini) stream(ctx context.Context, req agent.Request, body any) (agent.Response, error) {
	r, err := g.request(req.Model, "streamGenerateContent?alt=sse", body, maxChatAnswer, true)
	if err != nil {
		return agent.Response{}, err
	}
	s := &geminiStream{said: req.Said}
	whole, err := modelhttp.Stream(ctx, client(g.HTTP, g.BaseURL), r, g.Backoff, s.event)
	switch {
	case err != nil:
		return agent.Response{}, agent.ProviderError(err)
	case whole != nil:
		return decodeGemini(whole)
	}
	return s.response()
}
