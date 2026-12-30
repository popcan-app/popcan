// Package ai is what skills and the router of models agree on: the roles, the calls and their limits.
package ai

import (
	"context"
	"encoding/json"
	"errors"
)

type Role string

const (
	Agent     Role = "agent"
	Fast      Role = "fast"
	Vision    Role = "vision"
	Image     Role = "image"
	STT       Role = "stt"
	TTS       Role = "tts"
	Embedding Role = "embedding"
)

var Roles = []Role{Agent, Fast, Vision, Image, STT, TTS, Embedding}

var (
	ErrInvalid    = errors.New("ai: invalid call")
	ErrTooLarge   = errors.New("ai: the call is over a limit")
	ErrUnset      = errors.New("ai: no model is set for this role; the owner picks one under Agents, models and tools in Settings")
	ErrExternal   = errors.New("ai: the default agent runs on the owner's plan, which skills may not use; the owner picks a model for this role under Agents, models and tools in Settings")
	ErrConsent    = errors.New("ai: the owner has not allowed skills to send data to external models; the switch is under Agents, models and tools in Settings")
	ErrBudget     = errors.New("ai: today's token budget is used up")
	ErrKey        = errors.New("ai: the API key of this role's connection cannot be read; the owner connects the model again")
	ErrAuth       = errors.New("ai: the provider rejected the API key")
	ErrBusy       = errors.New("ai: the provider is rate limiting; try again later")
	ErrRejected   = errors.New("ai: the provider rejected the request; check that the model of this role exists and can do this")
	ErrFailed     = errors.New("ai: the provider failed or cannot be reached")
	ErrAnswer     = errors.New("ai: the provider sent an answer that cannot be used")
	ErrRefused    = errors.New("ai: the model declined")
	ErrCut        = errors.New("ai: the answer reached the token limit before it was complete; raise maxTokens or send less")
	ErrTimeout    = errors.New("ai: the model did not answer in time")
	ErrShape      = errors.New("ai: the answer does not match the schema, also after a second try")
	ErrSecret     = errors.New("ai: the recording or a parameter holds a secret and was not sent")
	ErrStorage    = errors.New("ai: storage failure")
	ErrAssignment = errors.New("ai: this connection cannot do this role")
)

// Public are the errors whose text a skill and its author may read.
var Public = []error{
	ErrInvalid, ErrTooLarge, ErrUnset, ErrExternal, ErrConsent, ErrBudget, ErrKey, ErrAuth, ErrBusy, ErrRejected, ErrFailed, ErrAnswer,
	ErrRefused, ErrCut, ErrTimeout, ErrShape, ErrSecret, ErrStorage, ErrAssignment,
}

const (
	MaxPrompt     = 200_000
	MaxSystem     = 20_000
	MaxSchema     = 32 << 10
	MaxImages     = 8
	MaxImageBytes = 8 << 20
	MaxTokens     = 8192
	DefaultTokens = 2048
	MaxDrawing    = 8000
	MaxSpeech     = 2000
	MaxAudio      = 2_900_000
	MaxTexts      = 64
	MaxEmbedText  = 20_000
	MaxDimensions = 4096
	MaxParam      = 40
)

// Caller is who asks: a skill, or Popcan itself with a consent of its own.
type Caller struct {
	Skill string
	// Popcan names the part of the server that asks, such as "calls"; its tokens count for the model only.
	Popcan string
	// Connection is used where the role has none of its own.
	Connection string
	// Consent replaces the owner's consent for skills. It is asked before every request, for local models too.
	Consent func(ctx context.Context, local bool) bool
}

type Picture struct {
	MIME string
	Data []byte
}

type TextCall struct {
	Role      Role
	System    string
	Prompt    string
	Images    []Picture
	MaxTokens int
}

type ExtractCall struct {
	TextCall
	Schema json.RawMessage
}

type ImageCall struct {
	Prompt string
	// Shape is square, wide or tall.
	Shape string
}

type AudioCall struct {
	Audio    []byte
	Language string
}

type SpeechCall struct {
	Text  string
	Voice string
	// After is the language of the text before this one. It decides where the text alone does not.
	After string
	// WAV asks for 16-bit PCM WAV, for a caller that plays the sound itself instead of handing it to a browser.
	WAV bool
}

