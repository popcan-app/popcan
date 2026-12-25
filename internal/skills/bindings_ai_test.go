package skills

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/store"
)

type spyAI struct {
	texts  []ai.TextCall
	calls  int
	tokens int64
	image  []byte
	err    error
	by     ai.Caller
}

func (s *spyAI) took(c ai.Caller) (int64, error) { s.calls++; s.by = c; return s.tokens, s.err }

func (s *spyAI) Text(_ context.Context, c ai.Caller, r ai.TextCall) (string, int64, error) {
	s.texts = append(s.texts, r)
	n, err := s.took(c)
	return "ok", n, err
}

func (s *spyAI) Extract(_ context.Context, c ai.Caller, r ai.ExtractCall) (json.RawMessage, int64, error) {
	s.texts = append(s.texts, r.TextCall)
	n, err := s.took(c)
	return json.RawMessage(`{"a":1}`), n, err
}

func (s *spyAI) Image(_ context.Context, c ai.Caller, _ ai.ImageCall) ([]byte, int64, error) {
	n, err := s.took(c)
	return s.image, n, err
}

func (s *spyAI) Transcribe(_ context.Context, c ai.Caller, _ ai.AudioCall) (string, int64, error) {
	n, err := s.took(c)
	return "said", n, err
}

func (s *spyAI) Speak(_ context.Context, c ai.Caller, _ ai.SpeechCall) (ai.Audio, int64, error) {
	n, err := s.took(c)
	return ai.Audio{Format: "mp3", Data: []byte("ID3")}, n, err
}

func (s *spyAI) Embed(_ context.Context, c ai.Caller, texts []string) ([][]float64, int64, error) {
	n, err := s.took(c)
	return make([][]float64, len(texts)), n, err
}

