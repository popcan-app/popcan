package agent

import (
	"encoding/json"
	"strings"
)

// anthropicStream puts the events of one answer together to the answer they are the pieces of.
type anthropicStream struct {
	said   func(block int, text string)
	answer anthropicResponse
	blocks []*anthropicPieces
	done   bool
}

type anthropicPieces struct {
	kind   string
	fields map[string]json.RawMessage
	text   map[string]*strings.Builder
	// unknown says that a piece came that this server cannot put back in its place.
	unknown bool
}

type anthropicEvent struct {
	Type    string            `json:"type"`
	Index   int               `json:"index"`
	Message anthropicResponse `json:"message"`
	Block   json.RawMessage   `json:"content_block"`
	Delta   struct {
		Type       string `json:"type"`
		Text       string `json:"text"`
		Thinking   string `json:"thinking"`
		Signature  string `json:"signature"`
		Input      string `json:"partial_json"`
		StopReason string `json:"stop_reason"`
	} `json:"delta"`
	Usage json.RawMessage `json:"usage"`
	Error struct {
		Type string `json:"type"`
	} `json:"error"`
}

func (s *anthropicStream) event(data []byte) error {
	var e anthropicEvent
	if json.Unmarshal(data, &e) != nil {
		return ErrResponse
	}
	switch e.Type {
	case "message_start":
		s.answer.Model, s.answer.Usage = e.Message.Model, e.Message.Usage
	case "content_block_start":
		b := &anthropicPieces{text: map[string]*strings.Builder{}}
		if e.Index != len(s.blocks) || json.Unmarshal(e.Block, &b.fields) != nil || b.fields == nil {
			return ErrResponse
		}
		_ = json.Unmarshal(b.fields["type"], &b.kind)
		s.blocks = append(s.blocks, b)
		var text string
		if b.kind == "text" && json.Unmarshal(b.fields["text"], &text) == nil && text != "" {
			s.add(e.Index, "text", text)
		}
	case "content_block_delta":
		if e.Index < 0 || e.Index >= len(s.blocks) {
			return ErrResponse
		}
		switch e.Delta.Type {
		case "text_delta":
			s.add(e.Index, "text", e.Delta.Text)
		case "thinking_delta":
			s.add(e.Index, "thinking", e.Delta.Thinking)
		case "signature_delta":
			s.add(e.Index, "signature", e.Delta.Signature)
		case "input_json_delta":
			s.add(e.Index, "input", e.Delta.Input)
		default:
			s.blocks[e.Index].unknown = true
		}
	case "message_delta":
		if e.Delta.StopReason != "" {
			s.answer.StopReason = e.Delta.StopReason
		}
		if len(e.Usage) > 0 && json.Unmarshal(e.Usage, &s.answer.Usage) != nil {
			return ErrResponse
		}
	case "message_stop":
		s.done = true
	case "error":
		if e.Error.Type == "rate_limit_error" {
			return ErrRateLimited
		}
		return ErrProvider
	}
	return nil
}

func (s *anthropicStream) add(block int, field, piece string) {
	b := s.blocks[block]
	if b.text[field] == nil {
		b.text[field] = &strings.Builder{}
	}
	b.text[field].WriteString(piece)
	if s.said != nil && field == "text" && b.kind == "text" && piece != "" {
		s.said(block, piece)
	}
}

func (b *anthropicPieces) raw() (json.RawMessage, error) {
	for field, text := range b.text {
		v := json.RawMessage(text.String())
		if field != "input" || !json.Valid(v) {
			if field == "input" && text.Len() == 0 {
				continue
			}
			v, _ = json.Marshal(text.String())
		}
		b.fields[field] = v
	}
	return json.Marshal(b.fields)
}

func (s *anthropicStream) response() (Response, error) {
	if !s.done {
		return Response{}, ErrResponse
	}
	fell := -1
	for i, b := range s.blocks {
		if b.kind == "fallback" {
			fell = i
		}
	}
	for i, b := range s.blocks {
		// What the model that declined thought and called is not its successor's, and the API takes only its text back.
		if i < fell && b.kind != "text" && b.kind != "fallback" || b.unknown && b.kind != "text" {
			continue
		}
		raw, err := b.raw()
		if err != nil {
			return Response{}, ErrResponse
		}
		s.answer.Content = append(s.answer.Content, raw)
	}
	return s.answer.response()
}
