package models

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agent"
)

type streamed struct {
	// text says "hello" in pieces with usage; both says "hello" and calls look twice; failed breaks with an error event.
	text, both, cut, refusal, failed []string
}

func streams() map[string]streamed {
	open := streamed{
		text:    []string{`{"model":"m-1","choices":[{"index":0,"delta":{"role":"assistant","content":""}}]}`, `{"choices":[{"delta":{"content":"hel"}}]}`, `{"choices":[{"delta":{"content":"lo"}}]}`, `{"choices":[{"delta":{},"finish_reason":"stop"}]}`, `{"choices":[],"usage":{"prompt_tokens":12,"completion_tokens":3,"prompt_tokens_details":{"cached_tokens":2}}}`, `[DONE]`},
		both:    []string{`{"choices":[{"delta":{"content":"hello"}}]}`, `{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"look","arguments":""}}]}}]}`, `{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"q\""}}]}}]}`, `{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":":1}"}}]}}]}`, `{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c2","function":{"name":"look","arguments":"{\"q\":2}"}}]}}]}`, `{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`, `[DONE]`},
		cut:     []string{`{"choices":[{"delta":{"content":"hel"}}]}`, `{"choices":[{"delta":{},"finish_reason":"length"}]}`},
		refusal: []string{`{"choices":[{"delta":{"refusal":"I will not"}}]}`, `{"choices":[{"delta":{},"finish_reason":"stop"}]}`},
		failed:  []string{`{"choices":[{"delta":{"content":"hel"}}]}`, `{"error":{"message":"` + canaryKey + `"}}`},
	}
	return map[string]streamed{
		agent.ProviderOpenAI: open, agent.ProviderCompatible: open,
		agent.ProviderAnthropic: {
			text: []string{`{"type":"message_start","message":{"model":"m-1","content":[],"usage":{"input_tokens":10,"output_tokens":1,"cache_read_input_tokens":2}}}`, `{"type":"ping"}`, `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`, `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hel"}}`, `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"lo"}}`, `{"type":"content_block_stop","index":0}`, `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}`, `{"type":"message_stop"}`},
			both: []string{
				`{"type":"message_start","message":{"model":"m-1"}}`, `{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`, `{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"secretly"}}`, `{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig-9"}}`,
				`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`, `{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"hello"}}`,
				`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"c1","name":"look","input":{}}}`, `{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":""}}`, `{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"q\""}}`, `{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":":1}"}}`,
				`{"type":"content_block_start","index":3,"content_block":{"type":"tool_use","id":"c2","name":"look","input":{}}}`, `{"type":"content_block_delta","index":3,"delta":{"type":"input_json_delta","partial_json":"{\"q\":2}"}}`,
				`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":3}}`, `{"type":"message_stop"}`,
			},
			cut:     []string{`{"type":"message_start","message":{}}`, `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"hel"}}`, `{"type":"message_delta","delta":{"stop_reason":"max_tokens"}}`, `{"type":"message_stop"}`},
			refusal: []string{`{"type":"message_start","message":{}}`, `{"type":"message_delta","delta":{"stop_reason":"refusal"}}`, `{"type":"message_stop"}`},
			failed:  []string{`{"type":"message_start","message":{}}`, `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"hel"}}`, `{"type":"error","error":{"type":"overloaded_error","message":"` + canaryKey + `"}}`},
		},
		agent.ProviderGemini: {
			text:    []string{`{"modelVersion":"m-1","candidates":[{"content":{"parts":[{"text":"thinking","thought":true}]}}],"usageMetadata":{"promptTokenCount":12}}`, `{"candidates":[{"content":{"parts":[{"text":"hel"}]}}]}`, `{"candidates":[{"content":{"parts":[{"text":"lo"}]}}]}`, `{"candidates":[{"content":{"parts":[{"text":"","thoughtSignature":"sig-2"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":12,"cachedContentTokenCount":2,"candidatesTokenCount":1,"thoughtsTokenCount":2}}`},
			both:    []string{`{"candidates":[{"content":{"parts":[{"text":"hello"}]}}]}`, `{"candidates":[{"content":{"parts":[{"functionCall":{"id":"c1","name":"look","args":{"q":1}},"thoughtSignature":"sig-1"}]}}]}`, `{"candidates":[{"content":{"parts":[{"functionCall":{"id":"c2","name":"look","args":{"q":2}}}]},"finishReason":"STOP"}]}`},
			cut:     []string{`{"candidates":[{"content":{"parts":[{"text":"hel"}]},"finishReason":"MAX_TOKENS"}]}`},
			refusal: []string{`{"promptFeedback":{"blockReason":"SAFETY"}}`},
			failed:  []string{`{"candidates":[{"content":{"parts":[{"text":"hel"}]}}]}`, `{"error":{"message":"` + canaryKey + `"}}`},
		},
	}
}