func bigPNG(t *testing.T, side int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, side, side/2))
	img.Set(1, 1, color.White)
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func aiAssets(t *testing.T) *assets.Service {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc, err := assets.New(filepath.Join(t.TempDir(), "assets"), st.Q, func() time.Time { return time.Unix(10, 0) })
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestAIModule(t *testing.T) {
	t.Parallel()
	spy := &spyAI{image: bigPNG(t, 64)}
	store := aiAssets(t)
	m := aiModule(spy, store, "greenleaf", "skill:greenleaf")
	for name, f := range m {
		if f.Need != "ai" {
			t.Errorf("ai.%s needs %q", name, f.Need)
		}
	}
	call := func(fn string, arg any) (any, error) { return m[fn].Call(t.Context(), []any{arg}) }

	if out, err := call("text", map[string]any{"prompt": "hi"}); err != nil || out != "ok" || spy.texts[0].Role != ai.Fast || spy.by.Skill != "greenleaf" {
		t.Fatal(out, err, spy)
	}
	ref, err := call("image", map[string]any{"prompt": "a can", "shape": "wide"})
	if err != nil || !strings.HasPrefix(ref.(string), assets.Prefix) {
		t.Fatal(ref, err)
	}
	large := base64.StdEncoding.EncodeToString(append(bigPNG(t, maxAISide+32), "trailing secret metadata"...))
	if _, err := call("vision", map[string]any{"prompt": "what is it", "image": ref, "images": []any{map[string]any{"format": "png", "data": large}}}); err != nil {
		t.Fatal(err)
	}
	last := spy.texts[len(spy.texts)-1]
	if last.Role != ai.Vision || len(last.Images) != 2 {
		t.Fatalf("%+v", last)
	}
	for _, p := range last.Images {
		cfg, kind, err := image.DecodeConfig(bytes.NewReader(p.Data))
		if err != nil || kind != "jpeg" || p.MIME != "image/jpeg" || max(cfg.Width, cfg.Height) > maxAISide || bytes.Contains(p.Data, []byte("metadata")) {
			t.Fatal(cfg, kind, err)
		}
	}
	if _, err := call("extract", map[string]any{"schema": map[string]any{"type": "object"}, "image": ref}); err != nil || spy.texts[len(spy.texts)-1].Role != ai.Vision {
		t.Fatal(err)
	}
	if out, err := call("transcribe", map[string]any{"audio": base64.StdEncoding.EncodeToString([]byte("ID3 and on"))}); err != nil || out != "said" {
		t.Fatal(out, err)
	}
	if out, err := call("speak", map[string]any{"text": "hi"}); err != nil || out.(map[string]any)["data"] != base64.StdEncoding.EncodeToString([]byte("ID3")) {
		t.Fatal(out, err)
	}
	if out, err := call("embed", "one"); err != nil || string(out.(json.RawMessage)) != "[null]" {
		t.Fatal(out, err)
	}

	before := spy.calls
	for name, bad := range map[string]struct {
		fn  string
		arg any
	}{
		"no argument object": {"text", "hi"},
		"an address":         {"text", map[string]any{"prompt": "x", "baseUrl": "http://10.0.0.1"}},
		"a key":              {"text", map[string]any{"prompt": "x", "apiKey": "k"}},
		"a model":            {"image", map[string]any{"prompt": "x", "model": "m"}},
		"a role of another":  {"text", map[string]any{"prompt": "x", "role": "image"}},
		"vision as text":     {"text", map[string]any{"prompt": "x", "role": "vision"}},
		"no schema":          {"extract", map[string]any{"input": "x"}},
		"no picture":         {"vision", map[string]any{"prompt": "x"}},
		"not a picture":      {"vision", map[string]any{"prompt": "x", "image": "aGVsbG8="}},
		"a picture's path":   {"vision", map[string]any{"prompt": "x", "image": "asset:../../etc/passwd"}},
		"not audio":          {"transcribe", map[string]any{"audio": "aGVsbG8="}},
		"not base64":         {"transcribe", map[string]any{"audio": "%%%"}},
		"numbers":            {"embed", []any{1, 2}},
	} {
		if _, err := call(bad.fn, bad.arg); !errors.Is(err, scripthost.ErrScript) && !errors.Is(err, scripthost.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if spy.calls != before {
		t.Error("a bad call reached the models")
	}
	spy.err = ai.ErrConsent
	if _, err := call("text", map[string]any{"prompt": "x"}); !errors.Is(err, scripthost.ErrScript) || !strings.Contains(err.Error(), "the owner has not allowed") {
		t.Error(err)
	}
	spy.err = errors.New("dial tcp 10.0.0.9: refused, key sk-1")
	if _, err := call("text", map[string]any{"prompt": "x"}); err == nil || strings.Contains(err.Error(), "sk-1") {
		t.Error(err)
	}
	if _, err := aiModule(nil, nil, "x", "x")["text"].Call(t.Context(), []any{map[string]any{"prompt": "x"}}); !errors.Is(err, scripthost.ErrScript) {
		t.Error(err)
	}
}

func TestAICapsPerRun(t *testing.T) {
	t.Parallel()
	text := []any{map[string]any{"prompt": "x"}}
	spy := &spyAI{image: bigPNG(t, 8)}
	store := aiAssets(t)
	m := aiModule(spy, store, "s", "skill:s")
	for range MaxAIDrawings {
		if _, err := m["image"].Call(t.Context(), text); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m["image"].Call(t.Context(), text); !errors.Is(err, scripthost.ErrTooLarge) {
		t.Fatal(err)
	}
	for range MaxAICalls - MaxAIDrawings {
		if _, err := m["text"].Call(t.Context(), text); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m["text"].Call(t.Context(), text); !errors.Is(err, scripthost.ErrTooLarge) || spy.calls != MaxAICalls {
		t.Fatal(spy.calls, err)
	}
	spy = &spyAI{tokens: MaxAITokens, err: ai.ErrShape}
	m = aiModule(spy, store, "s", "skill:s")
	_, _ = m["text"].Call(t.Context(), text)
	if _, err := m["embed"].Call(t.Context(), []any{"x"}); !errors.Is(err, scripthost.ErrTooLarge) || spy.calls != 1 {
		t.Fatal("failed calls are free for a run:", spy.calls, err)
	}
	if _, err := aiModule(spy, store, "s", "skill:s")["text"].Call(t.Context(), text); errors.Is(err, scripthost.ErrTooLarge) {
		t.Fatal("the next run starts with the use of the last")
	}
}

func TestATapeKeepsNoPrompt(t *testing.T) {
	t.Parallel()
	arg := map[string]any{"prompt": "kim@example.com owes 12", "input": "letter", "image": "QUJD", "role": "fast", "maxTokens": 5}
	for _, fn := range []string{"text", "extract", "vision", "image", "transcribe", "speak"} {
		got := string(maskArgs("ai."+fn, []any{arg}, nil))
		if strings.Contains(got, "kim@") || strings.Contains(got, "letter") || strings.Contains(got, "QUJD") || !strings.Contains(got, `"role":"fast"`) {
			t.Errorf("%s: %s", fn, got)
		}
		if got == string(maskArgs("ai."+fn, []any{map[string]any{"prompt": "another", "role": "fast"}}, nil)) {
			t.Errorf("%s: a replay would not see another prompt", fn)
		}
	}
	if got := string(maskArgs("ai.embed", []any{[]any{"kim@example.com"}}, nil)); strings.Contains(got, "kim@") {
		t.Error(got)
	}
}

func FuzzAIFixtures(f *testing.F) {
	for _, s := range []string{aiFixtureShape, `{}`, `null`, `{"text":[{"answer":"a"}]}`, `{"text":[{"when":"x"}]}`, `{"text":{}}`, `{"embed":[{"answer":[1,2]}]}`, `{"image":[{"answer":"x"}]}`, `{"a":1} {}`} {
		f.Add(s, "hello")
	}
	f.Fuzz(func(t *testing.T, raw, prompt string) {
		m := testAIModule(scripthost.Files{aiFixtures: raw})
		out, err := m["text"].Call(t.Context(), []any{map[string]any{"prompt": prompt}})
		if _, ok := out.(string); err == nil && !ok {
			t.Fatalf("%T", out)
		}
		out, err = m["image"].Call(t.Context(), []any{map[string]any{"prompt": prompt}})
		if err == nil {
			if _, ok := assets.ParseRef(out.(string)); !ok {
				t.Fatal(out)
			}
		}
		_, _ = m["embed"].Call(t.Context(), []any{prompt})
		_, _ = m["extract"].Call(t.Context(), []any{map[string]any{"input": prompt, "schema": map[string]any{"type": "object"}}})
	})
}
