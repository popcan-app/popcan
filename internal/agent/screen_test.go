package agent_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
)

func TestOnlyAMessageOfTheOwnerCountsAsAsking(t *testing.T) {
	seen := make(chan agent.Chat, 1)
	e := bareWith(t, false, func(d *agent.Deps) {
		d.Work = func(ctx context.Context, c agent.Chat) (context.Context, func()) {
			seen <- c
			return ctx, func() {}
		}
	})
	if _, err := e.svc.Connect(t.Context(), agent.NewConnection{Name: "Main", Provider: agent.ProviderAnthropic, Model: "claude-sonnet-5-5", APIKey: "test-key-main"}); err != nil {
		t.Fatal(err)
	}
	c, err := e.svc.Create(t.Context(), "", agent.SourceChat, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		name string
		ctx  context.Context
		send func(context.Context, string, string) (agent.Chat, error)
		want bool
	}{
		{"the owner writes", agent.OwnerWrote(t.Context()), e.svc.Send, true},
		{"a schedule of the owner", agent.AsOwner(t.Context()), e.svc.Send, false},
		{"an answer in the Inbox", agent.OwnerWrote(t.Context()), e.svc.GoOn, false},
		{"a token", t.Context(), e.svc.Send, false},
	} {
		if _, err := x.send(x.ctx, c.ID, "Go on"); err != nil {
			t.Fatal(x.name, err)
		}
		if got := <-seen; got.Asked.IsZero() == x.want {
			t.Errorf("%s: %v", x.name, got.Asked)
		}
		if _, err := e.svc.Wait(t.Context(), c.ID, time.Minute); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOnlyTheOwnerHandsThePhoneOver(t *testing.T) {
	gave := 0
	e := bareWith(t, false, func(d *agent.Deps) {
		d.GiveScreen = func(chat string) error {
			if chat != "chat_waits" {
				return errors.New("not waiting")
			}
			gave++
			return nil
		}
	})
	agent.Register(e.api.API, e.svc)
	e.api.Start()
	e.api.Owner()
	_, token, err := e.api.Auth.CreateAPIToken(t.Context(), "r", []string{"agent.chat", "devices.write"})
	if err != nil {
		t.Fatal(err)
	}
	if code, body := e.api.Do(http.MethodPost, "/api/v1/agent/chats/chat_waits/screen", ""); code >= 300 || gave != 1 {
		t.Fatal(code, body)
	}
	if code, body := e.api.Do(http.MethodPost, "/api/v1/agent/chats/chat_idle/screen", ""); code != http.StatusConflict {
		t.Fatal(code, body)
	}
	e.api.Token = token
	if code, body := e.api.Do(http.MethodPost, "/api/v1/agent/chats/chat_waits/screen", ""); code != http.StatusForbidden || gave != 1 {
		t.Fatal(code, body)
	}
}
