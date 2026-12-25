package repair_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/repair"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
)

func TestClassify(t *testing.T) {
	t.Parallel()
	failed := func(f *skills.Failure) runs.SkillRun { return runs.SkillRun{Status: runs.StatusFailed, Failure: f} }
	for _, c := range []struct {
		name string
		r    runs.SkillRun
		want string
	}{
		{"done", runs.SkillRun{Status: runs.StatusDone}, ""},
		{"no failure record", failed(nil), ""},
		{"older than classes", failed(&skills.Failure{Kind: "ui-timeout"}), skills.ClassBreak},
		{"transient", failed(&skills.Failure{Kind: "error", Class: skills.ClassTransient}), skills.ClassTransient},
		{"local", failed(&skills.Failure{Kind: "error", Class: skills.ClassLocal}), skills.ClassLocal},
		{"break", failed(&skills.Failure{Kind: "shape", Class: skills.ClassBreak}), skills.ClassBreak},
		{"unknown class", failed(&skills.Failure{Kind: "shape", Class: "later"}), skills.ClassBreak},
		{"a handoff asks the agent", failed(&skills.Failure{Kind: skills.FailedHandoff, Class: skills.ClassTransient}), skills.ClassBreak},
	} {
		if got := repair.Classify(c.r); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestRetryDelaysSpreadWithinAFifth(t *testing.T) {
	t.Parallel()
	for attempt := 1; attempt <= 8; attempt++ {
		base := repair.Delays[min(attempt, len(repair.Delays))-1]
		seen := map[time.Duration]bool{}
		for i := range 200 {
			key := fmt.Sprintf("task_%d", i)
			d := repair.RetryDelay("seed", key, attempt)
			if d < base*4/5 || d > base*6/5 {
				t.Fatalf("attempt %d: %v outside %v ± 20%%", attempt, d, base)
			}
			if d != repair.RetryDelay("seed", key, attempt) {
				t.Fatal("the delay changes between calls")
			}
			seen[d] = true
		}
		if len(seen) < 100 {
			t.Fatalf("attempt %d: only %d different delays", attempt, len(seen))
		}
	}
	if repair.RetryDelay("seed", "task_1", 1) == repair.RetryDelay("other", "task_1", 1) && repair.RetryDelay("seed", "task_2", 1) == repair.RetryDelay("other", "task_2", 1) {
		t.Fatal("the seed does not count")
	}
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func TestOffline(t *testing.T) {
	t.Parallel()
	c := &clock{t: time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)}
	o := repair.NewOffline(c.now)
	var back atomic.Int32
	o.OnBack(func() { back.Add(1) })
	o.Reach("a.example.com", false)
	o.Reach("a.example.com", false)
	o.Reach("b.example.com", false)
	if o.Offline() {
		t.Fatal("two hosts are not the network")
	}
	c.add(repair.OfflineWindow + time.Second)
	o.Reach("c.example.com", false)
	o.Reach("d.example.com", false)
	if o.Offline() {
		t.Fatal("failures older than the window still count")
	}
	o.Reach("c.example.com", true)
	o.Reach("e.example.com", false)
	if o.Offline() {
		t.Fatal("an answer did not reset the count")
	}
	o.Reach("f.example.com", false)
	o.Reach("g.example.com", false)
	if !o.Offline() || !o.Since().Equal(c.now()) || back.Load() != 0 {
		t.Fatal("three hosts failed and nothing answered", o.Since())
	}
	c.add(time.Hour)
	o.Reach("h.example.com", false)
	if !o.Offline() {
		t.Fatal("offline ended without an answer")
	}
	o.Reach("h.example.com", true)
	o.Reach("i.example.com", true)
	if o.Offline() || !o.Since().IsZero() || back.Load() != 1 {
		t.Fatalf("offline %v, back %d", o.Offline(), back.Load())
	}
}

// startingPhone is a phone whose taps fail as an outage does while down is set.
type startingPhone struct {
	*fake.Devices
	down *atomic.Bool
}

func (d startingPhone) Tap(ctx context.Context, display, x, y int) error {
	if d.down.Load() && x != 9 {
		return fmt.Errorf("%w: the phone is starting", agenttools.ErrUnavailable)
	}
	return d.Devices.Tap(ctx, display, x, y)
}

type retrier struct {
	mu  sync.Mutex
	at  []time.Time
	off bool
}

func (r *retrier) RetryAt(_ context.Context, _ string, at time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.off {
		return false
	}
	r.at = append(r.at, at)
	return true
}

func (r *retrier) Seed() string { return "seed" }

func (r *retrier) calls() []time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]time.Time(nil), r.at...)
}

type reports struct {
	mu  sync.Mutex
	got []repair.Report
}

