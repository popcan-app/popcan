package agent

import (
	"context"
	"encoding/json"
	"errors"
)

var (
	ErrAuth        = errors.New("agent: the provider rejected the API key")
	ErrRateLimited = errors.New("agent: the provider is rate limiting")
	ErrProvider    = errors.New("agent: the provider failed")
	ErrRequest     = errors.New("agent: the provider rejected the request")
	ErrResponse    = errors.New("agent: the provider sent an invalid response")
)

type Block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"toolUseId,omitempty"`
	IsError   bool            `json:"isError,omitempty"`
	Content   []Block         `json:"content,omitempty"`
	MIME      string          `json:"mime,omitempty"`
	Data      []byte          `json:"data,omitempty"`
	Raw       json.RawMessage `json:"raw,omitempty"`
	// Sig is what a provider wants back unchanged with this block; the others ignore it.
	Sig string `json:"sig,omitempty"`
	// Card is shown to the owner and never sent to a model.
	Card *ChatCard `json:"card,omitempty"`
}

const (
	BlockText       = "text"
	BlockToolUse    = "tool_use"
	BlockToolResult = "tool_result"
	BlockImage      = "image"
	BlockOpaque     = "opaque"
)

type Message struct {
	Role    string  `json:"role"`
	Content []Block `json:"content"`
}

type ToolDef struct {
	Name        string
	Description string
	Schema      json.RawMessage
}

type Request struct {
	Model     string
	System    string
	Messages  []Message
	Tools     []ToolDef
	MaxTokens int
	CacheTTL  string
	// Schema asks for an answer that is JSON of this shape, where the provider has a mode for it. Nothing promises the
	// answer fits, so the prompt still says which shape, and the caller checks.
	Schema json.RawMessage
}

// NoCache is the CacheTTL of a call whose prompt will not come again.
const NoCache = "off"

type Usage struct {
	Input      int64
	Output     int64
	CacheRead  int64
	CacheWrite int64
}

const (
	StopEnd       = "end_turn"
	StopToolUse   = "tool_use"
	StopMaxTokens = "max_tokens"
	StopRefusal   = "refusal"
)

type Response struct {
	Content    []Block
	StopReason string
	Usage      Usage
	Model      string
}

type Provider interface {
	Name() string
	Complete(ctx context.Context, req Request) (Response, error)
}
