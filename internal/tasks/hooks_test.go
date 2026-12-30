package tasks_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/tasks"
)

type hookAccess struct {
	fakeAccess
	needs []string
}

func (f hookAccess) Authorize(_ context.Context, c skills.Caller, _, _ string) (skills.Grant, error) {
	for _, n := range f.needs {
		if c.Allow != nil && !c.Allow(n) {
			return skills.Grant{}, skills.ErrDenied
		}
	}
	return skills.Grant{Needs: f.needs}, nil
}

type hookEnv struct {
	svc  *tasks.Service
	runs *fakeRuns
	c    *clock
	st   *store.Store
	acc  hookAccess
	told []string
}

func newHookEnv(t *testing.T, path string, at time.Time) *hookEnv {
	t.Helper()
	st, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := &hookEnv{runs: &fakeRuns{}, c: &clock{t: at}, st: st}
	e.acc = hookAccess{needs: []string{"mail"}, tokens: map[string][]string{"tok_mail": {"mail.read"}, "tok_chat": {"agent.chat"}, "tok_both": {"agent.chat", "mail.read"}}}
	e.svc = tasks.New(st.Q, e.runs, tasks.Access{Skills: e.acc, Tokens: e.acc, Agent: func(context.Context) []string { return []string{"mail.read"} }}, e.c.now, time.UTC)
	e.svc.OnEvent(func(t tasks.Task, n tasks.Notice) { e.told = append(e.told, n.Kind+" "+n.What) })
	return e
}

var noon = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

func invoice(run string, from ...string) map[string]declare.Declared {
	return map[string]declare.Declared{"shop": {Hooks: []declare.DeclaredHook{{Run: run, Title: "Invoices", On: hooks.Mail, From: from}}}}
}

func (e *hookEnv) mail(id, text string) hooks.Event {
	return hooks.Event{Kind: hooks.Mail, ID: id, At: e.c.t.UnixMilli(), From: "billing@shop.example", Text: text}
}

// finish ends the run the last event started and lets enough time pass for the next one to be somebody else's.
func (e *hookEnv) finish(t *testing.T, id string) {
	t.Helper()
	got, err := e.svc.Get(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Report(t.Context(), id, got.LastRunID, runs.StatusDone)
	e.c.t = e.c.t.Add(time.Minute)
}

func (e *hookEnv) sync(t *testing.T, all map[string]declare.Declared) tasks.Task {
	t.Helper()
	if err := e.svc.SyncHooks(t.Context(), all); err != nil {
		t.Fatal(err)
	}
	list, err := e.svc.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) == 0 {
		return tasks.Task{}
	}
	return list[0]
}

func TestAHookRunsOncePerEventAlsoAfterARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "popcan.db")
	e := newHookEnv(t, path, noon)
	ctx := t.Context()
	task := e.sync(t, invoice("read", "@shop.example"))
	if task.Source != "skill:shop" || task.Ref != "shop#read" || !task.Enabled || task.Name != "Invoices" {
		t.Fatalf("%+v", task)
	}
	first := e.mail("m1", "Order 1")
	if n := e.svc.Event(ctx, first, true); n != 1 {
		t.Fatal(n)
	}
	if n := e.svc.Event(ctx, first, true); n != 0 {
		t.Fatal("the same event counts twice")
	}
	if n := e.svc.Event(ctx, hooks.Event{Kind: hooks.Mail, ID: "m0", At: first.At, From: "spam@other.example"}, true); n != 0 {
		t.Fatal("a mail the filter keeps out counts")
	}
	if n := e.svc.Pump(ctx); n != 1 || len(e.runs.got) != 1 {
		t.Fatal(n, e.runs.got)
	}
	r := e.runs.got[0]
	var p struct{ Event hooks.Event }
	if r.Event != hooks.Mail || r.Caller.Kind != "task" || r.Caller.ID != task.ID || json.Unmarshal(r.Params, &p) != nil || p.Event.Text != "Order 1" {
		t.Fatalf("%+v %s", r, r.Params)
	}
	if n := e.svc.Event(ctx, e.mail("m2", "Order 2"), true); n != 1 {
		t.Fatal(n)
	}
	e.runs.running = []runs.SkillRun{{ID: r.TaskID, TaskID: task.ID}}
	if n := e.svc.Pump(ctx); n != 0 {
		t.Fatal("two runs of one hook at a time")
	}
	_ = e.st.Close()

	e = newHookEnv(t, path, e.c.t.Add(time.Minute))
	if n := e.svc.Event(ctx, first, true); n != 0 {
		t.Fatal("an event from before the restart counts again")
	}
	if n := e.svc.Pump(ctx); n != 1 || !strings.Contains(string(e.runs.got[0].Params), "Order 2") {
		t.Fatal("the event that waited is lost", n)
	}
	if n := e.svc.Pump(ctx); n != 0 {
		t.Fatal("it ran twice", n)
	}
	rows, err := e.st.Q.QueuedTaskEvents(ctx)
	if err != nil || len(rows) != 0 {
		t.Fatalf("%+v %v", rows, err)
	}
	var kept int
	if err := e.st.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM task_events WHERE payload != ''").Scan(&kept); err != nil || kept != 0 {
		t.Fatalf("the text of %d events is kept after they ran: %v", kept, err)
	}
	if n := e.svc.Event(ctx, hooks.Event{Kind: hooks.Mail, ID: "old", At: e.c.t.Add(-24 * time.Hour).UnixMilli(), From: "billing@shop.example"}, true); n != 0 {
		t.Fatal("an old mail starts a hook")
	}
}

