package agent

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const fakeKey = "test-key-not-real"

func fakeAnthropic(t *testing.T, h func(w http.ResponseWriter, body map[string]any, r *http.Request)) *Anthropic {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		h(w, body, r)
	}))
	t.Cleanup(srv.Close)
	return &Anthropic{BaseURL: srv.URL, APIKey: fakeKey, HTTP: srv.Client(), Backoff: func(int) time.Duration { return time.Millisecond }}
}

func TestAnthropicRequestShape(t *testing.T) {
	thinking := `{"type":"thinking","thinking":"","signature":"sig-1"}`
	var got map[string]any
	var hdr http.Header
	a := fakeAnthropic(t, func(w http.ResponseWriter, body map[string]any, r *http.Request) {
		got, hdr = body, r.Header
		_, _ = io.WriteString(w, `{"model":"claude-sonnet-5-5","stop_reason":"tool_use","content":[`+thinking+`,{"type":"text","text":"Looking"},{"type":"tool_use","id":"tu_1","name":"device_status","input":{}}],"usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":3,"cache_creation_input_tokens":2}}`)
	})
	resp, err := a.Complete(t.Context(), Request{
		Model: "claude-sonnet-5-5", System: "sys",
		Tools: []ToolDef{{Name: "device_status", Description: "d", Schema: json.RawMessage(`{"type":"object"}`)}},
		Messages: []Message{
			{Role: "user", Content: []Block{{Type: BlockText, Text: "hi"}}},
			{Role: "assistant", Content: []Block{{Type: BlockOpaque, Raw: json.RawMessage(thinking)}, {Type: BlockToolUse, ID: "tu_0", Name: "device_screenshot", Input: json.RawMessage(`{}`)}}},
			{Role: "user", Content: []Block{{Type: BlockToolResult, ToolUseID: "tu_0", Content: []Block{{Type: BlockText, Text: "{}"}, {Type: BlockImage, MIME: "image/png", Data: []byte{1, 2, 3}}}, Card: &ChatCard{Name: "one", Data: json.RawMessage(`{"only":"for the owner"}`)}}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if sent, err := json.Marshal(got); err != nil || strings.Contains(string(sent), "for the owner") || strings.Contains(string(sent), `"card"`) {
		t.Fatalf("the card reached the model: %s %v", sent, err)
	}
	if hdr.Get("x-api-key") != fakeKey || hdr.Get("anthropic-version") != AnthropicVersion || hdr.Get("anthropic-beta") != fallbackBeta {
		t.Fatalf("headers %v", hdr)
	}
	if got["fallbacks"] != "default" || got["cache_control"] == nil || got["max_tokens"].(float64) != 16000 || got["system"] != "sys" {
		t.Fatalf("body %v", got)
	}
	for _, banned := range []string{"temperature", "top_p", "top_k", "thinking"} {
		if _, ok := got[banned]; ok {
			t.Fatalf("%s sent", banned)
		}
	}
	tool := got["tools"].([]any)[0].(map[string]any)
	if tool["input_schema"] == nil || tool["name"] != "device_status" {
		t.Fatal(tool)
	}
	msgs := got["messages"].([]any)
	replayed := msgs[1].(map[string]any)["content"].([]any)[0].(map[string]any)
	if replayed["signature"] != "sig-1" {
		t.Fatal("thinking block not replayed unchanged", replayed)
	}
	result := msgs[2].(map[string]any)["content"].([]any)[0].(map[string]any)
	img := result["content"].([]any)[1].(map[string]any)
	if result["tool_use_id"] != "tu_0" || img["source"].(map[string]any)["data"] != "AQID" || img["source"].(map[string]any)["media_type"] != "image/png" {
		t.Fatal(result)
	}
	if resp.StopReason != StopToolUse || len(resp.Content) != 3 || resp.Content[0].Type != BlockOpaque || resp.Content[2].Name != "device_status" || resp.Usage.CacheRead != 3 {
		t.Fatalf("%+v", resp)
	}
	if string(resp.Content[0].Raw) != thinking {
		t.Fatal("thinking block changed")
	}
}

func TestAnthropicCacheTTL(t *testing.T) {
	cases := []struct {
		ttl  string
		want any
	}{
		{"", nil},
		{"5m", nil},
		{"1h", "1h"},
		{"forever", nil},
	}
	for _, c := range cases {
		a := &Anthropic{}
		b, _, err := a.body(Request{Model: "m", CacheTTL: c.ttl})
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			CacheControl map[string]any `json:"cache_control"`
		}
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		if got.CacheControl["type"] != "ephemeral" || got.CacheControl["ttl"] != c.want {
			t.Fatalf("%q: %v", c.ttl, got.CacheControl)
		}
	}
}

func TestAnthropicErrors(t *testing.T) {
	cases := []struct {
		name   string
		status []int
		want   error
		calls  int32
	}{
		{"auth", []int{401}, ErrAuth, 1},
		{"bad request", []int{400}, ErrRequest, 1},
		{"retry then ok", []int{429, 529, 200}, nil, 3},
		{"server down", []int{500, 500, 500}, ErrProvider, 3},
		{"rate limited", []int{429, 429, 429}, ErrRateLimited, 3},
	}
	for _, c := range cases {
		var n atomic.Int32
		a := fakeAnthropic(t, func(w http.ResponseWriter, _ map[string]any, _ *http.Request) {
			i := n.Add(1) - 1
			code := c.status[min(int(i), len(c.status)-1)]
			w.WriteHeader(code)
			if code == 200 {
				_, _ = io.WriteString(w, `{"stop_reason":"end_turn","content":[{"type":"text","text":"ok"}],"usage":{}}`)
				return
			}
			_, _ = io.WriteString(w, `{"type":"error","error":{"type":"x","message":"echo `+fakeKey+`"}}`)
		})
		_, err := a.Complete(t.Context(), Request{Model: "m"})
		if !errors.Is(err, c.want) || n.Load() != c.calls {
			t.Errorf("%s: %v after %d calls", c.name, err, n.Load())
		}
		if err != nil && strings.Contains(err.Error(), fakeKey) {
			t.Errorf("%s: key leaked into the error", c.name)
		}
	}
	if _, err := (&Anthropic{}).Complete(t.Context(), Request{}); !errors.Is(err, ErrAuth) {
		t.Fatal(err)
	}
	big := fakeAnthropic(t, func(w http.ResponseWriter, _ map[string]any, _ *http.Request) {
		_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"`+strings.Repeat("a", maxResponseBytes)+`"}]}`)
	})
	if _, err := big.Complete(t.Context(), Request{}); !errors.Is(err, ErrResponse) {
		t.Fatal("oversized response accepted", err)
	}
}

func TestAnthropicAsksARefusedAddressOnce(t *testing.T) {
	again := 0
	a := &Anthropic{BaseURL: "http://169.254.169.254", APIKey: fakeKey, Backoff: func(int) time.Duration { again++; return 0 }}
	if _, err := a.Complete(t.Context(), Request{Model: "m"}); !errors.Is(err, ErrProvider) || again != 0 {
		t.Fatalf("%v, repeated %d times", err, again)
	}
}

func TestAnthropicTimeoutIsTheProvidersFailure(t *testing.T) {
	release := make(chan struct{})
	a := fakeAnthropic(t, func(http.ResponseWriter, map[string]any, *http.Request) { <-release })
	t.Cleanup(func() { close(release) })
	a.HTTP.Timeout = 50 * time.Millisecond
	if _, err := a.Complete(t.Context(), Request{Model: "m"}); !errors.Is(err, ErrProvider) {
		t.Fatal(err)
	}
}

func FuzzDecodeResponse(f *testing.F) {
	f.Add([]byte(`{"stop_reason":"tool_use","content":[{"type":"tool_use","id":"a","name":"b","input":{}}]}`))
	f.Add([]byte(`{"content":[{"type":"thinking","signature":"x"},{"type":"text","text":"hi"}],"usage":{"input_tokens":-1}}`))
	f.Add([]byte(`{"content":[{"type":"tool_use"}]}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		resp, err := decodeResponse(raw)
		if err != nil {
			return
		}
		for _, b := range resp.Content {
			if b.Type == BlockToolUse && (b.ID == "" || b.Name == "") {
				t.Fatal("tool use without id or name")
			}
			if len(b.Raw) == 0 {
				t.Fatal("block without raw form")
			}
		}
	})
}
