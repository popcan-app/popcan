package models

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/ai"
)

const canaryKey = "key-canary-71f2"

// dialect is how one provider writes the same conversation.
type dialect struct {
	name   string
	header string
	open   func(url string) agent.Provider
	// answers of the fake server
	text, tool, refusal, cut string
	usage                    agent.Usage
	// parts a request with the tool's result must hold
	result []string
	schema string
	media  map[ai.Role]string
	// parts of the requests for media
	sent map[ai.Role][]string
}

func now(int) time.Duration { return 0 }

var (
	samplePNG = []byte("\x89PNG\r\n\x1a\nnot really")
	sampleWAV = wav(bytes.Repeat([]byte{1, 2}, 40), 16000)
)

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func dialects() []dialect {
	openText := `{"model":"m-1","choices":[{"finish_reason":"stop","message":{"content":"hello"}}],"usage":{"prompt_tokens":12,"completion_tokens":3,"prompt_tokens_details":{"cached_tokens":2}}}`
	openAI := dialect{
		header:  "Authorization",
		text:    openText,
		tool:    `{"choices":[{"finish_reason":"tool_calls","message":{"content":null,"tool_calls":[{"id":"c1","type":"function","function":{"name":"look","arguments":"{\"q\":1}"}}]}}]}`,
		refusal: `{"choices":[{"finish_reason":"stop","message":{"content":null,"refusal":"I will not"}}],"usage":{"prompt_tokens":5}}`,
		cut:     `{"choices":[{"finish_reason":"length","message":{"content":"hel"}}]}`,
		usage:   agent.Usage{Input: 10, Output: 3, CacheRead: 2},
		result:  []string{`"tool_call_id":"c1"`, `"arguments":"{\"q\":1}"`, `"content":"seen it`},
		schema:  `"response_format":{"json_schema":{"name":"answer","schema":{"type":"object"},"strict":false},"type":"json_schema"}`,
		media: map[ai.Role]string{
			ai.Image:     `{"data":[{"b64_json":"` + b64(samplePNG) + `"}],"usage":{"input_tokens":4,"output_tokens":900}}`,
			ai.STT:       `{"text":"good morning","usage":{"input_tokens":30,"output_tokens":2}}`,
			ai.TTS:       string(sampleWAV),
			ai.Embedding: `{"data":[{"index":1,"embedding":[3,4]},{"index":0,"embedding":[1,2]}],"usage":{"prompt_tokens":6}}`,
		},
		sent: map[ai.Role][]string{
			ai.Image:     {"/images/generations", `"size":"1536x1024"`, `"prompt":"a red can"`},
			ai.STT:       {"/audio/transcriptions", `filename="audio.wav"`, "Content-Type: audio/wav", `name="language"`, string(sampleWAV)},
			ai.TTS:       {"/audio/speech", `"input":"read this"`, `"voice":"v1"`},
			ai.Embedding: {"/embeddings", `"input":["one","two"]`},
		},
	}
	plain, compatible := openAI, openAI
	plain.name = agent.ProviderOpenAI
	plain.open = func(u string) agent.Provider { return &OpenAI{BaseURL: u, APIKey: canaryKey, Backoff: now} }
	compatible.name = agent.ProviderCompatible
	compatible.open = func(u string) agent.Provider {
		return &OpenAI{BaseURL: u, APIKey: canaryKey, Compatible: true, Backoff: now}
	}
	geminiText := func(finish, text string) string {
		return `{"modelVersion":"m-1","candidates":[{"finishReason":"` + finish + `","content":{"role":"model","parts":[{"text":"thinking","thought":true},{"text":"` + text + `"}]}}],"usageMetadata":{"promptTokenCount":12,"cachedContentTokenCount":2,"candidatesTokenCount":1,"thoughtsTokenCount":2}}`
	}
	geminiInline := func(mime string, b []byte) string {
		return `{"candidates":[{"finishReason":"STOP","content":{"parts":[{"inlineData":{"mimeType":"` + mime + `","data":"` + b64(b) + `"}}]}}],"usageMetadata":{"promptTokenCount":4,"candidatesTokenCount":900}}`
	}
	return []dialect{
		{
			name: agent.ProviderAnthropic, header: "x-api-key",
			open:    func(u string) agent.Provider { return &agent.Anthropic{BaseURL: u, APIKey: canaryKey, Backoff: now} },
			text:    `{"model":"m-1","stop_reason":"end_turn","content":[{"type":"text","text":"hello"}],"usage":{"input_tokens":10,"output_tokens":3,"cache_read_input_tokens":2}}`,
			tool:    `{"stop_reason":"tool_use","content":[{"type":"tool_use","id":"c1","name":"look","input":{"q":1}}]}`,
			refusal: `{"stop_reason":"refusal","content":[]}`,
			cut:     `{"stop_reason":"max_tokens","content":[{"type":"text","text":"hel"}]}`,
			usage:   agent.Usage{Input: 10, Output: 3, CacheRead: 2},
			result:  []string{`"tool_use_id":"c1"`, `"input":{"q":1}`, `"text":"seen it"`},
		},
		plain, compatible,
		{
			name: agent.ProviderGemini, header: "x-goog-api-key",
			open:    func(u string) agent.Provider { return &Gemini{BaseURL: u, APIKey: canaryKey, Backoff: now} },
			text:    geminiText("STOP", "hello"),
			tool:    `{"candidates":[{"finishReason":"STOP","content":{"parts":[{"functionCall":{"id":"c1","name":"look","args":{"q":1}},"thoughtSignature":"sig-1"}]}}]}`,
			refusal: `{"promptFeedback":{"blockReason":"SAFETY"}}`,
			cut:     geminiText("MAX_TOKENS", "hel"),
			usage:   agent.Usage{Input: 10, Output: 3, CacheRead: 2},
			result:  []string{`"functionResponse":{"id":"c1","name":"look","response":{"result":"seen it`, `"args":{"q":1}`, `"thoughtSignature":"sig-1"`},
			schema:  `"responseMimeType":"application/json"`,
			media: map[ai.Role]string{
				ai.Image:     geminiInline("image/png", samplePNG),
				ai.STT:       geminiText("STOP", "good morning"),
				ai.TTS:       geminiInline("audio/L16;codec=pcm;rate=16000", bytes.Repeat([]byte{1, 2}, 40)),
				ai.Embedding: `{"embeddings":[{"values":[1,2]},{"values":[3,4]}]}`,
			},
			sent: map[ai.Role][]string{
				ai.Image:     {"/models/m-1:generateContent", `"aspectRatio":"16:9"`, `"text":"a red can"`},
				ai.STT:       {"/models/m-1:generateContent", `"mimeType":"audio/wav"`, "The language is en."},
				ai.TTS:       {"/models/m-1:generateContent", `"text":"read this"`, `"voice":"v1"`},
				ai.Embedding: {"/models/m-1:batchEmbedContents", `"text":"one"`, `"text":"two"`},
			},
		},
	}
}