func TestAFullRunQueueKeepsTheEvent(t *testing.T) {
	e := newHookEnv(t, ":memory:", noon)
	e.sync(t, invoice("read", "@shop.example"))
	e.svc.Event(t.Context(), e.mail("m1", "Order 1"), true)
	e.runs.full = true
	if n := e.svc.Pump(t.Context()); n != 0 {
		t.Fatal(n)
	}
	e.runs.full = false
	if n := e.svc.Pump(t.Context()); n != 1 || !strings.Contains(string(e.runs.got[0].Params), "Order 1") {
		t.Fatal("the event is lost", n)
	}
}

func TestAHookThatFeedsItselfRests(t *testing.T) {
	e := newHookEnv(t, ":memory:", noon)
	ctx := t.Context()
	task := e.sync(t, invoice("read", "@shop.example"))
	ran := 0
	for i := range tasks.MaxChain + 3 {
		e.svc.Event(ctx, e.mail(fmt.Sprint("m", i), "x"), true)
		ran += e.svc.Pump(ctx)
		got, _ := e.svc.Get(ctx, task.ID)
		e.svc.Report(ctx, task.ID, got.LastRunID, runs.StatusDone)
		e.c.t = e.c.t.Add(time.Second)
	}
	got, _ := e.svc.Get(ctx, task.ID)
	if ran != tasks.MaxChain || got.RestUntil == 0 || !slices.Contains(e.told, "mail loop") {
		t.Fatalf("%d runs, %+v, %v", ran, got, e.told)
	}
	if _, err := e.svc.SetEnabled(ctx, owner, task.ID, false); err != nil {
		t.Fatal(err)
	}
	if got, err := e.svc.SetEnabled(ctx, owner, task.ID, true); err != nil || got.RestUntil != 0 {
		t.Fatalf("turning it on again does not end the rest: %+v %v", got, err)
	}
	e.c.t = e.c.t.Add(2 * tasks.LoopRest)
	if e.svc.Event(ctx, e.mail("calm", "x"), true) != 1 || e.svc.Pump(ctx) != 1 {
		t.Fatal("it does not run after the rest")
	}
}

func TestRatesAndQueue(t *testing.T) {
	e := newHookEnv(t, ":memory:", noon)
	ctx := t.Context()
	task := e.sync(t, invoice("read", "@shop.example"))
	taken := 0
	for i := range tasks.MaxQueuedEvents + 5 {
		taken += e.svc.Event(ctx, e.mail(fmt.Sprint("burst", i), "x"), true)
	}
	if taken != tasks.MaxQueuedEvents || !slices.Contains(e.told, "mail queue-full") {
		t.Fatal(taken, e.told)
	}
	ran := 0
	for i := range 50 {
		e.svc.Event(ctx, e.mail(fmt.Sprint("more", i), "x"), true)
		if n := e.svc.Pump(ctx); n > 0 {
			ran += n
			e.finish(t, task.ID)
		}
	}
	if ran != tasks.MaxHourScript {
		t.Fatalf("%d runs in an hour", ran)
	}
	e.c.t = e.c.t.Add(time.Hour)
	if e.svc.Pump(ctx) != 1 {
		t.Fatal("the next hour starts nothing")
	}
	e.c.t = e.c.t.Add(25 * time.Hour)
	e.finish(t, task.ID)
	if n := e.svc.Pump(ctx); n != 0 {
		t.Fatal("events from yesterday still run", n)
	}
}

