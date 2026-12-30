package runs_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/shell"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/work"
)

type fakeSkills struct {
	gate chan struct{}
}

func (f *fakeSkills) Call(ctx context.Context, _ skills.Caller, ref string, _ json.RawMessage, h skills.Hooks) (json.RawMessage, error) {
	h.Step("first step")
	h.Log(scripthost.Line{Level: "info", Text: "hello\x1b[31m"})
	switch {
	case strings.HasSuffix(ref, "#block"):
		select {
		case <-f.gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	case strings.HasSuffix(ref, "#fail"):
		return nil, errors.New("script error: boom")
	case strings.HasSuffix(ref, "#panic"):
		var r []int
		_ = r[len(ref)]
	}
	return json.RawMessage(`{"ok":true}`), nil
}

func newService(t *testing.T, cfg runs.Config) (*runs.Service, *fakeSkills) {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	f := &fakeSkills{gate: make(chan struct{})}
	svc := runs.New(st.Q, f, func() time.Time { return time.Unix(1000, 0) }, cfg)
	svc.Start(t.Context())
	t.Cleanup(func() { _ = svc.Close() })
	return svc, f
}

func TestRuns(t *testing.T) {
	svc, _ := newService(t, runs.Config{Workers: 2})
	ctx := t.Context()
	finished := make(chan runs.SkillRun, 8)
	svc.OnFinish(func(r runs.SkillRun) { finished <- r })
	cases := []struct {
		ref, status string
	}{
		{"demo#ok", runs.StatusDone},
		{"demo#fail", runs.StatusFailed},
		{"demo#panic", runs.StatusFailed},
	}
	for _, c := range cases {
		r, err := svc.Submit(ctx, runs.Request{Ref: c.ref, CallerLabel: "You", Caller: skills.Caller{Kind: "owner"}})
		if err != nil || r.Status != runs.StatusQueued {
			t.Fatal(err, r)
		}
		r, err = svc.Wait(ctx, r.ID, 5*time.Second)
		if err != nil || r.Status != c.status {
			t.Fatalf("%s: %v %+v", c.ref, err, r)
		}
		if len(r.Steps) != 1 || r.Logs[0].Text != "hello[31m" {
			t.Fatalf("steps %v logs %v", r.Steps, r.Logs)
		}
		select {
		case f := <-finished:
			if f.ID != r.ID || f.Status != c.status {
				t.Fatalf("%s: told of %+v", c.ref, f)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: nobody was told that it ended", c.ref)
		}
	}
	list, err := svc.List(ctx, "demo", "", 10)
	if err != nil || len(list) != 3 {
		t.Fatal(err, len(list))
	}
	if _, err := svc.Submit(ctx, runs.Request{Ref: "bad ref"}); err == nil {
		t.Fatal("bad ref accepted")
	}
	if _, err := svc.Get(ctx, "run_missing"); !errors.Is(err, runs.ErrNotFound) {
		t.Fatal(err)
	}
	if len(finished) != 0 {
		t.Fatalf("told again of %+v", <-finished)
	}
}

func hasSteps(t *testing.T, svc *runs.Service, id string) bool {
	t.Helper()
	r, err := svc.Get(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return len(r.Steps) > 0
}

func TestRunsOfOthersAreNotFound(t *testing.T) {
	svc, _ := newService(t, runs.Config{})
	ctx := t.Context()
	var ids []string
	for _, c := range []skills.Caller{{Kind: "owner"}, {Kind: "token", ID: "tok_1"}, {Kind: "agent", ID: "builtin"}} {
		r, err := svc.Submit(ctx, runs.Request{Ref: "demo#ok", Caller: c})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, r.ID)
	}
	for _, c := range []struct {
		p    auth.Principal
		want []bool
	}{
		{auth.Principal{Kind: "owner"}, []bool{true, true, true}},
		{auth.Principal{Kind: "token", TokenID: "tok_1"}, []bool{false, true, false}},
		{auth.Principal{Kind: "token", TokenID: "tok_2"}, []bool{false, false, false}},
		{auth.Principal{Kind: "token"}, []bool{false, false, false}},
		{auth.Principal{}, []bool{false, false, false}},
	} {
		n := 0
		for i, id := range ids {
			_, err := svc.GetAs(ctx, c.p, id)
			_, cerr := svc.CancelAs(ctx, c.p, id)
			if (err == nil) != c.want[i] || (cerr == nil) != c.want[i] || !c.want[i] && (!errors.Is(err, runs.ErrNotFound) || !errors.Is(cerr, runs.ErrNotFound)) {
				t.Errorf("%+v run %d: %v %v", c.p, i, err, cerr)
			}
			if c.want[i] {
				n++
			}
		}
		if l, err := svc.ListAs(ctx, c.p, "demo", "", 10); err != nil || len(l) != n {
			t.Errorf("%+v lists %d runs: %v", c.p, len(l), err)
		}
	}
}

func TestEndAllWaitsForWhatFollowsARun(t *testing.T) {
	svc, f := newService(t, runs.Config{Workers: 1, Queue: 2})
	defer close(f.gate)
	var told atomic.Int32
	svc.OnFinish(func(runs.SkillRun) { time.Sleep(20 * time.Millisecond); told.Add(1) })
	for range 3 {
		if _, err := svc.Submit(t.Context(), runs.Request{Ref: "demo#block"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.EndAll(t.Context()); err != nil || told.Load() != 3 {
		t.Fatal(told.Load(), err)
	}
}

func TestQueueAndCancel(t *testing.T) {
	svc, f := newService(t, runs.Config{Workers: 1, Queue: 2})
	ctx := t.Context()
	first, _ := svc.Submit(ctx, runs.Request{Ref: "demo#block", Caller: skills.Caller{Kind: "token", ID: "tok_1"}, CallerLabel: "Built-in agent"})
	for {
		r, _ := svc.Get(ctx, first.ID)
		if r.Status == runs.StatusRunning {
			break
		}
		time.Sleep(time.Millisecond)
	}
	second, _ := svc.Submit(ctx, runs.Request{Ref: "demo#block"})
	third, err := svc.Submit(ctx, runs.Request{Ref: "demo#block"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Submit(ctx, runs.Request{Ref: "demo#block"}); !errors.Is(err, runs.ErrQueueFull) {
		t.Fatalf("queue not bounded: %v", err)
	}
	st := shell.Status{Counts: map[string]int{}}
	svc.Contribute(api.WithPrincipal(ctx, auth.Principal{Kind: "owner"}), &st)
	for !hasSteps(t, svc, first.ID) {
		time.Sleep(time.Millisecond)
	}
	for _, c := range []struct {
		p    auth.Principal
		want int
	}{{auth.Principal{Kind: "owner"}, 1}, {auth.Principal{Kind: "token", TokenID: "tok_1", Scopes: []string{"skills.read"}, Mode: auth.ModeDev}, 1}, {auth.Principal{Kind: "token", TokenID: "tok_1", Scopes: []string{"shell.read"}, Mode: auth.ModeDev}, 0}, {auth.Principal{Kind: "token", TokenID: "tok_2", Scopes: []string{"skills.read"}, Mode: auth.ModeDev}, 0}, {auth.Principal{Kind: "token"}, 0}, {auth.Principal{}, 0}} {
		seen := shell.Status{}
		svc.Contribute(api.WithPrincipal(ctx, c.p), &seen)
		if n := len(seen.Activity.Live); n != c.want {
			t.Errorf("%+v sees %d runs", c.p, n)
		}
	}
	if len(st.Activity.Live) != 1 || len(st.Activity.Queued) != 2 || st.Activity.Live[0].Agent != "Built-in agent" || st.Activity.Queued[0].Position != "#1" {
		t.Fatalf("%+v", st.Activity)
	}
	if r, _ := svc.Cancel(ctx, second.ID); r.Status != runs.StatusCancelled {
		t.Fatal(r)
	}
	if r, _ := svc.Cancel(ctx, first.ID); r.Status != runs.StatusCancelled {
		t.Fatal(r)
	}
	close(f.gate)
	for _, id := range []string{first.ID, second.ID, third.ID} {
		r, _ := svc.Wait(ctx, id, 5*time.Second)
		want := runs.StatusCancelled
		if id == third.ID {
			want = runs.StatusDone
		}
		if r.Status != want {
			t.Fatalf("%s: %s", id, r.Status)
		}
	}
}

func TestAPI(t *testing.T) {
	e := apitest.New(t)
	clock := func() time.Time { return time.Unix(1000, 0) }
	sk := skills.New(skills.MemoryRepo(clock), e.Store.Q, runnertest.New(t), skills.Deps{}, clock)
	svc := runs.New(e.Store.Q, sk, clock, runs.Config{})
	svc.Start(t.Context())
	t.Cleanup(func() { _ = svc.Close() })
	runs.Register(e.API, svc, sk)
	e.Start()
	ownerTok := e.Owner()
	src := `import { fn, s, step } from "popcan"
export const add = fn({ why: "add", params: s.object({ a: s.number() }) }, ({ a }: { a: number }) => { step("adding"); return a + 1 })`
	if _, err := sk.Save(t.Context(), "demo", scripthost.Files{"index.ts": src}, "x", "Owner"); err != nil {
		t.Fatal(err)
	}
	c, b := e.Do(http.MethodPost, "/api/v1/skills/demo/functions/add/run", `{"params":{"a":1},"waitMs":5000}`)
	if c != 200 || !strings.Contains(b, `"result":2`) || !strings.Contains(b, `"done"`) {
		t.Fatal(c, b)
	}
	_, tok, _ := e.Auth.CreateAPIToken(t.Context(), "agent", []string{"skills.run", "skills.read"})
	e.Token = tok
	if c, _ := e.Do(http.MethodPost, "/api/v1/skills/demo/functions/add/run", `{"params":{"a":1}}`); c != 409 {
		t.Fatalf("unapproved function ran for a token: %d", c)
	}
	e.Token = ownerTok
	if c, b := e.Do(http.MethodGet, "/api/v1/runs?skill=demo", ""); c != 200 || !strings.Contains(b, "adding") {
		t.Fatal(c, b)
	}
}

func TestAPIRefusesAWidgetRunThatPays(t *testing.T) {
	e := apitest.New(t)
	clock := func() time.Time { return time.Unix(1000, 0) }
	sk := skills.New(skills.MemoryRepo(clock), e.Store.Q, runnertest.New(t), skills.Deps{}, clock)
	svc := runs.New(e.Store.Q, sk, clock, runs.Config{})
	svc.Start(t.Context())
	t.Cleanup(func() { _ = svc.Close() })
	runs.Register(e.API, svc, sk)
	e.Start()
	e.Owner()
	src := `import { fn } from "popcan"
export const pay = fn({ why: "pay", mutates: true, risk: ["pays"] }, () => "paid")
export const count = fn({ why: "count", mutates: true }, () => "counted")`
	if _, err := sk.Save(t.Context(), "shop", scripthost.Files{"index.ts": src}, "x", "Owner"); err != nil {
		t.Fatal(err)
	}
	rv, err := sk.Review(t.Context(), "shop")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sk.ApproveAnyway(t.Context(), "shop", []string{"pay", "count"}, rv.Shown); err != nil {
		t.Fatal(err)
	}
	if c, b := e.Do(http.MethodPost, "/api/v1/skills/shop/functions/count/run", `{"source":"widget","waitMs":5000}`); c != 200 || !strings.Contains(b, "counted") {
		t.Fatal(c, b)
	}
	if c, b := e.Do(http.MethodPost, "/api/v1/skills/shop/functions/pay/run", `{"source":"widget","waitMs":5000}`); c != 409 || !strings.Contains(b, "has to confirm it") {
		t.Fatal(c, b)
	}
	list, err := svc.List(t.Context(), "shop", "", 10)
	if err != nil || len(list) != 1 {
		t.Fatal("a refused payment left a run", err, list)
	}
}

type appLeases struct {
	w    *work.Service
	wait time.Duration
}

func (a appLeases) Hold(ctx context.Context, req runs.Request, label string) (context.Context, string, func(), error) {
	wk, release := req.Work, func() {}
	if wk == nil {
		var err error
		if wk, err = a.w.Begin(work.KindRun, "owner", label, 0); err != nil {
			return nil, "", nil, err
		}
		release = func() { a.w.End(wk) }
	}
	if err := a.w.Acquire(ctx, wk, work.Need{Display: req.Display, DisplaySet: true, Apps: []string{"p.shared"}}, a.wait); err != nil {
		release()
		if q, ok := errors.AsType[*work.Queued](err); ok {
			return nil, "", nil, runs.QueueTimeout(req.Display, q)
		}
		return nil, "", nil, err
	}
	return work.With(ctx, wk), wk.ID, release, nil
}

type orderSkills struct {
	mu      sync.Mutex
	started []string
	gate    chan struct{}
}

func (o *orderSkills) Call(ctx context.Context, _ skills.Caller, ref string, _ json.RawMessage, _ skills.Hooks) (json.RawMessage, error) {
	if _, ok := work.From(ctx); !ok {
		return nil, errors.New("no work in the run context")
	}
	o.mu.Lock()
	o.started = append(o.started, ref)
	o.mu.Unlock()
	if strings.HasSuffix(ref, "#block") {
		select {
		case <-o.gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return json.RawMessage(`{}`), nil
}

// A run's lease ends after its finish hooks, so after Wait returned.
func noWorksLeft(t *testing.T, ws *work.Service) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); len(ws.List()) != 0; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("works left: %+v", ws.List())
		}
	}
}

func TestRunsOnOneAppGoOneAfterAnother(t *testing.T) {
	for _, tc := range []struct {
		name string
		wait time.Duration
		want string
	}{
		{"second waits for the first", 10 * time.Second, runs.StatusDone},
		{"second gives up after its wait", 50 * time.Millisecond, runs.StatusTimedOut},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, err := store.Open(t.Context(), ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = st.Close() })
			m := slots.NewManager(nil, time.Now)
			m.DisplaysPresent([]int{0, 1, 2})
			ws := work.New(work.Options{Slots: m})
			o := &orderSkills{gate: make(chan struct{})}
			svc := runs.New(st.Q, o, time.Now, runs.Config{Workers: 4, Leases: appLeases{ws, tc.wait}})
			svc.Start(t.Context())
			t.Cleanup(func() { _ = svc.Close() })
			ctx := t.Context()
			first, _ := svc.Submit(ctx, runs.Request{Ref: "demo#block", Display: 1})
			for r, _ := svc.Get(ctx, first.ID); r.Status != runs.StatusRunning; r, _ = svc.Get(ctx, first.ID) {
				time.Sleep(time.Millisecond)
			}
			second, _ := svc.Submit(ctx, runs.Request{Ref: "demo#ok", Display: 2})
			time.Sleep(100 * time.Millisecond)
			o.mu.Lock()
			n := len(o.started)
			o.mu.Unlock()
			if r, _ := svc.Get(ctx, second.ID); n != 1 || r.Status != tc.want && r.Status != runs.StatusQueued {
				t.Fatalf("second started while the first held the app: %d %s", n, r.Status)
			}
			close(o.gate)
			r1, _ := svc.Wait(ctx, first.ID, 5*time.Second)
			r2, _ := svc.Wait(ctx, second.ID, 5*time.Second)
			if r1.Status != runs.StatusDone || r2.Status != tc.want || r1.Work == "" {
				t.Fatalf("%s %s %q", r1.Status, r2.Status, r1.Work)
			}
			if tc.want == runs.StatusTimedOut && !strings.Contains(r2.Error, r1.Work) {
				t.Fatalf("the timeout does not name the holder: %s", r2.Error)
			}
			if tc.want == runs.StatusDone && r2.StartedAt < r1.FinishedAt {
				t.Fatal("overlap")
			}
			noWorksLeft(t, ws)
		})
	}
}

type brokenSkills struct{}

func (brokenSkills) Call(_ context.Context, _ skills.Caller, ref string, _ json.RawMessage, h skills.Hooks) (json.RawMessage, error) {
	if strings.HasSuffix(ref, "#ok") {
		return json.RawMessage(`1`), nil
	}
	h.Failed(skills.Failure{Ref: ref, Checkpoint: "promos", Kind: scripthost.FailUI})
	return nil, &scripthost.CheckpointError{Name: "promos", Kind: scripthost.FailUI}
}

func TestFailureLeaseAndHealth(t *testing.T) {
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	m := slots.NewManager(nil, time.Now)
	m.DisplaysPresent([]int{0})
	ws := work.New(work.Options{Slots: m})
	svc := runs.New(st.Q, brokenSkills{}, time.Now, runs.Config{Leases: appLeases{ws, time.Second}})
	taken := make(chan func(), 1)
	svc.OnFinish(func(r runs.SkillRun) {
		if r.Status == runs.StatusFailed {
			release, ok := svc.TakeLease(r.ID)
			if !ok {
				t.Error("no lease to take")
			}
			taken <- release
		}
	})
	svc.Start(t.Context())
	t.Cleanup(func() { _ = svc.Close() })
	ctx := t.Context()
	r, _ := svc.Submit(ctx, runs.Request{Ref: "demo#broken"})
	r, _ = svc.Wait(ctx, r.ID, 5*time.Second)
	if r.Status != runs.StatusFailed || r.Failure == nil || r.Failure.Run != r.ID || r.Failure.Checkpoint != "promos" {
		t.Fatalf("%+v", r)
	}
	release := <-taken
	if len(ws.List()) != 1 {
		t.Fatalf("the taken lease was released: %+v", ws.List())
	}
	if _, ok := svc.TakeLease(r.ID); ok {
		t.Fatal("a lease was taken after the run finished")
	}
	w, err := ws.Get(r.Work, "owner")
	if err != nil {
		t.Fatal(err)
	}
	again, _ := svc.Submit(ctx, runs.Request{Ref: "demo#ok", Work: w, ResumeOf: r.ID})
	again, _ = svc.Wait(ctx, again.ID, 5*time.Second)
	if again.Status != runs.StatusDone || again.Work != r.Work || again.ResumeOf != r.ID || len(ws.List()) != 1 {
		t.Fatalf("resumed in the handed-over work: %+v %+v", again, ws.List())
	}
	release()
	if len(ws.List()) != 0 {
		t.Fatalf("works left: %+v", ws.List())
	}
	got, _ := svc.Get(ctx, r.ID)
	if got.Failure == nil || got.Failure.Kind != scripthost.FailUI {
		t.Fatalf("failure not stored: %+v", got)
	}
	h := svc.Health(ctx, []string{"demo#broken", "demo#ok", "demo#never"})
	if h["demo#broken"].Status != runs.StatusFailed || h["demo#ok"].Status != runs.StatusDone || len(h) != 2 {
		t.Fatalf("%+v", h)
	}
}

func TestRunInsideTheHoldersWork(t *testing.T) {
	for _, tc := range []struct {
		name   string
		inside bool
		want   string
	}{
		{"inside the work that holds the display", true, runs.StatusDone},
		{"in a work of its own", false, runs.StatusTimedOut},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, err := store.Open(t.Context(), ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = st.Close() })
			m := slots.NewManager(nil, time.Now)
			m.DisplaysPresent([]int{0})
			ws := work.New(work.Options{Slots: m})
			chat, err := ws.Begin(work.KindChat, "agent:builtin", "Wallet chat", 0)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { ws.End(chat) })
			if err := ws.Acquire(t.Context(), chat, work.Need{DisplaySet: true, Apps: []string{"p.shared"}}, time.Second); err != nil {
				t.Fatal(err)
			}
			svc := runs.New(st.Q, &orderSkills{}, time.Now, runs.Config{Leases: appLeases{ws, 50 * time.Millisecond}})
			svc.Start(t.Context())
			t.Cleanup(func() { _ = svc.Close() })
			req := runs.Request{Ref: "iki#refresh"}
			if tc.inside {
				req.Work = chat
			}
			r, _ := svc.Submit(t.Context(), req)
			r, _ = svc.Wait(t.Context(), r.ID, 5*time.Second)
			if r.Status != tc.want {
				t.Fatal(r.Status, r.Error)
			}
			if tc.inside && (r.Work != chat.ID || chat.Ended()) {
				t.Fatalf("the run left the chat's work: %q ended=%v", r.Work, chat.Ended())
			}
			if !tc.inside && (!strings.Contains(r.Error, chat.ID) || !strings.Contains(r.Error, "Wallet chat") || !strings.Contains(r.Error, "lease_release")) {
				t.Fatalf("the timeout does not say who holds the display and what to do: %s", r.Error)
			}
		})
	}
}