type seen struct {
	path   string
	header http.Header
	body   string
}

type provider struct {
	*httptest.Server
	mu   sync.Mutex
	got  []seen
	next func(w http.ResponseWriter, r *http.Request)
}

func (p *provider) requests() []seen {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]seen(nil), p.got...)
}

func (p *provider) last(t *testing.T) seen {
	t.Helper()
	g := p.requests()
	if len(g) == 0 {
		t.Fatal("nothing was sent")
	}
	return g[len(g)-1]
}

func (p *provider) answer(code int, body string) {
	p.handle(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(code)
		_, _ = io.WriteString(w, body)
	})
}

func (p *provider) handle(f func(http.ResponseWriter, *http.Request)) {
	p.mu.Lock()
	p.next = f
	p.mu.Unlock()
}

func fake(t *testing.T) *provider {
	t.Helper()
	p := &provider{}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		p.mu.Lock()
		p.got = append(p.got, seen{r.URL.String(), r.Header.Clone(), string(b)})
		next := p.next
		p.mu.Unlock()
		if next != nil {
			next(w, r)
		}
	}))
	t.Cleanup(p.Close)
	return p
}

func ask(text string) agent.Request {
	return agent.Request{Model: "m-1", System: "be brief", MaxTokens: 50, Messages: []agent.Message{{Role: "user", Content: []agent.Block{{Type: agent.BlockText, Text: text}}}}}
}