func TestWhatAHookMayRead(t *testing.T) {
	e := newHookEnv(t, ":memory:", noon)
	ctx := t.Context()
	task := e.sync(t, invoice("read", "@shop.example"))
	if n := e.svc.Event(ctx, e.mail("m1", "x"), false); n != 0 {
		t.Fatal("a mail the owner keeps from skills starts a hook")
	}
	if got, _ := e.svc.Get(ctx, task.ID); got.LastStatus != tasks.StatusNoAccess {
		t.Fatal(got.LastStatus)
	}
	if n := e.svc.Event(ctx, e.mail("m1", "x"), true); n != 1 {
		t.Fatal("an event that could not be read is spent")
	}

	narrow := newHookEnv(t, ":memory:", noon)
	narrow.acc.needs = nil
	narrow.svc = tasks.New(narrow.st.Q, narrow.runs, tasks.Access{Skills: narrow.acc}, narrow.c.now, time.UTC)
	var why string
	narrow.svc.OnRefused(func(_ tasks.Task, r string) { why = r })
	narrow.sync(t, invoice("read", "@shop.example"))
	narrow.svc.Event(ctx, narrow.mail("m1", "x"), true)
	if narrow.svc.Pump(ctx); len(narrow.runs.got) != 0 || !strings.Contains(why, "right to read") {
		t.Fatalf("a function without the need for mail got one: %q %+v", why, narrow.runs.got)
	}

	f := &hooks.Filter{On: hooks.Mail, From: []string{"@shop.example"}}
	prompt := tasks.Input{Name: "Read", Kind: "agent", Enabled: true, Prompt: "Read it", Hook: f}
	if _, err := e.svc.Create(ctx, token("tok_chat"), prompt); !errors.Is(err, tasks.ErrDenied) {
		t.Errorf("a token without mail.read waits for mail: %v", err)
	}
	if _, err := e.svc.Create(ctx, token("tok_both"), prompt); err != nil {
		t.Error(err)
	}
	if _, err := e.svc.Create(ctx, owner, prompt); err != nil {
		t.Error(err)
	}
	if _, err := e.svc.AgentCreate(ctx, tasks.Maker{Key: "agent:builtin"}, prompt); !errors.Is(err, tasks.ErrAgentDenied) {
		t.Errorf("an agent made a hook without the owner: %v", err)
	}
	if _, err := e.svc.Create(ctx, owner, tasks.Input{Name: "All", Kind: "agent", Prompt: "x", Hook: &hooks.Filter{On: hooks.Mail}}); !errors.Is(err, hooks.ErrFilter) {
		t.Errorf("a hook on all mail: %v", err)
	}
}

func TestAHookOfASkillBelongsToIt(t *testing.T) {
	e := newHookEnv(t, ":memory:", noon)
	ctx := t.Context()
	task := e.sync(t, invoice("read", "@shop.example"))
	if _, err := e.svc.Update(ctx, owner, task.ID, tasks.Input{Name: "Mine", Kind: "script", Ref: "shop#other", Hook: task.Hook}); !errors.Is(err, tasks.ErrOwned) {
		t.Error(err)
	}
	if err := e.svc.Delete(ctx, task.ID); !errors.Is(err, tasks.ErrOwned) {
		t.Error(err)
	}
	if _, err := e.svc.RunNow(ctx, owner, task.ID); !errors.Is(err, tasks.ErrByEvent) {
		t.Error(err)
	}
	if _, err := e.svc.SetEnabled(ctx, owner, task.ID, false); err != nil {
		t.Fatal(err)
	}
	if n := e.svc.Event(ctx, e.mail("m1", "x"), true); n != 0 {
		t.Fatal("a hook that is off takes events")
	}
	next := e.sync(t, invoice("read", "@shop.example", "billing@bank.example"))
	if next.ID != task.ID || next.Enabled || len(next.Hook.From) != 2 {
		t.Fatalf("the owner's choice did not outlive an edit: %+v", next)
	}
	if gone := e.sync(t, nil); gone.ID != "" {
		t.Fatalf("a hook nobody declares stays: %+v", gone)
	}
}

