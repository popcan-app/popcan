package models

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/modelhttp"
)

// What a provider can do beyond agent.Provider. Providers returns values that have all of those Supports names.
type (
	Painter interface {
		Image(ctx context.Context, model string, r ai.ImageCall) ([]byte, agent.Usage, error)
	}
	Listener interface {
		Transcribe(ctx context.Context, model string, r ai.AudioCall) (string, agent.Usage, error)
	}
	Speaker interface {
		Speak(ctx context.Context, model string, r ai.SpeechCall) (ai.Audio, agent.Usage, error)
	}
	Embedder interface {
		Embed(ctx context.Context, model string, texts []string) ([][]float64, agent.Usage, error)
	}
)

var chats = []ai.Role{ai.Agent, ai.Fast, ai.Vision}

// Supports says whether connections of a provider can do a role.
func Supports(provider string, role ai.Role) bool {
	switch provider {
	case agent.ProviderAnthropic:
		return slices.Contains(chats, role)
	case agent.ProviderOpenAI, agent.ProviderCompatible, agent.ProviderGemini:
		return slices.Contains(ai.Roles, role)
	}
	return false
}

// Providers opens a connection with its key.
func Providers(c agent.ModelConnection, apiKey string) (agent.Provider, error) {
	if apiKey == "" && c.Provider != agent.ProviderCompatible {
		return nil, agent.ErrNoKey
	}
	h := client(nil, c.BaseURL)
	switch c.Provider {
	case agent.ProviderAnthropic:
		return &agent.Anthropic{BaseURL: c.BaseURL, APIKey: apiKey, HTTP: h}, nil
	case agent.ProviderOpenAI:
		return &OpenAI{BaseURL: c.BaseURL, APIKey: apiKey, HTTP: h}, nil
	case agent.ProviderCompatible:
		if c.BaseURL == "" {
			return nil, agent.ErrNoProvider
		}
		return &OpenAI{BaseURL: c.BaseURL, APIKey: apiKey, Compatible: true, HTTP: h}, nil
	case agent.ProviderGemini:
		return &Gemini{BaseURL: c.BaseURL, APIKey: apiKey, HTTP: h}, nil
	}
	return nil, agent.ErrNoProvider
}

func client(c *http.Client, base string) *http.Client {
	if c == nil {
		return modelhttp.New(base, agent.ChatTimeout)
	}
	return c
}

func agentError(err error) error {
	for _, m := range []struct{ from, to error }{
		{modelhttp.ErrAuth, agent.ErrAuth},
		{modelhttp.ErrRate, agent.ErrRateLimited},
		{modelhttp.ErrRejected, agent.ErrRequest},
		{modelhttp.ErrAnswer, agent.ErrResponse},
		{modelhttp.ErrFailed, agent.ErrProvider},
		{modelhttp.ErrReach, agent.ErrProvider},
		{modelhttp.ErrAddress, agent.ErrProvider},
	} {
		if errors.Is(err, m.from) {
			return m.to
		}
	}
	return err
}

var audioTypes = map[string]string{"wav": "audio/wav", "mp3": "audio/mpeg", "ogg": "audio/ogg", "flac": "audio/flac", "webm": "audio/webm", "m4a": "audio/mp4"}

func textOf(r agent.Response) string {
	var b strings.Builder
	for _, c := range r.Content {
		if c.Type == agent.BlockText {
			b.WriteString(c.Text)
		}
	}
	return b.String()
}