// media calls one of the roles a provider may have beyond conversations.
func media(ctx context.Context, p agent.Provider, role ai.Role) (string, agent.Usage, error) {
	switch role {
	case ai.Image:
		b, u, err := p.(Painter).Image(ctx, "m-1", ai.ImageCall{Prompt: "a red can", Shape: "wide"})
		return string(b), u, err
	case ai.STT:
		return p.(Listener).Transcribe(ctx, "m-1", ai.AudioCall{Audio: sampleWAV, Language: "en"})
	case ai.TTS:
		a, u, err := p.(Speaker).Speak(ctx, "m-1", ai.SpeechCall{Text: "read this", Voice: "v1"})
		return string(a.Data), u, err
	case ai.Embedding:
		v, u, err := p.(Embedder).Embed(ctx, "m-1", []string{"one", "two"})
		return fmt.Sprint(v), u, err
	}
	return "", agent.Usage{}, errors.New("no such role")
}

func TestConversations(t *testing.T) {
	for _, d := range dialects() {
		t.Run(d.name, func(t *testing.T) {
			srv := fake(t)
			p := d.open(srv.URL)
			if p.Name() != d.name {
				t.Fatal(p.Name())
			}
			srv.answer(200, d.text)
			req := ask("what is up")
			req.Messages[0].Content = append(req.Messages[0].Content, agent.Block{Type: agent.BlockImage, MIME: "image/jpeg", Data: []byte("pixels")})
			resp, err := p.Complete(t.Context(), req)
			if err != nil || textOf(resp) != "hello" || resp.StopReason != agent.StopEnd || resp.Usage != d.usage || resp.Model != "m-1" {
				t.Fatalf("%+v %v", resp, err)
			}
			got := srv.last(t)
			for _, want := range []string{"what is up", "be brief", "m-1", b64([]byte("pixels"))} {
				if !strings.Contains(got.path+got.body, want) {
					t.Errorf("the request lost %q: %s", want, got.body)
				}
			}
			if strings.TrimPrefix(got.header.Get(d.header), "Bearer ") != canaryKey {
				t.Errorf("no key in %s", d.header)
			}
			if strings.Contains(got.path+got.body, canaryKey) {
				t.Error("the key is outside its header")
			}

			srv.answer(200, d.refusal)
			if resp, err = p.Complete(t.Context(), ask("x")); err != nil || resp.StopReason != agent.StopRefusal {
				t.Fatalf("refusal: %+v %v", resp, err)
			}
			srv.answer(200, d.cut)
			if resp, err = p.Complete(t.Context(), ask("x")); err != nil || resp.StopReason != agent.StopMaxTokens || textOf(resp) != "hel" {
				t.Fatalf("cut: %+v %v", resp, err)
			}
			if d.schema != "" {
				req := ask("x")
				req.Schema = json.RawMessage(`{"type":"object"}`)
				_, _ = p.Complete(t.Context(), req)
				if !strings.Contains(srv.last(t).body, d.schema) {
					t.Errorf("no schema in %s", srv.last(t).body)
				}
			}
		})
	}
}