type Audio struct {
	Format string
	Data   []byte
	// Language is what Popcan's own speech read the text in, empty from a model.
	Language string
}

// Local is Popcan's own speech on this server. It answers for STT and TTS while the owner has given the role to no model.
type Local interface {
	Ready(ctx context.Context, role Role) bool
	Transcribe(ctx context.Context, r AudioCall) (string, error)
	// Listen writes down sound of 16 kHz while it is still coming. partial gets all words so far each time there are more.
	Listen(ctx context.Context, language string, partial func(string)) (Listening, error)
	Speak(ctx context.Context, r SpeechCall) (Audio, error)
}

// Listening is one phrase on its way. Audio never waits; End gives the final words and Close drops them.
type Listening interface {
	Audio(pcm []int16)
	End(ctx context.Context) (string, error)
	Close()
}

// Service makes the calls of skills. The int64 is the tokens the call counted for. Everything it answers is untrusted.
type Service interface {
	Text(ctx context.Context, c Caller, r TextCall) (string, int64, error)
	Extract(ctx context.Context, c Caller, r ExtractCall) (json.RawMessage, int64, error)
	Image(ctx context.Context, c Caller, r ImageCall) ([]byte, int64, error)
	Transcribe(ctx context.Context, c Caller, r AudioCall) (string, int64, error)
	Speak(ctx context.Context, c Caller, r SpeechCall) (Audio, int64, error)
	Embed(ctx context.Context, c Caller, texts []string) ([][]float64, int64, error)
}

func name(s string) bool {
	if len(s) > MaxParam {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

func (r TextCall) Check() error {
	switch {
	case r.Role != Agent && r.Role != Fast && r.Role != Vision:
		return ErrInvalid
	case r.Prompt == "" || r.MaxTokens < 0 || r.Role == Vision && len(r.Images) == 0:
		return ErrInvalid
	case len(r.Prompt) > MaxPrompt || len(r.System) > MaxSystem || r.MaxTokens > MaxTokens || len(r.Images) > MaxImages:
		return ErrTooLarge
	}
	for _, p := range r.Images {
		if len(p.Data) > MaxImageBytes {
			return ErrTooLarge
		}
	}
	return nil
}

func (r ImageCall) Check() error {
	switch {
	case r.Prompt == "" || r.Shape != "" && r.Shape != "square" && r.Shape != "wide" && r.Shape != "tall":
		return ErrInvalid
	case len(r.Prompt) > MaxDrawing:
		return ErrTooLarge
	}
	return nil
}

func (r AudioCall) Check() error {
	switch {
	case !name(r.Language) || AudioFormat(r.Audio) == "":
		return ErrInvalid
	case len(r.Audio) > MaxAudio:
		return ErrTooLarge
	}
	return nil
}

func (r SpeechCall) Check() error {
	switch {
	case r.Text == "" || !name(r.Voice) || !name(r.After):
		return ErrInvalid
	case len(r.Text) > MaxSpeech:
		return ErrTooLarge
	}
	return nil
}

func CheckTexts(texts []string) error {
	if len(texts) == 0 {
		return ErrInvalid
	}
	if len(texts) > MaxTexts {
		return ErrTooLarge
	}
	total := 0
	for _, t := range texts {
		if t == "" {
			return ErrInvalid
		}
		if total += len(t); len(t) > MaxEmbedText || total > MaxPrompt {
			return ErrTooLarge
		}
	}
	return nil
}

// AudioFormat reads the kind of a recording from its first bytes; "" is none the providers take.
func AudioFormat(b []byte) string {
	at := func(i int, s string) bool { return len(b) >= i+len(s) && string(b[i:i+len(s)]) == s }
	switch {
	case at(0, "RIFF") && at(8, "WAVE"):
		return "wav"
	case at(0, "ID3"), len(b) > 3 && b[0] == 0xff && b[1]&0xe6 == 0xe2:
		return "mp3"
	case at(0, "OggS"):
		return "ogg"
	case at(0, "fLaC"):
		return "flac"
	case at(0, "\x1a\x45\xdf\xa3"):
		return "webm"
	case at(4, "ftyp"):
		return "m4a"
	}
	return ""
}
