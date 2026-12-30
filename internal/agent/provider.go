package agent

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/popcan-app/popcan/internal/modelhttp"
	"github.com/popcan-app/popcan/internal/usage"
)

var (
	ErrAuth        = errors.New("agent: the provider rejected the API key")
	ErrRateLimited = errors.New("agent: the provider is rate limiting")
	ErrProvider    = errors.New("agent: the provider failed")
	ErrRequest     = errors.New("agent: the provider rejected the request")
	ErrResponse    = errors.New("agent: the provider sent an invalid response")
)

// ProviderError turns an error of modelhttp into the agent's own; others pass unchanged.
func ProviderError(err error) error {
	for _, m := range []struct{ from, to error }{
		{modelhttp.ErrAuth, ErrAuth},
		{modelhttp.ErrRate, ErrRateLimited},
		{modelhttp.ErrRejected, ErrRequest},
		{modelhttp.ErrAnswer, ErrResponse},
		{modelhttp.ErrFailed, ErrProvider},
		{modelhttp.ErrReach, ErrProvider},
		{modelhttp.ErrAddress, ErrProvider},
	} {
		if errors.Is(err, m.from) {
			return m.to
		}
	}
	return err
}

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
	// From is the API client that wrote the text; models get it framed as such.
	From string `json:"from,omitempty"`
	// Said names a message of Popcan itself in the chat of an app, a serverapps.SetupWord. The owner did not write it.
	Said string `json:"said,omitempty"`
	// Packet is what Popcan knows of the app of a setup, for the agent alone.
	Packet bool `json:"packet,omitempty"`
	// Sig is what a provider wants back unchanged with this block; the others ignore it.
	Sig string `json:"sig,omitempty"`
	// Card is shown to the owner and never sent to a model.
	Card *ChatCard `json:"card,omitempty"`
	// Reply is what the owner sees of a text that tells the model about their answer; models get the text.
	Reply *OwnerReply `json:"reply,omitempty"`
	// File is an attachment of the message; models get what withFiles makes of it.
	File *ChatFile `json:"file,omitempty"`
}

// OwnerReply is an answer of the owner to a question of the agent, empty when they did not want to answer.
type OwnerReply struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

const (
	BlockText       = "text"
	BlockToolUse    = "tool_use"
	BlockToolResult = "tool_result"
	BlockImage      = "image"
	BlockOpaque     = "opaque"
	BlockFile       = "file"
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
	// Said asks the provider to answer in pieces and gets each piece of text as it comes, with the number of the text it
	// belongs to. What Complete returns is the same with it; after an error the pieces are all there is.
	Said func(block int, text string)
}

// NoCache is the CacheTTL of a call whose prompt will not come again.
const NoCache = "off"

type Usage struct {
	Input      int64
	Output     int64
	CacheRead  int64
	CacheWrite int64
}

// Trusted keeps what a provider claims within bounds, so no number of its can make a call free.
func (u Usage) Trusted() Usage {
	n := func(v int64) int64 { return min(max(v, 0), usage.MaxTokens) }
	return Usage{Input: n(u.Input), Output: n(u.Output), CacheRead: n(u.CacheRead), CacheWrite: n(u.CacheWrite)}
}

func (u Usage) Total() int64 { return u.Input + u.Output + u.CacheRead + u.CacheWrite }

const imageTokens = 1500

// EstimateTokens is a rough count for texts of n bytes together.
func EstimateTokens(n int) int64 { return int64(n/4 + 1) }

func size(blocks []Block) (bytes, images int) {
	for _, b := range blocks {
		n, i := size(b.Content)
		bytes, images = bytes+n+len(b.Text)+len(b.Input), images+i
		if b.Type == BlockImage {
			images++
		}
	}
	return bytes, images
}

// Estimate is what the request should use as input.
func (r Request) Estimate() int64 {
	n, images := len(r.System), 0
	for _, t := range r.Tools {
		n += len(t.Description) + len(t.Schema)
	}
	for _, m := range r.Messages {
		b, i := size(m.Content)
		n, images = n+b, images+i
	}
	return EstimateTokens(n) + int64(images)*imageTokens
}

// Spent is what the answer to req counts for: what the provider reports, or an estimate when it reports nothing.
func (r Response) Spent(req Request) Usage {
	if u := r.Usage.Trusted(); u.Total() > 0 {
		return u
	}
	n, images := size(r.Content)
	return Usage{Input: req.Estimate(), Output: EstimateTokens(n) + int64(images)*imageTokens}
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

// ModelLister is a Provider that says which of the models it offers for a key a chat starts with.
type ModelLister interface {
	FirstModel(ctx context.Context) (string, error)
}