func (p *provider) events(list []string) {
	p.handle(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range list {
			_, _ = io.WriteString(w, "data: "+e+"\n\n")
		}
	})
}

func pieces(req agent.Request) (agent.Request, *[]string) {
	got := &[]string{}
	req.Said = func(_ int, text string) { *got = append(*got, text) }
	return req, got
}

func eachStream(t *testing.T, f func(t *testing.T, d dialect, s streamed, srv *provider, p agent.Provider)) {
	t.Helper()
	for _, d := range dialects() {
		t.Run(d.name, func(t *testing.T) {
			s, ok := streams()[d.name]
			if !ok {
				t.Fatal("no case for this provider")
			}
			srv := fake(t)
			f(t, d, s, srv, d.open(srv.URL))
		})
	}
}

func TestAnswersInPieces(t *testing.T) {
	eachStream(t, func(t *testing.T, d dialect, s streamed, srv *provider, p agent.Provider) {
		srv.events(s.text)
		req, got := pieces(ask("x"))
		resp, err := p.Complete(t.Context(), req)
		if err != nil || strings.Join(*got, "|") != "hel|lo" || textOf(resp) != "hello" || resp.Model != "m-1" || resp.StopReason != agent.StopEnd || resp.Usage != d.usage || len(resp.Content) != 1 {
			t.Fatalf("%q %+v %v", *got, resp, err)
		}
		sent := srv.last(t)
		if !strings.Contains(sent.body, `"stream":true`) && !strings.HasSuffix(sent.path, "/models/m-1:streamGenerateContent?alt=sse") {
			t.Fatal("no stream was asked for", sent.path)
		}
		srv.events(s.cut)
		if resp, err := p.Complete(t.Context(), req); err != nil || resp.StopReason != agent.StopMaxTokens || textOf(resp) != "hel" {
			t.Fatalf("cut: %+v %v", resp, err)
		}
		srv.events(s.refusal)
		if resp, err := p.Complete(t.Context(), req); err != nil || resp.StopReason != agent.StopRefusal {
			t.Fatalf("refusal: %+v %v", resp, err)
		}
	})
}

func TestCallsInPieces(t *testing.T) {
	eachStream(t, func(t *testing.T, d dialect, s streamed, srv *provider, p agent.Provider) {
		srv.events(s.both)
		req, got := pieces(ask("x"))
		resp, err := p.Complete(t.Context(), req)
		if err != nil || strings.Join(*got, "") != "hello" || resp.StopReason != agent.StopToolUse {
			t.Fatalf("%q %+v %v", *got, resp, err)
		}
		var calls []string
		for _, b := range resp.Content {
			if b.Type == agent.BlockToolUse {
				calls = append(calls, b.ID+b.Name+string(b.Input))
			}
		}
		if !reflect.DeepEqual(calls, []string{`c1look{"q":1}`, `c2look{"q":2}`}) {
			t.Fatal(calls)
		}
		req.Messages = append(req.Messages, agent.Message{Role: "assistant", Content: resp.Content}, agent.Message{Role: "user", Content: []agent.Block{{Type: agent.BlockToolResult, ToolUseID: "c1"}, {Type: agent.BlockToolResult, ToolUseID: "c2"}}})
		srv.events(s.text)
		if _, err := p.Complete(t.Context(), req); err != nil {
			t.Fatal(err)
		}
		body := srv.last(t).body
		if d.name == agent.ProviderAnthropic && (!strings.Contains(body, `"signature":"sig-9"`) || !strings.Contains(body, `"thinking":"secretly"`)) || d.name == agent.ProviderGemini && !strings.Contains(body, "sig-1") {
			t.Fatal("what the provider wants back is lost: ", body)
		}
	})
}

