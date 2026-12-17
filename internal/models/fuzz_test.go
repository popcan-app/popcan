package models

import (
	"encoding/json"
	"testing"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/ai"
)

func checkUsage(t *testing.T, u agent.Usage) {
	t.Helper()
	if u.Input < 0 || u.Output < 0 || u.CacheRead < 0 || u.CacheWrite < 0 {
		t.Fatalf("negative usage %+v", u)
	}
}

func checkResponse(t *testing.T, r agent.Response, err error) {
	t.Helper()
	if err != nil {
		return
	}
	checkUsage(t, r.Usage)
	for _, b := range r.Content {
		if b.Type == agent.BlockToolUse && (b.ID == "" || b.Name == "" || !json.Valid(b.Input)) {
			t.Fatalf("%+v", b)
		}
	}
}

func FuzzOpenAIChat(f *testing.F) {
	d := dialects()[1]
	for _, s := range []string{d.text, d.tool, d.refusal, d.cut, `{"choices":[{"message":{"tool_calls":[{"id":"a","function":{"name":"b","arguments":"{"}}]}}],"usage":{"prompt_tokens":-4,"prompt_tokens_details":{"cached_tokens":9}}}`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		r, err := decodeOpenAIChat(raw)
		checkResponse(t, r, err)
	})
}

func FuzzGemini(f *testing.F) {
	d := dialects()[3]
	for _, s := range []string{d.text, d.tool, d.refusal, d.cut, d.media[ai.Image], d.media[ai.TTS], `{"candidates":[{"content":{"parts":[{"functionCall":{"name":"a","args":[1]}}]}}]}`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		r, err := decodeGemini(raw)
		checkResponse(t, r, err)
		if a, err := readGemini(raw); err == nil {
			if got, err := a.inline("image/"); err == nil && len(got.Data) == 0 {
				t.Fatal("an empty picture")
			}
		}
	})
}

func FuzzOpenAIMedia(f *testing.F) {
	d := dialects()[1]
	for _, s := range d.media {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		if b, u, err := decodeOpenAIImage(raw); err == nil {
			checkUsage(t, u)
			if len(b) == 0 {
				t.Fatal("an empty picture")
			}
		}
		if _, u, err := decodeOpenAITranscript(raw); err == nil {
			checkUsage(t, u)
		}
	})
}

func FuzzVectors(f *testing.F) {
	f.Add([]byte(dialects()[1].media[ai.Embedding]), 2)
	f.Add([]byte(dialects()[3].media[ai.Embedding]), 2)
	f.Add([]byte(`{"data":[{"index":0,"embedding":[1]},{"index":0,"embedding":[2]}]}`), 2)
	f.Fuzz(func(t *testing.T, raw []byte, n int) {
		if n < 1 || n > ai.MaxTexts {
			return
		}
		for _, decode := range []func([]byte, int) ([][]float64, agent.Usage, error){decodeOpenAIVectors, decodeGeminiVectors} {
			vs, u, err := decode(raw, n)
			if err != nil {
				continue
			}
			checkUsage(t, u)
			if len(vs) != n || len(vs[0]) == 0 || len(vs[0]) > ai.MaxDimensions {
				t.Fatal(len(vs))
			}
			for _, v := range vs {
				if len(v) != len(vs[0]) {
					t.Fatal("uneven vectors")
				}
			}
		}
	})
}

func FuzzFit(f *testing.F) {
	for _, s := range []string{`{"total":1}`, "```json\n{\"total\": 2.5}\n```", "```", `{"total":"x"}`, `Here: {"total":1}`, `{"total":1}{"total":2}`} {
		f.Add(s)
	}
	schema := json.RawMessage(`{"type":"object","properties":{"total":{"type":"number"}},"required":["total"],"additionalProperties":false}`)
	f.Fuzz(func(t *testing.T, text string) {
		raw, err := fit(schema, text)
		if err != nil {
			return
		}
		var v map[string]float64
		if json.Unmarshal(raw, &v) != nil || len(v) != 1 {
			t.Fatalf("%q passed as %s", text, raw)
		}
	})
}
