package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/signin"
)

// A model that got hold of a typed value writes it in pieces; nobody may read a part of it that gives it away.
func TestAValueWrittenInPiecesIsNowhere(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	e.a.Surfaces.Secrets.Add(typedOne, time.Now().Add(time.Hour))
	wrote, next, gone := make(chan struct{}), make(chan struct{}), make(chan struct{})
	const step = 3
	pieces := []string{"The password is "}
	for v := typedOne; v != ""; v = v[min(step, len(v)):] {
		pieces = append(pieces, v[:min(step, len(v))])
	}
	pieces = append(pieces, " indeed")
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		send := func(data string) {
			_, _ = io.WriteString(w, "data: "+data+"\n\n")
			_ = http.NewResponseController(w).Flush()
		}
		for _, p := range pieces {
			b, _ := json.Marshal(p)
			send(`{"choices":[{"delta":{"content":` + string(b) + `}}]}`)
			select {
			case wrote <- struct{}{}:
			case <-gone:
				return
			}
			select {
			case <-next:
			case <-gone:
				return
			}
		}
		send(`{"choices":[{"delta":{},"finish_reason":"stop"}]}`)
		send("[DONE]")
	}))
	defer model.Close()
	defer close(gone)
	for k, v := range map[string]string{"agent.enabled": "true", "agent.consent": "true"} {
		if err := e.a.Settings.Set(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	svc := e.a.Agents.Agent
	if _, err := svc.Connect(ctx, agent.NewConnection{Name: "Home", Provider: agent.ProviderCompatible, Model: "m", BaseURL: model.URL}); err != nil {
		t.Fatal(err)
	}
	c, err := svc.Create(ctx, "Look", agent.SourceChat, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Send(ctx, c.ID, "What is it?"); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/agent/chats/" + c.ID
	last, sent := "", ""
	for _, p := range pieces {
		<-wrote
		sent += p
		// The server reads the piece a moment after the model sent it.
		for deadline := time.Now().Add(5 * time.Second); ; {
			var v agent.ChatView
			if err := json.Unmarshal([]byte(e.get(e.owner, path)), &v); err != nil {
				t.Fatal(err)
			}
			last = v.Writing
			for n := 1; n <= len(typedOne); n++ {
				if strings.HasSuffix(last, typedOne[:n]) {
					t.Fatalf("%d letters of the value are shown", n)
				}
			}
			if last == strings.TrimSpace(e.a.hideWritten(sent, true)) || last == e.a.hideWritten(sent, true) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("the text did not come: %q", last)
			}
		}
		next <- struct{}{}
	}
	if last != "The password is "+signin.Hidden+" indeed" {
		t.Fatalf("%q", last)
	}
	if got, err := svc.Wait(ctx, c.ID, 10*time.Second); err != nil || got.Status != agent.StatusIdle || got.Error != "" {
		t.Fatalf("%+v %v", got, err)
	}
	if got := e.get(e.owner, path); !strings.Contains(got, signin.Hidden) || strings.Contains(got, `"writing"`) {
		t.Fatal(got)
	}
	for _, where := range e.leaks(typedOne) {
		t.Errorf("the value is in %s", where)
	}
	if err := e.a.Close(); err != nil {
		t.Log(err)
	}
	for _, where := range e.leaks(typedOne) {
		t.Errorf("after closing, the value is in %s", where)
	}
}
