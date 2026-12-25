package agent_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/inbox"
)

// answering puts an answer between the look at what a chat waits for and what Stop does then.
type answering struct {
	open func()
}

func (a *answering) PendingForChat(context.Context, string) ([]inbox.InboxItem, error) {
	a.open()
	return []inbox.InboxItem{{ID: "inb_1", Status: inbox.StatusPending}}, nil
}

func (*answering) Shown(_ context.Context, items []inbox.InboxItem) []inbox.InboxItem { return items }

func TestStopMeetsTheRunAfterAnAnswer(t *testing.T) {
	in := &answering{}
	e := bareWith(t, false, func(d *agent.Deps) { d.Inbox = in })
	ctx := t.Context()
	if _, err := e.svc.Connect(ctx, agent.NewConnection{Name: "Main", Provider: agent.ProviderAnthropic, Model: "claude-sonnet-5-5", APIKey: "test-key-main"}); err != nil {
		t.Fatal(err)
	}
	e.model.gate = make(chan struct{})
	c, err := e.svc.Create(ctx, "", agent.SourceChat, "")
	if err != nil {
		t.Fatal(err)
	}
	in.open = func() {
		if _, err := e.svc.Send(ctx, c.ID, "Go on"); err != nil {
			t.Error(err)
		}
	}
	told := make(chan agent.Chat, 2)
	e.svc.OnFinish(func(c agent.Chat) { told <- c })
	e.svc.Stop(ctx, c.ID)
	if got, err := e.svc.Wait(ctx, c.ID, time.Minute); err != nil || !got.Stopped() {
		t.Fatalf("the new run goes on after Stop: %+v %v", got, err)
	}
	if got := <-told; !got.Stopped() || len(e.svc.Live()) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestStopOfAWaitingChatHoldsUntilTheNextMessage(t *testing.T) {
	in := &answering{open: func() {}}
	e := bareWith(t, false, func(d *agent.Deps) { d.Inbox = in })
	ctx := t.Context()
	if _, err := e.svc.Connect(ctx, agent.NewConnection{Name: "Main", Provider: agent.ProviderAnthropic, Model: "claude-sonnet-5-5", APIKey: "test-key-main"}); err != nil {
		t.Fatal(err)
	}
	c, err := e.svc.Create(ctx, "", agent.SourceChat, "")
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Stop(ctx, c.ID)
	if got, _ := e.svc.Get(ctx, c.ID); !got.Stopped() {
		t.Fatalf("%+v", got)
	}
	if _, err := e.svc.GoOn(ctx, c.ID, "The owner answered"); !errors.Is(err, agent.ErrStopped) {
		t.Fatalf("an answer starts a stopped chat again: %v", err)
	}
	if got, _ := e.svc.Get(ctx, c.ID); !got.Stopped() {
		t.Fatalf("%+v", got)
	}
	if _, err := e.svc.Send(ctx, c.ID, "Go on"); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.svc.Wait(ctx, c.ID, time.Minute); got.Stopped() || got.Status != agent.StatusIdle {
		t.Fatalf("%+v", got)
	}
}
