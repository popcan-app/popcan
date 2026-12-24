package app

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/store"
)

func TestAnInboxRequestRingsItsChat(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	srv := httptest.NewServer(a.Handler())
	defer srv.Close()
	_, token, err := a.Auth.CreateAPIToken(ctx, "reader", []string{"agent.read"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := a.Agents.Agent.Create(ctx, "", agent.SourceChat, "")
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/api/v1/agent/chats/"+c.ID+"/events", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := srv.Client().Do(req)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatal(err, res)
	}
	defer func() { _ = res.Body.Close() }()
	lines := make(chan string, 16)
	go func() {
		for sc := bufio.NewScanner(res.Body); sc.Scan(); {
			if sc.Text() != "" {
				lines <- sc.Text()
			}
		}
	}()
	next := func() string {
		select {
		case l := <-lines:
			return l
		case <-time.After(10 * time.Second):
			t.Fatal("nothing came")
			return ""
		}
	}
	if l := next(); l != "retry: 2000" {
		t.Fatal(l)
	}
	if _, err := a.Surfaces.Inbox.RequestApproval(ctx, inbox.ApprovalRequest{Asker: agent.ApprovalAsker, Ref: "r", Title: "Allow it?", Chat: c.ID, TTL: time.Hour}); err != nil {
		t.Fatal(err)
	}
	if l := next(); l != "event: changed" {
		t.Fatal("the chat did not hear its request: ", l)
	}
}