func TestStreamsThatBreak(t *testing.T) {
	eachStream(t, func(t *testing.T, _ dialect, s streamed, srv *provider, p agent.Provider) {
		req, got := pieces(ask("x"))
		srv.events(s.failed)
		if _, err := p.Complete(t.Context(), req); !errors.Is(err, agent.ErrProvider) || strings.Contains(err.Error(), canaryKey) || strings.Join(*got, "") != "hel" {
			t.Fatalf("%q %v", *got, err)
		}
		n := len(srv.requests())
		srv.events(s.failed[:len(s.failed)-1])
		if _, err := p.Complete(t.Context(), req); !errors.Is(err, agent.ErrResponse) {
			t.Fatal("half an answer passes as a whole one:", err)
		}
		if len(srv.requests()) != n+1 {
			t.Fatal("an answer that broke off was asked for again")
		}
		for _, bad := range []string{"not json", "[]", `"x"`} {
			srv.events([]string{bad})
			if _, err := p.Complete(t.Context(), req); !errors.Is(err, agent.ErrResponse) {
				t.Errorf("%q: %v", bad, err)
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		srv.handle(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: "+s.failed[0]+"\n\n")
			_ = http.NewResponseController(w).Flush()
			cancel()
			<-r.Context().Done()
		})
		if _, err := p.Complete(ctx, req); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	})
}

func TestAServerWithoutStreams(t *testing.T) {
	eachStream(t, func(t *testing.T, d dialect, _ streamed, srv *provider, p agent.Provider) {
		req, _ := pieces(ask("x"))
		srv.answer(200, d.text)
		if resp, err := p.Complete(t.Context(), req); err != nil || textOf(resp) != "hello" {
			t.Fatalf("a whole answer to a stream: %+v %v", resp, err)
		}
		srv.handle(func(w http.ResponseWriter, _ *http.Request) {
			if strings.Contains(srv.last(t).body, `"stream"`) {
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			_, _ = io.WriteString(w, d.text)
		})
		_, err := p.Complete(t.Context(), req)
		if d.name == agent.ProviderCompatible && err != nil || d.name == agent.ProviderOpenAI && !errors.Is(err, agent.ErrRequest) {
			t.Fatal(err)
		}
	})
}

func TestAnthropicAnswerAfterAFallback(t *testing.T) {
	srv := fake(t)
	srv.events([]string{
		`{"type":"message_start","message":{}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"a","signature":"b"}}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":"half"}}`,
		`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"c1","name":"look","input":{}}}`,
		`{"type":"content_block_start","index":3,"content_block":{"type":"fallback","from":{"model":"a"},"to":{"model":"b"}}}`,
		`{"type":"content_block_start","index":4,"content_block":{"type":"text","text":"whole"}}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`, `{"type":"message_stop"}`,
	})
	req, _ := pieces(ask("x"))
	resp, err := (&agent.Anthropic{BaseURL: srv.URL, APIKey: "k"}).Complete(t.Context(), req)
	if err != nil || len(resp.Content) != 3 || textOf(resp) != "halfwhole" || resp.Content[1].Type != agent.BlockOpaque || !strings.Contains(string(resp.Content[1].Raw), `"to":{"model":"b"}`) {
		t.Fatalf("%+v %v", resp, err)
	}
}

func TestACallCutOffByTheTokenLimit(t *testing.T) {
	srv := fake(t)
	srv.events([]string{
		`{"type":"message_start","message":{}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"c1","name":"look","input":{}}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"q\":"}}`,
		`{"type":"message_delta","delta":{"stop_reason":"max_tokens"}}`, `{"type":"message_stop"}`,
	})
	req, _ := pieces(ask("x"))
	p := &agent.Anthropic{BaseURL: srv.URL, APIKey: "k"}
	resp, err := p.Complete(t.Context(), req)
	if err != nil || len(resp.Content) != 1 || string(resp.Content[0].Input) != `"{\"q\":"` {
		t.Fatalf("%+v %v", resp, err)
	}
	req.Messages = append(req.Messages, agent.Message{Role: "assistant", Content: resp.Content})
	_, _ = p.Complete(t.Context(), req)
	if !strings.Contains(srv.last(t).body, `"input":{}`) {
		t.Fatal("Anthropic takes only an object back: ", srv.last(t).body)
	}
}

func fuzzStream(f *testing.F, name string, open func() (func([]byte) error, func() (agent.Response, error))) {
	f.Helper()
	s := streams()[name]
	for _, l := range [][]string{s.text, s.both, s.cut, s.refusal, s.failed} {
		f.Add(strings.Join(l, "\n"))
	}
	f.Fuzz(func(t *testing.T, all string) {
		event, response := open()
		for e := range strings.SplitSeq(all, "\n") {
			if event([]byte(e)) != nil {
				return
			}
		}
		r, err := response()
		checkResponse(t, r, err)
		if _, err := json.Marshal(r.Content); err != nil {
			t.Fatal("the answer cannot be stored", err)
		}
	})
}

func FuzzOpenAIStream(f *testing.F) {
	fuzzStream(f, agent.ProviderOpenAI, func() (func([]byte) error, func() (agent.Response, error)) {
		s := &openAIStream{said: func(int, string) {}}
		return s.event, s.response
	})
}

func FuzzGeminiStream(f *testing.F) {
	fuzzStream(f, agent.ProviderGemini, func() (func([]byte) error, func() (agent.Response, error)) {
		s := &geminiStream{said: func(int, string) {}}
		return s.event, s.response
	})
}