func TestAPromptHookGetsItsEvent(t *testing.T) {
	e := newHookEnv(t, ":memory:", noon)
	ctx := t.Context()
	a := &firedAgent{}
	e.svc.SetAgent(a)
	f := &hooks.Filter{On: hooks.SMS, Words: []string{"parcel"}}
	if _, err := e.svc.Create(ctx, owner, tasks.Input{Name: "Parcels", Kind: "agent", Enabled: true, Prompt: "Note it", Hook: f, Model: "fast"}); err != nil {
		t.Fatal(err)
	}
	e.svc.Event(ctx, hooks.Event{Kind: hooks.SMS, ID: "s1", At: e.c.t.UnixMilli(), From: "DHL", Text: "Your parcel is here"}, true)
	if e.svc.Pump(ctx) != 1 || a.got.Fired == nil || a.got.Fired.Text != "Your parcel is here" || a.got.Model != "fast" {
		t.Fatalf("%+v", a.got)
	}
	if b, _ := json.Marshal(a.got); strings.Contains(string(b), "parcel is here") {
		t.Fatalf("the API shows the event: %s", b)
	}
	if !e.svc.HasHook(ctx, hooks.SMS) || e.svc.HasHook(ctx, hooks.AppUpdated) {
		t.Fatal("HasHook is wrong")
	}
}

type firedAgent struct{ got tasks.Task }

func (a *firedAgent) RunTask(_ context.Context, t tasks.Task, _ bool) (string, error) {
	a.got = t
	return "chat_1", nil
}

func TestAPromptWithoutATriggerIsStartedByHand(t *testing.T) {
	e := newHookEnv(t, ":memory:", noon)
	ctx := t.Context()
	a := &firedAgent{}
	e.svc.SetAgent(a)
	task, err := e.svc.Create(ctx, owner, tasks.Input{Name: "Look", Kind: "agent", Enabled: true, Prompt: "Look at the phone"})
	if err != nil || task.NextAt != 0 {
		t.Fatalf("%+v %v", task, err)
	}
	if _, err := e.svc.RunNow(ctx, owner, task.ID); err != nil || a.got.ID != task.ID {
		t.Fatal(err)
	}
	if _, err := e.svc.Validate(tasks.Input{Name: "x", Kind: "agent", Prompt: "x", Model: "gpt"}); !errors.Is(err, tasks.ErrInvalid) {
		t.Errorf("a model instead of a role: %v", err)
	}
}

type busyAgent struct {
	firedAgent
	busy bool
}

func (a *busyAgent) RunTask(ctx context.Context, t tasks.Task, owner bool) (string, error) {
	if a.busy {
		return "", fmt.Errorf("%w: too many chats", tasks.ErrBusy)
	}
	return a.firedAgent.RunTask(ctx, t, owner)
}

func TestABusyAgentKeepsTheEvent(t *testing.T) {
	e := newHookEnv(t, ":memory:", noon)
	ctx := t.Context()
	a := &busyAgent{busy: true}
	e.svc.SetAgent(a)
	f := &hooks.Filter{On: hooks.Mail, From: []string{"@shop.example"}}
	if _, err := e.svc.Create(ctx, owner, tasks.Input{Name: "Read", Kind: "agent", Enabled: true, Prompt: "Note it", Hook: f}); err != nil {
		t.Fatal(err)
	}
	e.svc.Event(ctx, e.mail("m1", "Order 1"), true)
	if n := e.svc.Pump(ctx); n != 0 {
		t.Fatal(n)
	}
	a.busy = false
	if n := e.svc.Pump(ctx); n != 1 || a.got.Fired == nil || a.got.Fired.Text != "Order 1" {
		t.Fatalf("the event is lost: %d %+v", n, a.got.Fired)
	}
}

