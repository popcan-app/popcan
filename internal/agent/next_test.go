package agent_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/inbox"
)

func gated(t *testing.T) (env, agent.Chat, context.Context) {
	t.Helper()
	e := setup(t)
	e.model.gate = make(chan struct{})
	ctx := agent.OwnerWrote(t.Context())
	c, err := e.svc.Create(ctx, "", agent.SourceChat, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Send(ctx, c.ID, "First"); err != nil {
		t.Fatal(err)
	}
	return e, c, ctx
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never: " + what)
		}
	}
}

func said(t *testing.T, e env, id string) []string {
	t.Helper()
	v, err := e.svc.View(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, it := range v.Items {
		if it.Role == "you" {
			out = append(out, it.Text)
		}
	}
	return out
}

func TestAMessageWaitsUntilTheAgentIsDone(t *testing.T) {
	e, c, ctx := gated(t)
	f, err := e.svc.Upload(ctx, "owner", "a.txt", []byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SendFiles(ctx, c.ID, "Second", agent.Attached{}); !errors.Is(err, agent.ErrRunning) {
		t.Fatal(err)
	}
	if _, err := e.svc.SendOrQueue(ctx, c.ID, "Second", agent.Attached{By: "owner", IDs: []string{f.ID}}); err != nil {
		t.Fatal(err)
	}
	other, err := e.svc.Upload(ctx, "owner", "b.txt", []byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SendOrQueue(ctx, c.ID, "Third", agent.Attached{By: "owner", IDs: []string{other.ID}}); !errors.Is(err, agent.ErrNextFull) {
		t.Fatal(err)
	}
	if err := e.svc.DropUpload(ctx, "owner", other.ID); err != nil {
		t.Fatal("the file of a refused message is not the owner's again:", err)
	}
	if err := e.svc.DropUpload(ctx, "owner", f.ID); !errors.Is(err, agent.ErrFileGone) {
		t.Fatal("the file of a waiting message can be swept away:", err)
	}
	v, err := e.svc.View(ctx, c.ID)
	if err != nil || v.Queued == nil || v.Queued.Text != "Second" || len(v.Queued.Files) != 1 || v.Queued.At == 0 {
		t.Fatalf("%+v %v", v.Queued, err)
	}
	e.model.gate <- struct{}{}
	until(t, "the message goes out", func() bool { return len(said(t, e, c.ID)) == 2 })
	if l := e.svc.Live(); len(l) != 1 || l[0].Chat.Asked.Unix() != v.Queued.At {
		t.Fatalf("%+v", l)
	}
	close(e.model.gate)
	if _, err := e.svc.Wait(ctx, c.ID, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	v, _ = e.svc.View(ctx, c.ID)
	if v.Queued != nil || !slices.Equal(said(t, e, c.ID), []string{"First", "Second"}) || len(v.Items[2].Files) != 1 {
		t.Fatalf("%+v", v)
	}
}

func TestAMessageStaysAfterAStop(t *testing.T) {
	e, c, ctx := gated(t)
	f, err := e.svc.Upload(ctx, "owner", "a.txt", []byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SendOrQueue(ctx, c.ID, "Second", agent.Attached{By: "owner", IDs: []string{f.ID}}); err != nil {
		t.Fatal(err)
	}
	e.svc.Stop(ctx, c.ID)
	if got, err := e.svc.Wait(ctx, c.ID, 5*time.Second); err != nil || !got.Stopped() {
		t.Fatal(got, err)
	}
	m, err := e.svc.TakeNext(ctx, c.ID)
	if err != nil || m.Text != "Second" || len(m.Files) != 1 {
		t.Fatal(m, err)
	}
	if _, err := e.svc.TakeNext(ctx, c.ID); !errors.Is(err, agent.ErrNoNext) {
		t.Fatal(err)
	}
	close(e.model.gate)
	if _, err := e.svc.SendFiles(ctx, c.ID, m.Text, agent.Attached{By: "owner", IDs: []string{f.ID}}); err != nil {
		t.Fatal(err)
	}
}

func TestSendNowStopsAndSends(t *testing.T) {
	e, c, ctx := gated(t)
	if _, err := e.svc.SendNext(ctx, c.ID); !errors.Is(err, agent.ErrNoNext) {
		t.Fatal(err)
	}
	if len(e.svc.Live()) != 1 {
		t.Fatal("nothing waited and the run was stopped")
	}
	if _, err := e.svc.SendOrQueue(ctx, c.ID, "Second", agent.Attached{}); err != nil {
		t.Fatal(err)
	}
	got, err := e.svc.SendNext(ctx, c.ID)
	if err != nil || got.Status != agent.StatusRunning {
		t.Fatal(got, err)
	}
	close(e.model.gate)
	if _, err := e.svc.Wait(ctx, c.ID, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if s := said(t, e, c.ID); !slices.Equal(s, []string{"First", "Second"}) {
		t.Fatal(s)
	}
}

func TestAMessageWaitsWhileTheAgentAsks(t *testing.T) {
	e, c, ctx := gated(t)
	if _, err := e.svc.SendOrQueue(ctx, c.ID, "Second", agent.Attached{}); err != nil {
		t.Fatal(err)
	}
	e.asks.mu.Lock()
	e.asks.open = []inbox.InboxItem{{ID: "inb_1", Kind: inbox.KindQuestion, Chat: c.ID}}
	e.asks.mu.Unlock()
	close(e.model.gate)
	if _, err := e.svc.Wait(ctx, c.ID, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if s := said(t, e, c.ID); len(s) != 1 {
		t.Fatal(s)
	}
	e.asks.answered("inb_1")
	if _, err := e.svc.GoOnAnswer(ctx, c.ID, "The owner answered: M. Go on.", "Which size?", "M"); err != nil {
		t.Fatal(err)
	}
	until(t, "the message goes out after the answer", func() bool { return len(said(t, e, c.ID)) == 3 })
	v, _ := e.svc.View(ctx, c.ID)
	i := slices.IndexFunc(v.Items, func(it agent.ChatItem) bool { return it.Question != "" })
	if i < 0 || v.Items[i].Text != "M" || v.Items[i].Question != "Which size?" || v.Items[i].Role != "you" {
		t.Fatalf("%+v", v.Items)
	}
	e.model.mu.Lock()
	defer e.model.mu.Unlock()
	last := e.model.seen[1].Messages
	if b := last[len(last)-1].Content[0]; !strings.HasPrefix(b.Text, "The owner answered") || b.Reply != nil {
		t.Fatalf("%+v", b)
	}
}

func TestAMessageWaitsForAnAnswerOnItsWay(t *testing.T) {
	var unread atomic.Bool
	e := bareWith(t, false, func(d *agent.Deps) {
		d.Unread = func(context.Context, string) bool { return unread.Load() }
	})
	if _, err := e.svc.Connect(t.Context(), agent.NewConnection{Name: "Main", Provider: agent.ProviderAnthropic, Model: "m", APIKey: "k"}); err != nil {
		t.Fatal(err)
	}
	e.model.gate = make(chan struct{})
	unread.Store(true)
	ctx := agent.OwnerWrote(t.Context())
	id := e.fresh(t, agent.SourceChat)
	if _, err := e.svc.Send(ctx, id, "First"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SendOrQueue(ctx, id, "Second", agent.Attached{}); err != nil {
		t.Fatal(err)
	}
	close(e.model.gate)
	if err := e.svc.Settle(ctx); err != nil {
		t.Fatal(err)
	}
	unread.Store(false)
	if _, err := e.svc.GoOnAnswer(ctx, id, "The owner does not want to answer.", "Which size?", ""); err != nil {
		t.Fatal(err)
	}
	until(t, "the message goes out", func() bool { return len(said(t, e, id)) == 3 })
	if s := said(t, e, id); !slices.Equal(s, []string{"First", "", "Second"}) {
		t.Fatalf("%q", s)
	}
}

func TestAWaitingMessageAfterARestart(t *testing.T) {
	for name, tc := range map[string]struct {
		status, err string
		sent        int
	}{
		"it had ended":   {agent.StatusIdle, "", 1},
		"it was running": {agent.StatusRunning, "", 0},
		"it was stopped": {agent.StatusIdle, "stopped", 0},
		"it ended badly": {agent.StatusFailed, "the agent failed", 0},
	} {
		t.Run(name, func(t *testing.T) {
			e := setup(t)
			ctx := t.Context()
			c, err := e.svc.Create(ctx, "", agent.SourceChat, "")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := e.api.Store.DB.ExecContext(ctx, `UPDATE agent_chats SET status = ?, error = ?, next_message = '{"text":"Second","at":5,"owner":true}' WHERE id = ?`, tc.status, tc.err, c.ID); err != nil {
				t.Fatal(err)
			}
			e.svc.Start(ctx)
			if tc.sent > 0 {
				until(t, "it goes out", func() bool { return len(said(t, e, c.ID)) == 1 })
				return
			}
			time.Sleep(50 * time.Millisecond)
			if s := said(t, e, c.ID); len(s) != 0 {
				t.Fatal(s)
			}
		})
	}
}

func TestAWaitingMessageFindsRoomLater(t *testing.T) {
	e := bareWith(t, false, func(d *agent.Deps) { d.Limit = func() int { return 1 } })
	if _, err := e.svc.Connect(t.Context(), agent.NewConnection{Name: "Main", Provider: agent.ProviderAnthropic, Model: "m", APIKey: "k"}); err != nil {
		t.Fatal(err)
	}
	e.model.gate = make(chan struct{})
	ctx := t.Context()
	busy, _ := e.svc.Create(ctx, "", agent.SourceChat, "")
	c, _ := e.svc.Create(ctx, "", agent.SourceChat, "")
	if _, err := e.svc.Send(ctx, busy.ID, "Work"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.api.Store.DB.ExecContext(ctx, `UPDATE agent_chats SET next_message = '{"text":"Second","at":5}' WHERE id = ?`, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SendNext(ctx, c.ID); !errors.Is(err, agent.ErrBusy) {
		t.Fatal(err)
	}
	close(e.model.gate)
	until(t, "it goes out", func() bool { return len(said(t, e, c.ID)) == 1 })
}

func TestStopAndTheEndOfARunSendAMessageOnce(t *testing.T) {
	for range 30 {
		e, c, ctx := gated(t)
		if _, err := e.svc.SendOrQueue(ctx, c.ID, "Second", agent.Attached{}); err != nil {
			t.Fatal(err)
		}
		go close(e.model.gate)
		if _, err := e.svc.SendNext(ctx, c.ID); err != nil && !errors.Is(err, agent.ErrNoNext) {
			t.Fatal(err)
		}
		until(t, "everything ends", func() bool { return len(e.svc.Live()) == 0 && len(said(t, e, c.ID)) == 2 })
	}
}