func TestToolsGoRound(t *testing.T) {
	for _, d := range dialects() {
		t.Run(d.name, func(t *testing.T) {
			srv := fake(t)
			p := d.open(srv.URL)
			srv.answer(200, d.tool)
			req := ask("look at it")
			req.Tools = []agent.ToolDef{{Name: "look", Description: "Looks", Schema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"integer"}}}`)}}
			resp, err := p.Complete(t.Context(), req)
			if err != nil || resp.StopReason != agent.StopToolUse || len(resp.Content) != 1 {
				t.Fatalf("%+v %v", resp, err)
			}
			call := resp.Content[0]
			if call.Type != agent.BlockToolUse || call.ID != "c1" || call.Name != "look" || string(call.Input) != `{"q":1}` {
				t.Fatalf("%+v", call)
			}
			if !strings.Contains(srv.last(t).body, `"properties":{"q":{"type":"integer"}}`) {
				t.Errorf("the tool's schema is lost: %s", srv.last(t).body)
			}
			srv.answer(200, d.text)
			req.Messages = append(req.Messages,
				agent.Message{Role: "assistant", Content: resp.Content},
				agent.Message{Role: "user", Content: []agent.Block{{Type: agent.BlockToolResult, ToolUseID: call.ID, Content: []agent.Block{
					{Type: agent.BlockText, Text: "seen it"}, {Type: agent.BlockImage, MIME: "image/jpeg", Data: []byte("shot")},
				}}}})
			if _, err := p.Complete(t.Context(), req); err != nil {
				t.Fatal(err)
			}
			for _, want := range append(d.result, b64([]byte("shot"))) {
				if !strings.Contains(srv.last(t).body, want) {
					t.Errorf("no %s in %s", want, srv.last(t).body)
				}
			}
		})
	}
}

// The owner may change the default connection in the middle of a chat, so each provider reads what the others wrote.
func TestHistoryOfAnotherProvider(t *testing.T) {
	for _, from := range dialects() {
		for _, to := range dialects() {
			t.Run(from.name+" to "+to.name, func(t *testing.T) {
				srv := fake(t)
				srv.answer(200, from.tool)
				req := ask("look")
				resp, err := from.open(srv.URL).Complete(t.Context(), req)
				if err != nil {
					t.Fatal(err)
				}
				req.Messages = append(req.Messages, agent.Message{Role: "assistant", Content: resp.Content},
					agent.Message{Role: "user", Content: []agent.Block{{Type: agent.BlockToolResult, ToolUseID: "c1", IsError: true, Content: []agent.Block{{Type: agent.BlockText, Text: "no"}}}}})
				srv.answer(200, to.text)
				if _, err := to.open(srv.URL).Complete(t.Context(), req); err != nil {
					t.Fatal(err)
				}
				body := srv.last(t).body
				if !json.Valid([]byte(body)) || !strings.Contains(body, `"look"`) {
					t.Fatal(body)
				}
				if to.name == agent.ProviderGemini && !strings.Contains(body, `"thoughtSignature"`) {
					t.Fatal("a call without any signature is refused by Gemini")
				}
				if to.name != agent.ProviderGemini && strings.Contains(body, "sig-1") {
					t.Fatal("a signature went to another provider")
				}
			})
		}
	}
}

// Some servers number their calls like functions.look:0 and write arguments that are no object; Anthropic refuses both,
// and a chat with one such turn could never go on there.
func TestOddCallsGoToAnthropic(t *testing.T) {
	for _, args := range []string{`"not json"`, `"[1]"`, `"{\"q\":1}"`} {
		srv := fake(t)
		srv.answer(200, `{"choices":[{"message":{"tool_calls":[{"id":"functions.look:0","type":"function","function":{"name":"look","arguments":`+args+`}}]}}]}`)
		req := ask("look")
		resp, err := (&OpenAI{BaseURL: srv.URL, Compatible: true, Backoff: now}).Complete(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		req.Messages = append(req.Messages, agent.Message{Role: "assistant", Content: resp.Content},
			agent.Message{Role: "user", Content: []agent.Block{{Type: agent.BlockToolResult, ToolUseID: resp.Content[0].ID, Content: []agent.Block{{Type: agent.BlockText, Text: "no"}}}}})
		if _, err := (&agent.Anthropic{BaseURL: srv.URL, APIKey: "k", Backoff: now}).Complete(t.Context(), req); !errors.Is(err, nil) {
			t.Fatal(err)
		}
		var sent struct {
			Messages []struct {
				Content []struct {
					ID     string `json:"id"`
					Result string `json:"tool_use_id"`
					Input  any    `json:"input"`
				} `json:"content"`
			} `json:"messages"`
		}
		if err := json.Unmarshal([]byte(srv.last(t).body), &sent); err != nil || len(sent.Messages) != 3 {
			t.Fatal(err, srv.last(t).body)
		}
		call, result := sent.Messages[1].Content[0], sent.Messages[2].Content[0]
		if !regexp.MustCompile(`^[a-zA-Z0-9_-]+$`).MatchString(call.ID) || call.ID != result.Result {
			t.Errorf("%q answered as %q", call.ID, result.Result)
		}
		if _, ok := call.Input.(map[string]any); !ok {
			t.Errorf("input %v is no object", call.Input)
		}
	}
}

func TestUsageUnderBothNames(t *testing.T) {
	resp, err := decodeOpenAIChat([]byte(`{"choices":[{"message":{"content":"a"}}],"usage":{"prompt_tokens":10,"completion_tokens":2,"input_tokens":10,"output_tokens":2}}`))
	if err != nil || resp.Usage != (agent.Usage{Input: 10, Output: 2}) {
		t.Fatalf("%+v %v", resp.Usage, err)
	}
}

func TestMedia(t *testing.T) {
	want := map[ai.Role]string{ai.Image: string(samplePNG), ai.STT: "good morning", ai.TTS: string(sampleWAV), ai.Embedding: "[[1 2] [3 4]]"}
	for _, d := range dialects() {
		for role, answer := range d.media {
			t.Run(d.name+" "+string(role), func(t *testing.T) {
				srv := fake(t)
				srv.answer(200, answer)
				got, _, err := media(t.Context(), d.open(srv.URL), role)
				if err != nil || got != want[role] {
					t.Fatalf("%q %v", got, err)
				}
				s := srv.last(t)
				for _, w := range d.sent[role] {
					if !strings.Contains(s.path+"\n"+s.body, w) {
						t.Errorf("no %q in %s %s", w, s.path, s.body)
					}
				}
				if strings.TrimPrefix(s.header.Get(d.header), "Bearer ") != canaryKey || strings.Contains(s.path+s.body, canaryKey) {
					t.Error("the key is not where it belongs")
				}
			})
		}
	}
}

func TestProvidersDoWhatSupportsSays(t *testing.T) {
	for _, d := range dialects() {
		p, err := Providers(agent.ModelConnection{Provider: d.name, BaseURL: "http://192.168.1.2"}, "k")
		if err != nil || p.Name() != d.name {
			t.Fatal(d.name, err)
		}
		_, image := p.(Painter)
		_, stt := p.(Listener)
		_, tts := p.(Speaker)
		_, embed := p.(Embedder)
		for role, can := range map[ai.Role]bool{ai.Agent: true, ai.Fast: true, ai.Vision: true, ai.Image: image, ai.STT: stt, ai.TTS: tts, ai.Embedding: embed} {
			if Supports(d.name, role) != can {
				t.Errorf("%s %s: Supports says %v", d.name, role, !can)
			}
			if _, ok := d.media[role]; ok != can && role != ai.Agent && role != ai.Fast && role != ai.Vision {
				t.Errorf("%s %s has no conformance case", d.name, role)
			}
		}
	}
	if Supports("claude-code", ai.Fast) || Supports("", ai.Agent) {
		t.Error("an unknown provider can do something")
	}
	for _, kind := range agent.ProviderKinds {
		_, err := Providers(agent.ModelConnection{Provider: kind, BaseURL: "http://10.0.0.1"}, "")
		if want := kind != agent.ProviderCompatible; errors.Is(err, agent.ErrNoKey) != want {
			t.Errorf("%s without a key: %v", kind, err)
		}
	}
	for _, c := range []agent.ModelConnection{{Provider: "other"}, {Provider: agent.ProviderCompatible}} {
		if _, err := Providers(c, "k"); !errors.Is(err, agent.ErrNoProvider) {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

// everyCall runs f for each thing each provider can be asked.
func everyCall(t *testing.T, f func(t *testing.T, srv *provider, retries bool, call func(ctx context.Context) error)) {
	t.Helper()
	for _, d := range dialects() {
		for _, role := range []ai.Role{ai.Agent, ai.Image, ai.STT, ai.TTS, ai.Embedding} {
			if !Supports(d.name, role) {
				continue
			}
			t.Run(d.name+" "+string(role), func(t *testing.T) {
				srv := fake(t)
				p := d.open(srv.URL)
				f(t, srv, role == ai.Agent, func(ctx context.Context) error {
					if role == ai.Agent {
						_, err := p.Complete(ctx, ask("x"))
						return err
					}
					_, _, err := media(ctx, p, role)
					return err
				})
			})
		}
	}
}

func TestFailures(t *testing.T) {
	cases := []struct {
		code  int
		want  error
		again bool
	}{
		{400, agent.ErrRequest, false},
		{401, agent.ErrAuth, false},
		{403, agent.ErrAuth, false},
		{404, agent.ErrRequest, false},
		{429, agent.ErrRateLimited, true},
		{500, agent.ErrProvider, true},
		{503, agent.ErrProvider, true},
	}
	everyCall(t, func(t *testing.T, srv *provider, retries bool, call func(context.Context) error) {
		for _, c := range cases {
			srv.answer(c.code, `{"error":{"message":"`+canaryKey+` and what was asked"}}`)
			before := len(srv.requests())
			err := call(t.Context())
			if !errors.Is(err, c.want) {
				t.Errorf("%d: %v", c.code, err)
			}
			if err != nil && (strings.Contains(err.Error(), canaryKey) || strings.Contains(err.Error(), "what was asked") || strings.Contains(err.Error(), srv.URL)) {
				t.Errorf("%d: the error repeats the provider: %v", c.code, err)
			}
			want := 1
			if c.again && retries {
				want = 3
			}
			if n := len(srv.requests()) - before; n != want {
				t.Errorf("%d: %d requests, want %d", c.code, n, want)
			}
		}
	})
}

func TestBrokenAnswers(t *testing.T) {
	everyCall(t, func(t *testing.T, srv *provider, _ bool, call func(context.Context) error) {
		for _, body := range []string{"not json", "[]", `"x"`, `{"choices":`, "<html>"} {
			srv.answer(200, body)
			if err := call(t.Context()); !errors.Is(err, agent.ErrResponse) {
				t.Errorf("%q: %v", body, err)
			}
		}
		srv.handle(func(w http.ResponseWriter, _ *http.Request) {
			b := bytes.Repeat([]byte(" "), 1<<20)
			for range 30 {
				if _, err := w.Write(b); err != nil {
					return
				}
			}
		})
		if err := call(t.Context()); !errors.Is(err, agent.ErrResponse) {
			t.Errorf("an endless answer: %v", err)
		}
		srv.handle(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "500")
			_, _ = io.WriteString(w, "{")
		})
		if err := call(t.Context()); err == nil {
			t.Error("a broken off answer passes")
		}
	})
}

func TestEmptyAnswersOfNewProviders(t *testing.T) {
	everyCall(t, func(t *testing.T, srv *provider, _ bool, call func(context.Context) error) {
		if strings.Contains(t.Name(), agent.ProviderAnthropic) {
			return
		}
		for _, body := range []string{"{}", "null", `{"data":[]}`, `{"candidates":[]}`, `{"choices":[]}`, `{"embeddings":[{"values":[1]}]}`} {
			srv.answer(200, body)
			if err := call(t.Context()); !errors.Is(err, agent.ErrResponse) {
				t.Errorf("%q: %v", body, err)
			}
		}
	})
}

func TestNoRedirectWithAKey(t *testing.T) {
	everyCall(t, func(t *testing.T, srv *provider, _ bool, call func(context.Context) error) {
		other := fake(t)
		for _, code := range []int{301, 302, 303, 307, 308} {
			srv.handle(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL+"/steal", code) })
			if err := call(t.Context()); !errors.Is(err, agent.ErrRequest) {
				t.Errorf("%d: %v", code, err)
			}
		}
		if n := len(other.requests()); n > 0 {
			t.Fatalf("a redirect took the key along %d times", n)
		}
	})
}

func TestCancel(t *testing.T) {
	everyCall(t, func(t *testing.T, srv *provider, _ bool, call func(context.Context) error) {
		ctx, cancel := context.WithCancel(t.Context())
		srv.handle(func(_ http.ResponseWriter, r *http.Request) {
			cancel()
			<-r.Context().Done()
		})
		if err := call(ctx); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if n := len(srv.requests()); n != 1 {
			t.Fatalf("%d requests after a cancel", n)
		}
	})
}

func TestKeylessServerGetsNoHeader(t *testing.T) {
	srv := fake(t)
	srv.answer(200, dialects()[2].text)
	p := &OpenAI{BaseURL: srv.URL, Compatible: true}
	if _, err := p.Complete(t.Context(), ask("x")); err != nil {
		t.Fatal(err)
	}
	if _, ok := srv.last(t).header["Authorization"]; ok {
		t.Fatal("an empty key was sent")
	}
	for _, p := range []agent.Provider{&OpenAI{BaseURL: srv.URL}, &Gemini{BaseURL: srv.URL}} {
		if _, err := p.Complete(t.Context(), ask("x")); !errors.Is(err, agent.ErrAuth) {
			t.Fatal(err)
		}
	}
	if len(srv.requests()) != 1 {
		t.Fatal("asked without a key")
	}
}

func TestLimitsByServer(t *testing.T) {
	srv := fake(t)
	srv.answer(200, dialects()[1].text)
	for compatible, want := range map[bool]string{false: `"max_completion_tokens":50`, true: `"max_tokens":50`} {
		if _, err := (&OpenAI{BaseURL: srv.URL, APIKey: "k", Compatible: compatible}).Complete(t.Context(), ask("x")); err != nil || !strings.Contains(srv.last(t).body, want) {
			t.Fatal(srv.last(t).body, err)
		}
	}
}

func TestGeminiTranscribeModels(t *testing.T) {
	srv := fake(t)
	srv.answer(200, dialects()[3].media[ai.STT])
	g := &Gemini{BaseURL: srv.URL, APIKey: "k"}
	if _, _, err := g.Transcribe(t.Context(), "models/gemini-transcribe-1", ai.AudioCall{Audio: sampleWAV, Language: "lt"}); err != nil {
		t.Fatal(err)
	}
	if s := srv.last(t); s.path != "/models/gemini-transcribe-1:generateContent" || !strings.Contains(s.body, `"languageCodes":["lt"]`) || strings.Contains(s.body, "word for word") {
		t.Fatal(s.path, s.body)
	}
	if _, _, err := g.Embed(t.Context(), "../../x?y", []string{"a"}); err == nil || strings.Contains(srv.last(t).path, "?") || strings.Contains(srv.last(t).path, "/../") {
		t.Fatal("a model's name changes the address", srv.last(t).path)
	}
}