func TestAScheduledPromptTriesAgainSoonWhenTheAgentIsBusy(t *testing.T) {
	e := newHookEnv(t, ":memory:", noon)
	ctx := t.Context()
	a := &busyAgent{busy: true}
	e.svc.SetAgent(a)
	task, err := e.svc.Create(ctx, owner, tasks.Input{Name: "Digest", Kind: "agent", Enabled: true, Prompt: "Summarise", Cron: "0 * * * *"})
	if err != nil {
		t.Fatal(err)
	}
	regular := task.NextAt
	e.c.t = time.Unix(regular, 0).Add(5 * time.Second)
	if n := e.svc.Tick(ctx); n != 0 {
		t.Fatal(n)
	}
	got, _ := e.svc.Get(ctx, task.ID)
	if want := e.c.t.Add(tasks.BusyRetry).Unix(); got.NextAt != want {
		t.Fatalf("next %d, want %d", got.NextAt, want)
	}
	a.busy = false
	e.c.t = e.c.t.Add(tasks.BusyRetry)
	if n := e.svc.Tick(ctx); n != 1 || a.got.ID != task.ID {
		t.Fatalf("the busy task did not run later: %d", n)
	}
	if got, _ := e.svc.Get(ctx, task.ID); got.NextAt != regular+3600 {
		t.Fatalf("next %d, want the regular %d", got.NextAt, regular+3600)
	}
}

func TestABusyRetryNeverPassesTheNextRegularTime(t *testing.T) {
	e := newHookEnv(t, ":memory:", noon)
	ctx := t.Context()
	e.svc.SetAgent(&busyAgent{busy: true})
	task, err := e.svc.Create(ctx, owner, tasks.Input{Name: "Ping", Kind: "agent", Enabled: true, Prompt: "Ping", Cron: "* * * * *"})
	if err != nil {
		t.Fatal(err)
	}
	e.c.t = time.Unix(task.NextAt, 0).Add(30 * time.Second)
	e.svc.Tick(ctx)
	if got, _ := e.svc.Get(ctx, task.ID); got.NextAt != task.NextAt+60 {
		t.Fatalf("next %d, want %d", got.NextAt, task.NextAt+60)
	}
}

func TestARightTakenBackWhileAnEventWaits(t *testing.T) {
	e := newHookEnv(t, ":memory:", noon)
	ctx := t.Context()
	may := true
	e.svc.SetReadable(func(_ context.Context, kind, id, _ string) bool { return may && kind == hooks.Mail && id != "" })
	task := e.sync(t, invoice("read", "@shop.example"))
	e.svc.Event(ctx, e.mail("m1", "Order 1"), true)
	may = false
	if n := e.svc.Pump(ctx); n != 0 || len(e.runs.got) != 0 {
		t.Fatalf("a mail the owner closed meanwhile was given out: %+v", e.runs.got)
	}
	if got, _ := e.svc.Get(ctx, task.ID); got.LastStatus != tasks.StatusNoAccess {
		t.Fatal(got.LastStatus)
	}
	may = true
	if n := e.svc.Pump(ctx); n != 0 {
		t.Fatal("its text was kept", n)
	}
}

func TestTwoHooksThatFeedEachOtherRest(t *testing.T) {
	e := newHookEnv(t, ":memory:", noon)
	ctx := t.Context()
	both := map[string]declare.Declared{"shop": {Hooks: []declare.DeclaredHook{
		{Run: "ask", On: hooks.Mail, From: []string{"a@shop.example"}},
		{Run: "answer", On: hooks.Mail, From: []string{"b@shop.example"}},
	}}}
	e.sync(t, both)
	ids := []string{e.byName(t, "shop ask").ID, e.byName(t, "shop answer").ID}
	ran := 0
	for i := range 60 {
		m := e.mail(fmt.Sprint("m", i), "x")
		m.From = []string{"a@shop.example", "b@shop.example"}[i%2]
		// Without a run nobody sends the next mail.
		if e.svc.Event(ctx, m, true) == 0 {
			break
		}
		ran += e.svc.Pump(ctx)
		e.c.t = e.c.t.Add(15 * time.Second)
		if prev := ids[(i+1)%2]; i > 0 {
			got, _ := e.svc.Get(ctx, prev)
			e.svc.Report(ctx, prev, got.LastRunID, runs.StatusDone)
		}
		e.runs.running = []runs.SkillRun{{TaskID: ids[i%2]}}
		e.c.t = e.c.t.Add(15 * time.Second)
	}
	if ran != tasks.MaxChain || !slices.Contains(e.told, "mail loop") {
		t.Fatalf("%d runs, %v", ran, e.told)
	}
}

