package agent_test

import (
	"bufio"
	"net/http"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/auth"
)

func listen(t *testing.T, e env, chat, token string) (*http.Response, func() (string, bool)) {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, e.api.Server.URL+"/api/v1/agent/chats/"+chat+"/events", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	lines := make(chan string, 64)
	go func() {
		defer close(lines)
		for sc := bufio.NewScanner(res.Body); sc.Scan(); {
			if sc.Text() != "" {
				lines <- sc.Text()
			}
		}
	}()
	return res, func() (string, bool) {
		select {
		case l, ok := <-lines:
			return l, ok
		case <-time.After(10 * time.Second):
			t.Fatal("nothing came")
		}
		return "", false
	}
}

func TestChatEventsSayOnlyThatTheChatChanged(t *testing.T) {
	e := setup(t)
	agent.Register(e.api.API, e.svc)
	e.api.Start()
	_, tok, err := e.api.Auth.CreateAPIToken(t.Context(), "reader", []string{"agent.read"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := e.svc.Create(t.Context(), "", agent.SourceChat, "")
	if err != nil {
		t.Fatal(err)
	}
	res, next := listen(t, e, c.ID, tok)
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatal(res.StatusCode, res.Header)
	}
	if l, _ := next(); l != "retry: 2000" {
		t.Fatal(l)
	}
	if _, err := e.svc.Send(t.Context(), c.ID, "Hello"); err != nil {
		t.Fatal(err)
	}
	if l, _ := next(); l != "event: changed" {
		t.Fatal(l)
	}
	if l, _ := next(); l != "data: 1" {
		t.Fatal("the event says more than that the chat changed: ", l)
	}
	if _, err := e.svc.Wait(t.Context(), c.ID, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	e.svc.Ring(c.ID)
	if l, _ := next(); l != "event: changed" {
		t.Fatal(l)
	}
	e.svc.CloseStreams()
	for {
		if _, ok := next(); !ok {
			break
		}
	}
}

func TestChatEventsAreForReadersOfThatChat(t *testing.T) {
	e := setup(t)
	agent.Register(e.api.API, e.svc)
	e.api.Start()
	c, err := e.svc.Create(t.Context(), "", agent.SourceChat, "")
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := e.api.Do(http.MethodGet, "/api/v1/agent/chats/"+c.ID+"/events", ""); code != http.StatusUnauthorized {
		t.Fatal("a stranger listens", code)
	}
	_, other, err := e.api.Auth.CreateAPIToken(t.Context(), "other", []string{"skills.read"})
	if err != nil {
		t.Fatal(err)
	}
	_, lite, _, err := e.api.Auth.CreateOwnerToken(t.Context(), "lite", []string{"agent.read", "agent.chat"}, 0, auth.ModeLite)
	if err != nil {
		t.Fatal(err)
	}
	_, reader, err := e.api.Auth.CreateAPIToken(t.Context(), "reader", []string{"agent.read"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		token, chat string
		code        int
	}{
		{other, c.ID, http.StatusForbidden},
		{lite, c.ID, http.StatusForbidden},
		{reader, "chat_none", http.StatusNotFound},
	} {
		e.api.Token = tc.token
		if code, _ := e.api.Do(http.MethodGet, "/api/v1/agent/chats/"+tc.chat+"/events", ""); code != tc.code {
			t.Errorf("%s: %d, want %d", tc.chat, code, tc.code)
		}
	}
}