func TestQueueTimeoutNamesTheHolder(t *testing.T) {
	for _, tc := range []struct {
		name string
		q    *work.Queued
		want []string
	}{
		{"no holder", &work.Queued{}, []string{"display 0", "busy"}},
		{"held", &work.Queued{HeldBy: &slots.Holder{Kind: slots.KindAgent, ID: "wk_1", Name: "Chat"}, HeldFor: "3m0s"}, []string{"agent \"Chat\"", "work wk_1 for 3m0s", "with work wk_1", "lease_release"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := runs.QueueTimeout(0, tc.q)
			if !errors.Is(err, runs.ErrQueueWait) {
				t.Fatal(err)
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Fatalf("%q lacks %q", err, w)
				}
			}
		})
	}
}

func TestWaitAnswersProgressAndWakesAtTheEnd(t *testing.T) {
	svc, f := newService(t, runs.Config{})
	ctx := t.Context()
	r, err := svc.Submit(ctx, runs.Request{Ref: "demo#block", CallerLabel: "You", Caller: skills.Caller{Kind: "owner"}})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for cur, _ := svc.Get(ctx, r.ID); len(cur.Logs) == 0 && time.Now().Before(deadline); cur, _ = svc.Get(ctx, r.ID) {
		time.Sleep(5 * time.Millisecond)
	}
	if got, _ := svc.Wait(ctx, r.ID, 20*time.Millisecond); got.Status != runs.StatusRunning || len(got.Steps) != 1 || len(got.Logs) != 1 {
		t.Fatalf("a wait that timed out answers no progress: %+v", got)
	}
	go func() {
		time.Sleep(30 * time.Millisecond)
		close(f.gate)
	}()
	start := time.Now()
	got, err := svc.Wait(ctx, r.ID, time.Minute)
	if err != nil || got.Status != runs.StatusDone || time.Since(start) > 5*time.Second {
		t.Fatalf("Wait did not wake when the run ended: %v %+v", err, got)
	}
}

