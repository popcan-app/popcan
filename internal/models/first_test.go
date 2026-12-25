package models

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agent"
)

func lister(t *testing.T, provider, url string) agent.ModelLister {
	t.Helper()
	switch provider {
	case agent.ProviderAnthropic:
		return &agent.Anthropic{BaseURL: url, APIKey: canaryKey, Backoff: now}
	case agent.ProviderGemini:
		return &Gemini{BaseURL: url, APIKey: canaryKey, Backoff: now}
	}
	return &OpenAI{BaseURL: url, APIKey: canaryKey, Compatible: provider == agent.ProviderCompatible, Backoff: now}
}

func openAIList(ids ...string) string {
	return `{"data":[{"id":"` + strings.Join(ids, `"},{"id":"`) + `"}]}`
}

func geminiList(ids ...string) string {
	return `{"models":[{"name":"models/` + strings.Join(ids, `"},{"name":"models/`) + `"}]}`
}

func TestTheFirstModelComesFromWhatTheProviderLists(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		provider, body string
		status         int
		want           string
		err            error
	}{
		"anthropic, the usual one":   {agent.ProviderAnthropic, openAIList("claude-opus-9", "claude-sonnet-5-5"), 200, "claude-sonnet-5-5", nil},
		"anthropic, a newer sonnet":  {agent.ProviderAnthropic, `{"data":[{"id":"claude-opus-9","created_at":"2028-01-01T00:00:00Z"},{"id":"claude-sonnet-7","created_at":"2027-01-01T00:00:00Z"},{"id":"claude-sonnet-8","created_at":"2027-06-01T00:00:00Z"}]}`, 200, "claude-sonnet-8", nil},
		"anthropic, no sonnet":       {agent.ProviderAnthropic, openAIList("claude-opus-9"), 200, "claude-opus-9", nil},
		"anthropic, nothing":         {agent.ProviderAnthropic, `{"data":[]}`, 200, "", agent.ErrPickModel},
		"anthropic, a wrong key":     {agent.ProviderAnthropic, `{}`, 401, "", agent.ErrAuth},
		"openai, the newest plain":   {agent.ProviderOpenAI, openAIList("gpt-4o", "gpt-5.2", "gpt-5.10", "gpt-5.10-mini", "gpt-6-audio", "text-embedding-3", "gpt-5.10-2026-01-01"), 200, "gpt-5.10", nil},
		"openai, only others":        {agent.ProviderOpenAI, openAIList("whisper-1"), 200, "", agent.ErrPickModel},
		"openai, a wrong key":        {agent.ProviderOpenAI, `{}`, 401, "", agent.ErrAuth},
		"openai, down":               {agent.ProviderOpenAI, `{}`, 503, "", agent.ErrProvider},
		"openai, no JSON":            {agent.ProviderOpenAI, `<html>`, 200, "", agent.ErrResponse},
		"gemini, flash before pro":   {agent.ProviderGemini, geminiList("gemini-3-pro", "gemini-2.5-flash", "gemini-3-flash", "gemini-3.5-flash-image", "gemini-9-flash-preview"), 200, "gemini-3-flash", nil},
		"gemini, only pro":           {agent.ProviderGemini, geminiList("gemini-3-pro", "embedding-001"), 200, "gemini-3-pro", nil},
		"gemini, a wrong key":        {agent.ProviderGemini, `{}`, 400, "", agent.ErrAuth},
		"own server, its one model":  {agent.ProviderCompatible, openAIList("qwen3:8b"), 200, "qwen3:8b", nil},
		"own server, several models": {agent.ProviderCompatible, openAIList("qwen3:8b", "whisper"), 200, "", agent.ErrPickModel},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if b, _ := io.ReadAll(r.Body); r.Method != http.MethodGet || len(b) > 0 || !strings.HasSuffix(r.URL.Path, "/models") || strings.Contains(r.URL.String(), canaryKey) {
					t.Errorf("%s %s with %d bytes", r.Method, r.URL, len(b))
				}
				if !strings.Contains(r.Header.Get("Authorization")+r.Header.Get("x-api-key")+r.Header.Get("x-goog-api-key"), canaryKey) {
					t.Error("no key")
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			got, err := lister(t, tc.provider, srv.URL).FirstModel(t.Context())
			if got != tc.want || !errors.Is(err, tc.err) {
				t.Fatalf("%q %v", got, err)
			}
		})
	}
}
