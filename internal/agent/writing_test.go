package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/errtext"
)

// writer is a model whose answers a test writes piece by piece.
type writer struct {
	turns chan func(ctx context.Context, req agent.Request) (agent.Response, error)
	seen  chan agent.Request
}

func (w *writer) Name() string { return "fake" }

func (w *writer) Complete(ctx context.Context, req agent.Request) (agent.Response, error) {
	w.seen <- req
	select {
	case f := <-w.turns:
		return f(ctx, req)
	case <-ctx.Done():
		return agent.Response{}, ctx.Err()
	}
}

func writes(t *testing.T, edit func(*agent.Deps)) (env, *writer) {
	t.Helper()
	w := &writer{turns: make(chan func(context.Context, agent.Request) (agent.Response, error), 8), seen: make(chan agent.Request, 8)}
	e := bareWith(t, false, func(d *agent.Deps) {
		d.Providers = func(agent.ModelConnection, string) (agent.Provider, error) { return w, nil }
		if edit != nil {
			edit(d)
		}
	})
	if _, err := e.svc.Connect(t.Context(), agent.NewConnection{Name: "Main", Provider: agent.ProviderAnthropic, Model: "m", APIKey: "test-key"}); err != nil {
		t.Fatal(err)
	}
	return e, w
}

func started(t *testing.T, e env) string {
	t.Helper()
	c, err := e.svc.Create(t.Context(), "", agent.SourceChat, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Send(t.Context(), c.ID, "Hello"); err != nil {
		t.Fatal(err)
	}
	return c.ID
}

func seen(t *testing.T, e env, chat string) agent.ChatView {
	t.Helper()
	v, err := e.svc.View(t.Context(), chat)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func texts(v agent.ChatView) string {
	var out []string
	for _, it := range v.Items {
		if it.Tool != nil {
			out = append(out, it.Role+":"+it.Tool.Status)
		} else {
			out = append(out, it.Role+":"+it.Text)
		}
	}
	return strings.Join(out, "|")
}

func text(s string) agent.Response {
	return agent.Response{StopReason: agent.StopEnd, Content: []agent.Block{{Type: agent.BlockText, Text: s}}, Usage: agent.Usage{Input: 1, Output: 1}}
}

func ended(t *testing.T, e env, chat string) agent.Chat {
	t.Helper()
	c, err := e.svc.Wait(t.Context(), chat, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAnAnswerIsShownWhileItIsWritten(t *testing.T) {
	e, w := writes(t, nil)
	said, go2 := make(chan struct{}), make(chan struct{})
	w.turns <- func(_ context.Context, req agent.Request) (agent.Response, error) {
		req.Said(0, "One ")
		req.Said(0, "two")
		req.Said(2, "three")
		close(said)
		<-go2
		return text("One two"), nil
	}
	chat := started(t, e)
	<-said
	v := seen(t, e, chat)
	if v.Writing != "One two\n\nthree" || texts(v) != "you:Hello" {
		t.Fatalf("%q %s", v.Writing, texts(v))
	}
	if n, err := e.q.CountAgentMessages(t.Context(), chat); err != nil || n != 1 {
		t.Fatal("a piece was stored", n, err)
	}
	later, err := e.svc.ViewFrom(t.Context(), chat, v.Next)
	if err != nil || later.Writing != v.Writing || len(later.Items) != 0 {
		t.Fatalf("%+v %v", later, err)
	}
	close(go2)
	ended(t, e, chat)
	if v := seen(t, e, chat); v.Writing != "" || texts(v) != "you:Hello|agent:One two" {
		t.Fatalf("%q %s", v.Writing, texts(v))
	}
}

func TestAReaderFindsTheTextInOnePlace(t *testing.T) {
	e, w := writes(t, nil)
	w.turns <- func(_ context.Context, req agent.Request) (agent.Response, error) {
		req.Said(0, "whole")
		return text("whole"), nil
	}
	chat := started(t, e)
	begun := false
	for {
		v := seen(t, e, chat)
		n := strings.Count(texts(v)+v.Writing, "whole")
		if n > 1 || begun && n == 0 {
			t.Fatalf("the text is there %d times: %q %s", n, v.Writing, texts(v))
		}
		begun = begun || n == 1
		if v.Chat.Status != agent.StatusRunning {
			return
		}
	}
}

func TestWhatWasSaidStaysWhenAnAnswerEndsEarly(t *testing.T) {
	for name, c := range map[string]struct {
		end    func(e env, chat string)
		err    error
		status string
		error  string
	}{
		"stopped":         {func(e env, chat string) { e.svc.Cancel(chat) }, nil, agent.StatusIdle, "stopped"},
		"server closes":   {func(e env, _ string) { _ = e.svc.Close() }, nil, agent.StatusFailed, "interrupted by a restart"},
		"connection lost": {func(env, string) {}, agent.ErrResponse, agent.StatusFailed, errtext.Of(agent.ErrResponse)},
	} {
		t.Run(name, func(t *testing.T) {
			e, w := writes(t, nil)
			said := make(chan struct{})
			w.turns <- func(ctx context.Context, req agent.Request) (agent.Response, error) {
				req.Said(0, "Half an ans\n")
				close(said)
				if c.err != nil {
					return agent.Response{}, c.err
				}
				<-ctx.Done()
				return agent.Response{}, ctx.Err()
			}
			chat := started(t, e)
			<-said
			c.end(e, chat)
			got := ended(t, e, chat)
			v := seen(t, e, chat)
			if got.Status != c.status || got.Error != c.error || v.Writing != "" || texts(v) != "you:Hello|agent:Half an ans" {
				t.Fatalf("%+v %q %s", got, v.Writing, texts(v))
			}
			if n, _ := e.use.TokensToday(t.Context()); n == 0 || got.OutputTokens == 0 {
				t.Fatal("an answer that ended early cost nothing")
			}
		})
	}
}

func TestARestartKeepsTheChat(t *testing.T) {
	e, w := writes(t, nil)
	said := make(chan struct{})
	w.turns <- func(ctx context.Context, req agent.Request) (agent.Response, error) {
		req.Said(0, "Half")
		close(said)
		<-ctx.Done()
		return agent.Response{}, ctx.Err()
	}
	chat := started(t, e)
	<-said
	next := agent.New(agent.Deps{Q: e.q, Now: time.Now})
	next.Start(t.Context())
	v, err := next.View(t.Context(), chat)
	if err != nil || v.Chat.Status != agent.StatusFailed || v.Writing != "" || texts(v) != "you:Hello" {
		t.Fatalf("%+v %v", v, err)
	}
}

func TestAStopInAToolCallLeavesAChatThatGoesOn(t *testing.T) {
	e, w := writes(t, nil)
	e.change(func(s *agent.Settings) { s.DailyBudget = 0 })
	e.asks.ch = make(chan agent.Approval)
	e.change(func(s *agent.Settings) { s.Scopes = []string{"devices.read", "devices.control"} })
	w.turns <- func(_ context.Context, req agent.Request) (agent.Response, error) {
		req.Said(0, "Reading")
		return agent.Response{StopReason: agent.StopToolUse, Content: []agent.Block{
			{Type: agent.BlockText, Text: "Reading"},
			{Type: agent.BlockToolUse, ID: "t1", Name: "device_ui_tree", Input: json.RawMessage(`{}`)},
			{Type: agent.BlockToolUse, ID: "t2", Name: "terminal_run", Input: json.RawMessage(shellArgs)},
		}}, nil
	}
	chat := started(t, e)
	<-w.seen
	select {
	case <-e.asks.ch:
	case <-time.After(5 * time.Second):
		t.Fatal("the step was not asked about")
	}
	e.svc.Cancel(chat)
	ended(t, e, chat)
	if v := seen(t, e, chat); texts(v) != "you:Hello|agent:Reading|tool:ok|tool:error" {
		t.Fatal(texts(v))
	}
	w.turns <- func(context.Context, agent.Request) (agent.Response, error) { return text("ok"), nil }
	if _, err := e.svc.Send(t.Context(), chat, "Go on"); err != nil {
		t.Fatal(err)
	}
	ended(t, e, chat)
	req := <-w.seen
	results := map[string]bool{}
	for _, m := range req.Messages {
		for _, b := range m.Content {
			if b.Type == agent.BlockToolResult {
				results[b.ToolUseID] = b.IsError
			}
		}
	}
	if failed, ok := results["t1"]; !ok || failed {
		t.Error("the call that ended lost its result")
	}
	if failed, ok := results["t2"]; !ok || !failed {
		t.Error("the call that was stopped has no result, and no model takes such a chat")
	}
}

func TestSecretsStayHiddenWhileWriting(t *testing.T) {
	hide := func(s string, more bool) string {
		s = strings.ReplaceAll(s, "hunter22", "[secret]")
		if more {
			for n := 7; n > 0; n-- {
				if strings.HasSuffix(s, "hunter22"[:n]) {
					return s[:len(s)-n]
				}
			}
		}
		return s
	}
	for _, broken := range []bool{false, true} {
		e, w := writes(t, func(d *agent.Deps) { d.Hide = hide })
		said, next := make(chan struct{}), make(chan struct{})
		w.turns <- func(_ context.Context, req agent.Request) (agent.Response, error) {
			for _, p := range []string{"It is ", "hun", "ter2", "2", "."} {
				req.Said(0, p)
				said <- struct{}{}
				<-next
			}
			if broken {
				return agent.Response{}, errors.New("lost")
			}
			r := text("It is hunter22.")
			r.Content[0].Raw = json.RawMessage(`{"type":"text","text":"It is hunter22."}`)
			return r, nil
		}
		chat := started(t, e)
		var got []string
		for range 5 {
			<-said
			got = append(got, strings.TrimSpace(seen(t, e, chat).Writing))
			next <- struct{}{}
		}
		if strings.Join(got, "|") != "It is|It is|It is|It is [secret]|It is [secret]." {
			t.Fatal(got)
		}
		ended(t, e, chat)
		if v := seen(t, e, chat); texts(v) != "you:Hello|agent:It is [secret]." {
			t.Fatal(texts(v))
		}
		rows, err := e.q.ListAgentMessages(t.Context(), chat)
		if err != nil || strings.Contains(rows[1].Content, "hunter") {
			t.Fatal("the value was stored", err)
		}
	}
}

func TestAnAnswerCutInsideASecretKeepsNoPartOfIt(t *testing.T) {
	hide := func(s string, more bool) string {
		if more {
			return strings.TrimSuffix(s, "471")
		}
		return s
	}
	for _, said := range []string{"It is 471", "471"} {
		for _, stopped := range []bool{false, true} {
			e, w := writes(t, func(d *agent.Deps) { d.Hide = hide })
			w.turns <- func(_ context.Context, req agent.Request) (agent.Response, error) {
				req.Said(0, said)
				if stopped {
					return agent.Response{}, agent.ErrResponse
				}
				r := text(said)
				r.StopReason = agent.StopMaxTokens
				return r, nil
			}
			chat := started(t, e)
			ended(t, e, chat)
			want := "you:Hello|agent:It is"
			if said == "471" {
				want = "you:Hello|agent:…"
			}
			if got := texts(seen(t, e, chat)); got != want {
				t.Errorf("stopped %v: %q", stopped, got)
			}
		}
	}
}