func TestASlowLoopEndsForTheDay(t *testing.T) {
	e := newHookEnv(t, ":memory:", noon)
	ctx := t.Context()
	task := e.sync(t, invoice("read", "@shop.example"))
	ran := 0
	for i := range 23 * 30 {
		e.svc.Event(ctx, e.mail(fmt.Sprint("m", i), "x"), true)
		if n := e.svc.Pump(ctx); n > 0 {
			ran += n
			e.finish(t, task.ID)
		}
		e.c.t = e.c.t.Add(time.Minute)
	}
	if ran != tasks.MaxDayScript {
		t.Fatalf("%d runs in a day", ran)
	}
}

func TestAFloodLeavesNoRows(t *testing.T) {
	e := newHookEnv(t, ":memory:", noon)
	ctx := t.Context()
	e.sync(t, invoice("read", "@shop.example"))
	for i := range 500 {
		e.svc.Event(ctx, e.mail(fmt.Sprint("m", i), "x"), true)
	}
	var n int
	if err := e.st.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM task_events").Scan(&n); err != nil || n > tasks.MaxQueuedEvents {
		t.Fatalf("%d rows %v", n, err)
	}
}

func TestARepairTheRestartEndedBlocksNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "popcan.db")
	e := newHookEnv(t, path, noon)
	ctx := t.Context()
	task := e.sync(t, invoice("read", "@shop.example"))
	e.svc.Event(ctx, e.mail("m1", "Order 1"), true)
	if e.svc.Pump(ctx) != 1 {
		t.Fatal("it does not run")
	}
	got, _ := e.svc.Get(ctx, task.ID)
	e.svc.Repairing(ctx, task.ID, got.LastRunID)
	e.svc.Event(ctx, e.mail("m2", "Order 2"), true)
	if e.svc.Pump(ctx) != 0 {
		t.Fatal("it runs while it is repaired")
	}
	_ = e.st.Close()

	e = newHookEnv(t, path, e.c.t.Add(time.Minute))
	e.svc.Start(ctx, time.Hour)
	t.Cleanup(func() { _ = e.svc.Close() })
	if got, _ := e.svc.Get(ctx, task.ID); got.LastStatus != runs.StatusFailed {
		t.Fatalf("it waits for a repair that is gone: %+v", got)
	}
	if e.svc.Pump(ctx) != 1 {
		t.Fatal("the event that waited is lost")
	}
}

func TestHeldEventsWait(t *testing.T) {
	e := newHookEnv(t, ":memory:", noon)
	held := true
	e.svc.SetHeld(func() bool { return held })
	e.sync(t, invoice("read", "@shop.example"))
	e.svc.Event(t.Context(), e.mail("m1", "Order 1"), true)
	if n := e.svc.Pump(t.Context()); n != 0 || len(e.runs.got) != 0 {
		t.Fatal("an event started a run while service time held the phone")
	}
	held = false
	if n := e.svc.Pump(t.Context()); n != 1 || !strings.Contains(string(e.runs.got[0].Params), "Order 1") {
		t.Fatal("the event that waited is lost", n)
	}
}

func TestAHookWithAnEmptySettingWaits(t *testing.T) {
	e := newHookEnv(t, filepath.Join(t.TempDir(), "popcan.db"), noon)
	all := invoice("read")
	all["shop"].Hooks[0].FromSetting = "sender"
	set := func(from ...string) map[string]declare.Declared {
		h := all["shop"].Hooks[0].With(func(string) []string { return from })
		return map[string]declare.Declared{"shop": {Hooks: []declare.DeclaredHook{h}}}
	}
	e.sync(t, set())
	if n := e.svc.Event(t.Context(), e.mail("m1", "Order 1"), true); n != 0 {
		t.Fatal("a hook that names nobody starts on every mail")
	}
	task := e.sync(t, set("@shop.example"))
	if n := e.svc.Event(t.Context(), e.mail("m2", "Order 2"), true); n != 1 {
		t.Fatal(n)
	}
	e.finish(t, task.ID)
	if kept := e.sync(t, set()); kept.ID != task.ID {
		t.Fatalf("the task is gone: %+v", kept)
	}
	if n := e.svc.Event(t.Context(), e.mail("m3", "Order 3"), true); n != 0 {
		t.Fatal(n)
	}
}