type eventSkills struct{ got chan skills.Hooks }

func (f eventSkills) Call(_ context.Context, _ skills.Caller, _ string, _ json.RawMessage, h skills.Hooks) (json.RawMessage, error) {
	f.got <- h
	return json.RawMessage(`1`), nil
}

func TestARunNamesTheKindOfItsEvent(t *testing.T) {
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	f := eventSkills{got: make(chan skills.Hooks, 4)}
	svc := runs.New(st.Q, f, time.Now, runs.Config{})
	svc.Start(t.Context())
	t.Cleanup(func() { _ = svc.Close() })
	run := func(req runs.Request) (runs.SkillRun, skills.Hooks) {
		t.Helper()
		req.Ref, req.Caller = "shop#read", skills.Caller{Kind: "task", ID: "task_a"}
		r, err := svc.Submit(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		if r, err = svc.Wait(t.Context(), r.ID, 5*time.Second); err != nil {
			t.Fatal(err)
		}
		return r, <-f.got
	}
	r, h := run(runs.Request{TaskID: "task_a", Event: "mail", Params: json.RawMessage(`{"event":{"id":"m1","kind":"mail","text":"x"}}`)})
	if r.Event != "mail" || h.Event != "mail:m1" || h.TaskID != "task_a" {
		t.Fatalf("%+v %+v", r, h)
	}
	if list, err := svc.List(t.Context(), "shop", "", 10); err != nil || list[0].Event != "mail" {
		t.Fatalf("%+v %v", list, err)
	}
	if _, h := run(runs.Request{Params: json.RawMessage(`{"event":{"id":"m1","kind":"mail"}}`)}); h.Event != "" {
		t.Fatal("parameters alone name an event", h.Event)
	}
	if r, h := run(runs.Request{KeptFor: "task_a"}); r.TaskID != "" || h.TaskID != "task_a" {
		t.Fatalf("%+v %+v", r, h)
	}
}
