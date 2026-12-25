package agent_test

import (
	"bufio"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/bell"
	"github.com/popcan-app/popcan/internal/usage"
)

type stream struct {
	t     *testing.T
	lines chan string
}

func (s stream) wait(d time.Duration) (line string, ok, came bool) {
	select {
	case l, ok := <-s.lines:
		return l, ok, true
	case <-time.After(d):
		return "", false, false
	}
}

func (s stream) next() (string, bool) {
	s.t.Helper()
	l, ok, came := s.wait(10 * time.Second)
	if !came {
		s.t.Fatal("nothing came")
	}
	return l, ok
}

func (s stream) quiet() {
	s.t.Helper()
	for {
		_, ok, came := s.wait(500 * time.Millisecond)
		if !came {
			return
		}
		if !ok {
			s.t.Fatal("the stream ended")
		}
	}
}

func (s stream) ends() {
	s.t.Helper()
	for {
		if _, ok := s.next(); !ok {
			return
		}
	}
}

func listen(t *testing.T, e env, chat, token string) (*http.Response, stream) {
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
	return res, stream{t: t, lines: lines}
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
	res, st := listen(t, e, c.ID, tok)
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatal(res.StatusCode, res.Header)
	}
	if l, _ := st.next(); l != "retry: 2000" {
		t.Fatal(l)
	}
	if _, err := e.svc.Send(t.Context(), c.ID, "Hello"); err != nil {
		t.Fatal(err)
	}
	if l, _ := st.next(); l != "event: changed" {
		t.Fatal(l)
	}
	if l, _ := st.next(); l != "data: 1" {
		t.Fatal("the event says more than that the chat changed: ", l)
	}
	if _, err := e.svc.Wait(t.Context(), c.ID, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	st.quiet()
	e.svc.Ring(c.ID)
	if l, _ := st.next(); l != "event: changed" {
		t.Fatal(l)
	}
	e.svc.CloseStreams()
	st.ends()
}

func reader(t *testing.T, e env) string {
	t.Helper()
	agent.Register(e.api.API, e.svc)
	e.api.Start()
	_, tok, err := e.api.Auth.CreateAPIToken(t.Context(), "reader", []string{"agent.read"})
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestAChatThatIsGoneEndsItsStreams(t *testing.T) {
	e := setup(t)
	tok := reader(t, e)
	deleted, err := e.svc.Create(t.Context(), "", agent.SourceChat, "")
	if err != nil {
		t.Fatal(err)
	}
	_, st := listen(t, e, deleted.ID, tok)
	st.next()
	if err := e.svc.Delete(t.Context(), deleted.ID); err != nil {
		t.Fatal(err)
	}
	if l, _ := st.next(); l != "event: changed" {
		t.Fatal(l)
	}
	st.ends()

	for range agent.MaxChats {
		if _, err := e.svc.Create(t.Context(), "", agent.SourceChat, ""); err != nil {
			t.Fatal(err)
		}
	}
	all, err := e.svc.List(t.Context(), agent.MaxChats)
	if err != nil || len(all) != agent.MaxChats {
		t.Fatal(len(all), err)
	}
	oldest := slices.MinFunc(all, func(a, b agent.Chat) int { return strings.Compare(a.ID, b.ID) })
	_, st = listen(t, e, oldest.ID, tok)
	st.next()
	if _, err := e.svc.Create(t.Context(), "", agent.SourceChat, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Get(t.Context(), oldest.ID); !errors.Is(err, agent.ErrNotFound) {
		t.Fatal("the oldest chat was kept", err)
	}
	if l, _ := st.next(); l != "event: changed" {
		t.Fatal(l)
	}
	st.ends()
}

func TestChatStreamsAreFewAndShort(t *testing.T) {
	agent.SetChatStreamLife(t, 300*time.Millisecond)
	e := setup(t)
	tok := reader(t, e)
	c, err := e.svc.Create(t.Context(), "", agent.SourceChat, "")
	if err != nil {
		t.Fatal(err)
	}
	_, st := listen(t, e, c.ID, tok)
	st.next()
	st.ends()

	agent.SetChatStreamLife(t, time.Hour)
	for range bell.MaxListeners {
		if res, st := listen(t, e, c.ID, tok); res.StatusCode != http.StatusOK {
			t.Fatal(res.StatusCode)
		} else {
			st.next()
		}
	}
	if res, _ := listen(t, e, c.ID, tok); res.StatusCode != http.StatusServiceUnavailable {
		t.Fatal("one stream too many was let in", res.StatusCode)
	}
	e.svc.CloseStreams()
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

func TestADeletedChatLeavesNoWordsInTheUsage(t *testing.T) {
	e := setup(t)
	ctx := t.Context()
	c, _ := run(t, e, "Zebra crossing")
	words := func() (n int) {
		if err := e.api.Store.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM usage WHERE label = ?`, c.Title).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if words() == 0 {
		t.Fatal("the title was not recorded")
	}
	if err := usage.New(e.api.Store.Q, time.Now, time.UTC).Prune(ctx); err != nil || words() == 0 {
		t.Fatal("a chat that is still there lost its title", err)
	}
	if err := e.svc.Delete(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if words() != 0 {
		t.Fatal("the title of a deleted chat stays")
	}
}