func (r *reports) Report(_ context.Context, x repair.Report) {
	r.mu.Lock()
	r.got = append(r.got, x)
	r.mu.Unlock()
}

func (r *reports) list() []repair.Report {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]repair.Report(nil), r.got...)
}

type classBench struct {
	*bench
	down    *atomic.Bool
	clock   *clock
	retry   *retrier
	reports *reports
	offline *repair.Offline
}

func newClassBench(t *testing.T, src string) *classBench {
	t.Helper()
	cb := &classBench{down: &atomic.Bool{}, clock: &clock{t: time.Now()}, retry: &retrier{}, reports: &reports{}}
	cb.offline = repair.NewOffline(cb.clock.now)
	cb.bench = newBenchWith(t, src, "", nil, false, options{
		phone: func(d *fake.Devices) agenttools.Devices { return startingPhone{Devices: d, down: cb.down} },
		deps: func(d *repair.Deps) {
			d.Now, d.Retry, d.Reports, d.Offline = cb.clock.now, cb.retry, cb.reports, cb.offline
		},
	})
	cb.caller = skills.Caller{Kind: "task", ID: "task_1"}
	return cb
}

func (b *classBench) task() runs.SkillRun {
	b.t.Helper()
	r, err := b.runs.Submit(b.t.Context(), runs.Request{Ref: "promo#claim", Caller: b.caller, CallerLabel: "Task", TaskID: "task_1"})
	if err != nil {
		b.t.Fatal(err)
	}
	if r, err = b.runs.Wait(b.t.Context(), r.ID, 10*time.Second); err != nil {
		b.t.Fatal(err)
	}
	return r
}

