package agent_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agentcli/fake"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/tasks"
)

type restarts struct {
	env
	deps *agent.Deps
}

func restartable(t *testing.T) restarts {
	t.Helper()
	d := &agent.Deps{}
	e := bareWith(t, false, func(x *agent.Deps) { *d = *x })
	if _, err := e.svc.Connect(t.Context(), agent.NewConnection{Name: "Main", Provider: agent.ProviderAnthropic, Model: "claude-sonnet-5-5", APIKey: "test-key-main"}); err != nil {
		t.Fatal(err)
	}
	return restarts{e, d}
}

// again is the server after a restart.
func (r *restarts) again(t *testing.T) {
	t.Helper()
	_ = r.svc.Close()
	r.svc = agent.New(*r.deps)
	r.svc.SetCutPause(5 * time.Millisecond)
	svc := r.svc
	t.Cleanup(func() { _ = svc.Close() })
	svc.Start(t.Context())
}

func (r *restarts) sql(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := r.api.Store.DB.ExecContext(t.Context(), q, args...); err != nil {
		t.Fatal(err)
	}
}

func (r *restarts) working(t *testing.T, source, text string) string {
	t.Helper()
	ctx := agent.OwnerWrote(t.Context())
	c, err := r.svc.Create(ctx, "", source, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Send(ctx, c.ID, text); err != nil {
		t.Fatal(err)
	}
	return c.ID
}

func (r *restarts) settled(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := r.svc.Settle(ctx); err != nil {
		t.Fatal(err)
	}
}

func (r *restarts) get(t *testing.T, id string) agent.Chat {
	t.Helper()
	c, err := r.svc.Get(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func lastWords(r agent.Request) string {
	var out []string
	for _, b := range r.Messages[len(r.Messages)-1].Content {
		out = append(out, b.Text)
	}
	return strings.Join(out, "\n")
}

func TestAChatCutOffByARestartGoesOnOnce(t *testing.T) {
	for _, crash := range []bool{false, true} {
		r := restartable(t)
		if !crash {
			r.model.gate = make(chan struct{})
		}
		id := r.working(t, agent.SourceChat, "Put my card of Greenleaf into the Wallet")
		if crash {
			r.settled(t)
			r.sql(t, "UPDATE agent_chats SET status = 'running' WHERE id = ?", id)
		}
		r.again(t)
		if c := r.get(t, id); c.Cut != agent.CutGoesOn || c.Status != agent.StatusFailed {
			t.Fatalf("crash %v: %+v", crash, c)
		}
		r.model.gate, r.model.seen = nil, nil
		r.svc.GoOnCut(t.Context())
		until(t, "it goes on", func() bool { return r.get(t, id).Status == agent.StatusIdle })
		v, err := r.svc.View(t.Context(), id)
		if err != nil || v.Chat.Cut != "" || v.Chat.Error != "" {
			t.Fatalf("%+v %v", v.Chat, err)
		}
		i := slices.IndexFunc(v.Items, func(it agent.ChatItem) bool { return it.Role == "popcan" })
		if i < 0 || v.Items[i].Said != agent.SaidRestarted || strings.Contains(v.Items[i].Text, "look before you repeat") {
			t.Fatalf("%+v", v.Items)
		}
		if w := lastWords(r.model.seen[0]); !strings.Contains(w, "may or may not have happened") || !strings.Contains(w, "no yes counts for a second time") {
			t.Fatal(w)
		}

		r.sql(t, "UPDATE agent_chats SET status = 'running' WHERE id = ?", id)
		asked := len(r.model.seen)
		r.again(t)
		r.svc.GoOnCut(t.Context())
		r.settled(t)
		if c := r.get(t, id); c.Cut != agent.CutRests || len(r.model.seen) != asked {
			t.Fatalf("a chat that was cut off twice went on again: %+v", c)
		}
		if _, err := r.svc.Send(agent.OwnerWrote(t.Context()), id, "Continue"); err != nil {
			t.Fatal(err)
		}
		r.settled(t)
		if w := lastWords(r.model.seen[asked]); !strings.HasPrefix(w, "Continue\n") || !strings.Contains(w, "may or may not have happened") {
			t.Fatal(w)
		}
	}
}

func TestACutChatGoesOnWithWhatTheOwnerWrote(t *testing.T) {
	r := restartable(t)
	r.model.gate = make(chan struct{})
	id := r.working(t, agent.SourceChat, "First")
	if _, err := r.svc.SendOrQueue(agent.OwnerWrote(t.Context()), id, "And the coupons?", agent.Attached{}); err != nil {
		t.Fatal(err)
	}
	r.again(t)
	r.model.gate = nil
	r.svc.GoOnCut(t.Context())
	until(t, "it goes on", func() bool { return r.get(t, id).Status == agent.StatusIdle })
	if got := said(t, r.env, id); !slices.Equal(got, []string{"First", "And the coupons?"}) {
		t.Fatal(got)
	}
	if w := lastWords(r.model.seen[len(r.model.seen)-1]); !strings.Contains(w, "may or may not have happened") {
		t.Fatal(w)
	}
}

func TestWhatDoesNotGoOnAfterARestart(t *testing.T) {
	r := restartable(t)
	r.model.gate = make(chan struct{})
	stopped := r.working(t, agent.SourceChat, "Stop me")
	r.svc.Stop(t.Context(), stopped)
	if _, err := r.svc.Wait(t.Context(), stopped, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	repair := r.working(t, agent.SourceRepair, "Repair it")
	old := r.working(t, agent.SourceChat, "Long ago")
	task, err := r.svc.RunTask(t.Context(), tasks.Task{ID: "task_a", Name: "News", Prompt: "Read the news"}, true)
	if err != nil {
		t.Fatal(err)
	}
	_ = r.svc.Close()
	r.sql(t, "UPDATE agent_chats SET updated_at = updated_at - 90000 WHERE id = ?", old)
	r.sql(t, "INSERT INTO agent_chats (id, title, source, task_id, created_at, updated_at) VALUES ('chat_newer', 'News', 'task', 'task_a', 1, 1)")
	r.model.gate, r.model.seen = nil, nil
	r.again(t)
	told := make(chan string, 8)
	r.svc.OnFinish(func(c agent.Chat) { told <- c.ID })
	r.svc.GoOnCut(t.Context())
	until(t, "all rest", func() bool { return len(told) == 3 })
	heard := []string{<-told, <-told, <-told}
	if c := r.get(t, stopped); !c.Stopped() || c.Cut != "" {
		t.Fatalf("%+v", c)
	}
	for _, id := range []string{repair, old, task} {
		if c := r.get(t, id); c.Cut != agent.CutRests || !slices.Contains(heard, id) {
			t.Errorf("%s: %+v, told %v", c.Title, c, heard)
		}
	}
	if len(r.model.seen) != 0 {
		t.Fatal(len(r.model.seen), "requests")
	}
}

func TestAStopBeforeACutChatGoesOnHolds(t *testing.T) {
	r := restartable(t)
	r.model.gate = make(chan struct{})
	id := r.working(t, agent.SourceChat, "First")
	r.again(t)
	r.svc.Stop(t.Context(), id)
	r.svc.GoOnCut(t.Context())
	r.settled(t)
	if c := r.get(t, id); !c.Stopped() || c.Cut != "" {
		t.Fatalf("%+v", c)
	}
}

func TestCutChatsWaitForRoomAndForTheirAgent(t *testing.T) {
	r := restartable(t)
	r.deps.Limit = func() int { return 1 }
	r.model.gate = make(chan struct{})
	ids := []string{r.working(t, agent.SourceChat, "One"), r.working(t, agent.SourceChat, "Two"), r.working(t, agent.SourceChat, "Three")}
	r.again(t)
	r.svc.GoOnCut(t.Context())
	until(t, "one goes on", func() bool { return len(r.svc.Live()) == 1 })
	time.Sleep(30 * time.Millisecond)
	if n := len(r.svc.Live()); n != 1 {
		t.Fatal(n, "run at once")
	}
	close(r.model.gate)
	until(t, "all go on", func() bool {
		return !slices.ContainsFunc(ids, func(id string) bool { return r.get(t, id).Status != agent.StatusIdle })
	})
}

func TestACutChatOfAnAgentAppGoesOnInItsConversation(t *testing.T) {
	d := &agent.Deps{}
	x := externalWith(t, func(dd *agent.Deps) { *d = *dd })
	r := restarts{x.env, d}
	began := make(chan struct{})
	x.script(func(c *fake.CLI) {
		c.Session("s1")
		c.Usage(30, 5)
		c.Use("device_status", `{}`)
		close(began)
		<-c.Context().Done()
	})
	id := r.working(t, agent.SourceChat, "Look at the phone")
	<-began
	if row, err := r.q.GetAgentChat(t.Context(), id); err != nil || row.Session != "s1" {
		t.Fatal("a crash now would lose the conversation", row.Session, err)
	}
	r.again(t)
	turns := make(chan string, 1)
	x.script(func(c *fake.CLI) {
		turns <- c.Turn.Session + "|" + c.Turn.Prompt
		c.Say("There it is.")
		c.Usage(3, 5)
		c.End("done", 0)
	})
	x.rt.Set(func(r *fake.Runtime) { r.SignedIn = false })
	if err := x.h.Disable(t.Context(), fake.ID, false); err != nil {
		t.Fatal(err)
	}
	r.svc.GoOnCut(t.Context())
	time.Sleep(30 * time.Millisecond)
	if c := r.get(t, id); c.Cut != agent.CutGoesOn {
		t.Fatalf("it did not wait for its agent: %+v", c)
	}
	x.rt.Set(func(r *fake.Runtime) { r.SignedIn = true })
	if err := x.h.Enable(fake.ID); err != nil {
		t.Fatal(err)
	}
	until(t, "it goes on", func() bool { return r.get(t, id).Status == agent.StatusIdle })
	if got := <-turns; !strings.HasPrefix(got, "s1|") || !strings.Contains(got, "may or may not have happened") {
		t.Fatal(got)
	}
}

func TestACutChatOfAClientGoesOnForTheClient(t *testing.T) {
	r := restartable(t)
	r.deps.Token = func(context.Context, string) (auth.Principal, error) {
		return auth.Principal{Kind: "token", TokenID: "tok_1", Mode: auth.ModeLite, Scopes: []string{"agent.chat"}}, nil
	}
	r.sql(t, "INSERT INTO agent_chats (id, title, source, token_id, client, status, created_at, updated_at) VALUES ('chat_client', 'News', 'client', 'tok_1', 'Planner', 'running', ?, ?)", r.deps.Now().Unix(), r.deps.Now().Unix())
	r.again(t)
	r.svc.GoOnCut(t.Context())
	until(t, "it goes on", func() bool { return r.get(t, "chat_client").Status == agent.StatusIdle })
}

func TestNoChatGoesOnAfterARestore(t *testing.T) {
	r := restartable(t)
	r.deps.Restored = true
	r.model.gate = make(chan struct{})
	id := r.working(t, agent.SourceChat, "Order the cake")
	_ = r.svc.Close()
	r.model.gate, r.model.seen = nil, nil
	r.again(t)
	r.svc.GoOnCut(t.Context())
	r.settled(t)
	if c := r.get(t, id); c.Cut != agent.CutRests || len(r.model.seen) != 0 {
		t.Fatalf("%+v, %d requests", c, len(r.model.seen))
	}
}