func (b *classBench) quiet(what string) {
	b.t.Helper()
	select {
	case rep := <-b.done:
		b.t.Fatalf("%s: repaired %+v", what, rep)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestTransientFailuresAreTriedAgainAndSpendNoRepair(t *testing.T) {
	t.Parallel()
	b := newClassBench(t, promo)
	b.down.Store(true)
	start := b.clock.now()
	for i := 1; i <= 2*repair.MaxPerSignature+1; i++ {
		r := b.task()
		if repair.Classify(r) != skills.ClassTransient || r.Failure.Signature() == "" {
			t.Fatalf("%+v", r.Failure)
		}
		b.quiet("a transient failure")
		got := b.retry.calls()
		if len(got) != i {
			t.Fatalf("try %d: %d retries", i, len(got))
		}
		if want := b.clock.now().Add(repair.RetryDelay("seed", "task_1", i)); !got[i-1].Equal(want) {
			t.Fatalf("try %d at %v, want %v", i, got[i-1], want)
		}
		b.clock.add(time.Minute)
	}
	if l, _ := b.rep.List(t.Context(), "promo"); len(l) != 0 {
		t.Fatalf("a transient failure spent repairs: %+v", l)
	}
	retries, err := b.rep.Retries(t.Context())
	if err != nil || len(retries) != 1 || retries[0].Attempts != 2*repair.MaxPerSignature+1 || retries[0].FirstAt != start.Unix() || retries[0].Host != "" {
		t.Fatalf("%+v %v", retries, err)
	}
	b.down.Store(false)
	b.model.resume = true
	if r := b.task(); repair.Classify(r) != skills.ClassBreak {
		t.Fatalf("%+v", r.Failure)
	}
	if rep := b.repaired(); rep.Status != repair.StatusFixed {
		t.Fatalf("the break after the outage was not repaired: %+v", rep)
	}
	if r := b.task(); r.Status != runs.StatusDone {
		t.Fatalf("%+v", r)
	}
	for range 200 {
		if retries, _ := b.rep.Retries(t.Context()); len(retries) == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("a task that went on still waits to try again")
}

func TestATransientFailureBecomesABreakOnlyAfterSixHoursAndFourTries(t *testing.T) {
	t.Parallel()
	b := newClassBench(t, promo)
	b.down.Store(true)
	b.model.verdict = "upstream"
	for range repair.EscalateAttempts - 1 {
		b.task()
		b.quiet("too few tries")
		b.clock.add(3 * time.Hour)
	}
	for _, s := range []string{"a.example.com", "b.example.com", "c.example.com"} {
		b.offline.Reach(s, false)
	}
	b.task()
	b.quiet("the server is offline")
	b.offline.Reach("a.example.com", true)
	b.task()
	rep := b.repaired()
	if rep.Status != repair.StatusUnfixed {
		t.Fatalf("%+v", rep)
	}
	if retries, _ := b.rep.Retries(t.Context()); len(retries) != 0 {
		t.Fatalf("a task given to the agent still waits to try again: %+v", retries)
	}
}

func TestTheServerCatchesUpWhenItIsBackOnline(t *testing.T) {
	t.Parallel()
	b := newClassBench(t, promo)
	b.down.Store(true)
	b.task()
	b.quiet("a transient failure")
	for _, s := range []string{"a.example.com", "b.example.com", "c.example.com"} {
		b.offline.Reach(s, false)
	}
	b.clock.add(time.Minute)
	b.offline.Reach("b.example.com", true)
	now := b.clock.now()
	for range 200 {
		if got := b.retry.calls(); len(got) == 2 {
			if !got[1].Equal(now) {
				t.Fatalf("caught up at %v, want %v", got[1], now)
			}
			if r, _ := b.rep.Retries(t.Context()); len(r) != 1 || r[0].NextAt != now.Unix() || r[0].Attempts != 1 {
				t.Fatalf("%+v", r)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no catch-up: %v", b.retry.calls())
}

func TestAFailureThatGoesOnWhenTriedAgainIsFlaky(t *testing.T) {
	t.Parallel()
	b := newClassBench(t, promo)
	b.dev.SetTree(agenttools.UINode{Children: []agenttools.UINode{{Text: "Offers"}}})
	failed := b.task()
	if repair.Classify(failed) != skills.ClassBreak {
		t.Fatalf("%+v", failed.Failure)
	}
	b.dev.SetTree(agenttools.UINode{Children: []agenttools.UINode{{Text: "Promoz"}}})
	rep := b.repaired()
	if rep.Status != repair.StatusFlaky || rep.Chat != "" || rep.Resumed == "" {
		t.Fatalf("%+v", rep)
	}
	if len(b.model.prompts) != 0 {
		t.Fatal("an agent was asked about a flaky failure")
	}
	resumed, err := b.runs.Get(t.Context(), rep.Resumed)
	if err != nil || resumed.Status != runs.StatusDone || resumed.ResumeOf != failed.ID {
		t.Fatalf("%+v %v", resumed, err)
	}
	got := b.reports.list()
	if len(got) != 1 || got[0].Repair.Status != repair.StatusFlaky || !strings.Contains(got[0].Title, "passed when tried again") {
		t.Fatalf("%+v", got)
	}
	for range repair.MaxFlaky - 1 {
		b.dev.SetTree(agenttools.UINode{Children: []agenttools.UINode{{Text: "Offers"}}})
		b.task()
		b.dev.SetTree(agenttools.UINode{Children: []agenttools.UINode{{Text: "Promoz"}}})
		if rep := b.repaired(); rep.Status != repair.StatusFlaky {
			t.Fatalf("flaky repairs spent the limit: %+v", rep)
		}
	}
	if got := b.reports.list(); len(got) != repair.MaxFlaky {
		t.Fatalf("%d reports", len(got))
	}
	b.dev.SetTree(agenttools.UINode{Children: []agenttools.UINode{{Text: "Offers"}}})
	b.task()
	if rep := b.repaired(); rep.Status == repair.StatusFlaky || rep.Chat == "" || len(b.model.prompts) != 1 {
		t.Fatalf("a failure that is flaky every time was tried again without end: %+v", rep)
	}
}

func TestTheVerdictNeverSetsTheStatus(t *testing.T) {
	t.Parallel()
	b := newClassBench(t, promo)
	b.model.verdict = "fixed"
	b.task()
	rep := b.repaired()
	if rep.Status != repair.StatusUnfixed {
		t.Fatalf("the agent's word fixed it: %+v", rep)
	}
	l, err := b.rep.List(t.Context(), "promo")
	if err != nil || len(l) != 1 || l[0].Verdict == nil || l[0].Verdict.Verdict != "fixed" || l[0].Verdict.Cause != "The tab is gone" || l[0].Status != repair.StatusUnfixed {
		t.Fatalf("%+v %v", l, err)
	}
	got := b.reports.list()
	if len(got) != 1 || !strings.HasPrefix(got[0].Title, "Not repaired") || !strings.Contains(got[0].Body, "Verdict: fixed. Cause: The tab is gone") || got[0].Repair.Chat != rep.Chat {
		t.Fatalf("%+v", got)
	}
	if err := b.rep.Verdict(t.Context(), rep.Chat, repair.Verdict{Verdict: "fixed", Cause: "late"}); err == nil {
		t.Fatal("a finished repair took a verdict")
	}
	item, skill, err := b.rep.ByChat(t.Context(), rep.Chat)
	if err != nil || skill != "promo" || item.ID != l[0].ID || item.Status != repair.StatusUnfixed || item.Verdict == nil || item.Verdict.Cause != "The tab is gone" {
		t.Fatalf("by chat: %+v %q %v", item, skill, err)
	}
	for _, chat := range []string{"", "chat_none"} {
		if _, _, err := b.rep.ByChat(t.Context(), chat); !errors.Is(err, repair.ErrNoRepair) {
			t.Fatalf("%q: %v", chat, err)
		}
	}
}

func TestVerdictsAreChecked(t *testing.T) {
	t.Parallel()
	b := newClassBench(t, promo)
	for _, v := range []repair.Verdict{
		{Verdict: "done", Cause: "x"},
		{Verdict: "fixed"},
		{Verdict: "fixed", Cause: "   "},
	} {
		if err := b.rep.Verdict(t.Context(), "chat_1", v); !errors.Is(err, repair.ErrVerdict) {
			t.Errorf("%+v: %v", v, err)
		}
	}
	if err := b.rep.Verdict(t.Context(), "chat_1", repair.Verdict{Verdict: "fixed", Cause: "x"}); !errors.Is(err, repair.ErrNoRepair) {
		t.Fatal(err)
	}
	long := strings.Repeat("Bouton à côté ", 300)
	if err := b.rep.Verdict(t.Context(), "chat_1", repair.Verdict{Verdict: "fixed", Cause: long, Evidence: long, Tried: long, Next: long}); !errors.Is(err, repair.ErrNoRepair) {
		t.Fatalf("long texts are cut to fit, not refused: %v", err)
	}
}

func TestARepairThatBreaksAgainIsMarkedRegressed(t *testing.T) {
	t.Parallel()
	b := newClassBench(t, promo)
	b.model.resume = true
	failed := b.task()
	rep := b.repaired()
	if rep.Status != repair.StatusFixed {
		t.Fatalf("%+v", rep)
	}
	if h, err := b.sk.Repo().History("promo", 1); err != nil || len(h) != 1 || h[0].Message != "fix(promo): ui-timeout at promos" {
		t.Fatalf("the fix's commit: %+v %v", h, err)
	}
	if r := b.task(); r.Status != runs.StatusDone {
		t.Fatalf("%+v", r)
	}
	b.dev.SetTree(agenttools.UINode{Children: []agenttools.UINode{{Text: "Offers"}}})
	again := b.task()
	if again.Failure == nil || again.Failure.Signature() != failed.Failure.Signature() {
		t.Fatalf("%+v", again.Failure)
	}
	var got []repair.Report
	for range 200 {
		if got = b.reports.list(); len(got) == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(got) != 2 || !got[1].Regressed || got[1].Apply == "" || !strings.Contains(got[1].Patch, "Promos") || got[1].Repair.ID != rep.ID {
		t.Fatalf("%+v", got)
	}
	l, err := b.rep.List(t.Context(), "promo")
	if err != nil || len(l) != 1 || l[0].RegressedAt == 0 || l[0].Status != repair.StatusFixed {
		t.Fatalf("%+v %v", l, err)
	}
	b.quiet("a fix that broke the same way")
	b.task()
	if got := b.reports.list(); len(got) != 2 {
		t.Fatalf("regressed twice: %+v", got)
	}
}

func TestTheWatchEndsAfterThreeRuns(t *testing.T) {
	t.Parallel()
	b := newClassBench(t, promo)
	b.model.resume = true
	b.task()
	if rep := b.repaired(); rep.Status != repair.StatusFixed {
		t.Fatalf("%+v", rep)
	}
	for range repair.Watch {
		if r := b.task(); r.Status != runs.StatusDone {
			t.Fatalf("%+v", r)
		}
	}
	b.dev.SetTree(agenttools.UINode{Children: []agenttools.UINode{{Text: "Offers"}}})
	b.task()
	time.Sleep(200 * time.Millisecond)
	for _, r := range b.reports.list() {
		if r.Regressed {
			t.Fatalf("regressed after the watch: %+v", r)
		}
	}
}

const sendsThenFetches = `import { fn, devices } from "popcan"
export const meta = { name: "Promo", needs: ["devices", "devices.control"] }
export const claim = fn({ why: "Claim", needs: ["devices", "devices.control"], mutates: true, risk: ["sends"] }, () => {
  step("send", () => { devices.tap(0, 9, 9) })
  step("fetch", () => { devices.tap(0, 1, 1) })
  return "sent"
})
`

func TestARunThatSentIsNotTriedAgainEarly(t *testing.T) {
	t.Parallel()
	b := newClassBench(t, sendsThenFetches)
	b.down.Store(true)
	r := b.task()
	if repair.Classify(r) != skills.ClassTransient {
		t.Fatalf("%+v %+v", r, r.Failure)
	}
	b.quiet("a transient failure")
	if got := b.retry.calls(); len(got) != 0 {
		t.Fatalf("a run that sent was tried again early: %v", got)
	}
}
