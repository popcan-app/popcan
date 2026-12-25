package repair_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/repair"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
)

type sourceBench struct {
	*classBench
	shown *atomic.Bool
	hold  *atomic.Pointer[chan struct{}]
	tries chan struct{}
}

// gate holds the second try of a failed run back until ch is closed.
func (b sourceBench) gate(ch chan struct{}) { b.hold.Store(&ch) }

// newSourceBench runs promo#claim as the schedule of the sources does.
func newSourceBench(t *testing.T, policy string) sourceBench {
	t.Helper()
	return newSourceBenchFrom(t, promo, policy)
}

func newSourceBenchFrom(t *testing.T, src, policy string) sourceBench {
	t.Helper()
	cb := &classBench{down: &atomic.Bool{}, clock: &clock{t: time.Now()}, retry: &retrier{}, reports: &reports{}}
	cb.offline = repair.NewOffline(cb.clock.now)
	b := sourceBench{classBench: cb, shown: &atomic.Bool{}, hold: &atomic.Pointer[chan struct{}]{}, tries: make(chan struct{}, 32)}
	b.shown.Store(true)
	cb.bench = newBenchWith(t, src, policy, nil, false, options{
		phone: func(d *fake.Devices) agenttools.Devices { return startingPhone{Devices: d, down: cb.down} },
		deps: func(d *repair.Deps) {
			d.Now, d.Retry, d.Reports, d.Offline = cb.clock.now, cb.retry, cb.reports, cb.offline
			d.Runs = heldRuns{Runs: d.Runs, hold: b.hold, tries: b.tries}
			d.Shown = func(context.Context, string) bool { return b.shown.Load() }
		},
	})
	cb.caller = skills.Caller{Kind: skills.CallerSource, ID: "promo#claim", Unattended: true}
	return b
}

type heldRuns struct {
	repair.Runs
	hold  *atomic.Pointer[chan struct{}]
	tries chan struct{}
}

func (h heldRuns) Submit(ctx context.Context, req runs.Request) (runs.SkillRun, error) {
	h.tries <- struct{}{}
	if ch := h.hold.Load(); ch != nil {
		<-*ch
	}
	return h.Runs.Submit(ctx, req)
}

func (b sourceBench) runsOf() []runs.SkillRun {
	b.t.Helper()
	l, err := b.runs.List(b.t.Context(), "promo", "", 100)
	if err != nil {
		b.t.Fatal(err)
	}
	return l
}

func (b sourceBench) screen(text string) {
	b.dev.SetTree(agenttools.UINode{Children: []agenttools.UINode{{Text: text}}})
}

func (b sourceBench) settled(n int) {
	b.t.Helper()
	for range 500 {
		done := 0
		for _, r := range b.runsOf() {
			if r.FinishedAt > 0 {
				done++
			}
		}
		if done == n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	b.t.Fatalf("%d runs, want %d done", len(b.runsOf()), n)
}

func TestAConfirmedBreakOfASourceIsRepairedAndWatched(t *testing.T) {
	t.Parallel()
	b := newSourceBench(t, "")
	b.model.resume = true
	failed := b.claim()
	rep := b.repaired()
	if rep.Status != repair.StatusFixed || rep.Run != failed.ID || rep.Chat == "" {
		t.Fatalf("%+v", rep)
	}
	confirmed := false
	for _, r := range b.runsOf() {
		confirmed = confirmed || r.ResumeOf == failed.ID && r.Status == runs.StatusFailed && r.Failure.Signature() == failed.Failure.Signature()
	}
	if !confirmed {
		t.Fatal("an agent was asked before the break was confirmed")
	}
	b.screen("Offers")
	b.claim()
	for range 200 {
		if l := b.reports.list(); len(l) == 2 && l[1].Regressed {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("the fix is not watched: %+v", b.reports.list())
}

func TestAnOutageOfASourceNeverReachesAnAgent(t *testing.T) {
	t.Parallel()
	b := newSourceBench(t, "")
	b.down.Store(true)
	for range 2 * repair.EscalateAttempts {
		if r := b.claim(); repair.Classify(r) != skills.ClassTransient {
			t.Fatalf("%+v", r.Failure)
		}
		b.clock.add(12 * time.Hour)
	}
	b.quiet("an outage")
	if l, _ := b.rep.List(t.Context(), "promo"); len(l) != 0 || len(b.model.prompts) != 0 || len(b.retry.calls()) != 0 {
		t.Fatalf("an outage spent repairs: %+v", l)
	}
}

func TestASourceNobodySeesStartsNoRepair(t *testing.T) {
	t.Parallel()
	b := newSourceBench(t, "")
	b.shown.Store(false)
	b.claim()
	b.quiet("a source nobody sees")
	if l := b.runsOf(); len(l) != 1 {
		t.Fatalf("it was tried again: %d runs", len(l))
	}
	b.shown.Store(true)
	b.model.verdict = "upstream"
	b.claim()
	if rep := b.repaired(); rep.Status != repair.StatusUnfixed {
		t.Fatalf("once it is shown: %+v", rep)
	}
}

func TestASourceIsRepairedOnceForAFailureOfItsCode(t *testing.T) {
	t.Parallel()
	b := newSourceBench(t, "")
	b.model.verdict = "upstream"
	b.claim()
	if rep := b.repaired(); rep.Status != repair.StatusUnfixed {
		t.Fatalf("%+v", rep)
	}
	for range 3 {
		b.clock.add(25 * time.Hour)
		b.claim()
		b.quiet("the same failure of the same code")
	}
	if l, _ := b.rep.List(t.Context(), "promo"); len(l) != 1 || len(b.model.prompts) != 1 {
		t.Fatalf("%d repairs, %d prompts", len(l), len(b.model.prompts))
	}
}

var tapsThenLooks = strings.Replace(promo, `() => checkpoint("promos", { ui: { text: "Promoz" }, timeoutMs: 50 }).node.text)`,
	`() => { devices.tap(0, 2, 2); return checkpoint("promos", { ui: { text: "Promoz" }, timeoutMs: 50 }).node.text })`, 1)

func TestAnUnconfirmedBreakOfASourceAsksNobody(t *testing.T) {
	t.Parallel()
	for name, then := range map[string]func(b sourceBench){
		"an outage at the second try": func(b sourceBench) { b.down.Store(true) },
		"hidden meanwhile":            func(b sourceBench) { b.shown.Store(false) },
	} {
		t.Run(name, func(t *testing.T) {
			b := newSourceBenchFrom(t, tapsThenLooks, "")
			hold := make(chan struct{})
			b.gate(hold)
			b.claim()
			<-b.tries
			then(b)
			close(hold)
			b.settled(2)
			b.quiet("not confirmed")
			if len(b.model.prompts) != 0 {
				t.Fatal("an agent was asked")
			}
			if l, _ := b.rep.List(t.Context(), "promo"); len(l) != 0 {
				t.Fatalf("%+v", l)
			}
		})
	}
}

func TestAFlakySourceIsReportedOnlyAFewTimesADay(t *testing.T) {
	t.Parallel()
	b := newSourceBench(t, "")
	for i := range repair.MaxFlaky + 2 {
		hold := make(chan struct{})
		b.gate(hold)
		b.screen("Offers")
		b.claim()
		<-b.tries
		b.screen("Promoz")
		close(hold)
		if i < repair.MaxFlaky {
			if rep := b.repaired(); rep.Status != repair.StatusFlaky {
				t.Fatalf("%+v", rep)
			}
		}
		b.settled(2 * (i + 1))
		time.Sleep(50 * time.Millisecond)
	}
	b.quiet("a source flaky all day")
	if len(b.model.prompts) != 0 || len(b.reports.list()) != repair.MaxFlaky {
		t.Fatalf("%d prompts, %d reports", len(b.model.prompts), len(b.reports.list()))
	}
}

func TestAskingAboutASourceComesAfterTheConfirmationAndOnce(t *testing.T) {
	t.Parallel()
	b := newSourceBench(t, "ask")
	failed := b.claim()
	b.settled(2)
	var got []string
	for range 200 {
		b.asks.mu.Lock()
		got = append([]string(nil), b.asks.got...)
		b.asks.mu.Unlock()
		if len(got) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if strings.Join(got, ",") != failed.ID || len(b.model.prompts) != 0 {
		t.Fatalf("asked %v", got)
	}
	if _, err := b.rep.Answer(t.Context(), failed.ID, false); err != nil {
		t.Fatal(err)
	}
	b.clock.add(25 * time.Hour)
	b.claim()
	b.quiet("the owner left it alone")
	b.asks.mu.Lock()
	defer b.asks.mu.Unlock()
	if len(b.asks.got) != 1 {
		t.Fatalf("asked again: %v", b.asks.got)
	}
}

func (b sourceBench) again(status string) {
	b.t.Helper()
	b.clock.add(time.Hour)
	b.claim()
	b.quiet("another repair within a day")
	b.clock.add(24 * time.Hour)
	b.claim()
	if rep := b.repaired(); rep.Status != status {
		b.t.Fatalf("the failure stays blocked: %+v", rep)
	}
}

func TestARepairThatDidNotDoItsWorkIsTriedAgainAfterADay(t *testing.T) {
	t.Parallel()
	t.Run("an editor took over", func(t *testing.T) {
		b := newSourceBench(t, "")
		b.model.stuck = make(chan struct{})
		b.claim()
		<-b.model.stuck
		live := skills.Caller{Kind: "token", ID: "tok_1"}
		if _, _, err := b.sk.SaveDraft(t.Context(), live, "Editor", "promo", notes, false, "Notes"); err != nil {
			t.Fatal(err)
		}
		if rep := b.repaired(); rep.Status != repair.StatusUnfixed {
			t.Fatalf("%+v", rep)
		}
		if err := b.sk.DiscardDraft(live, "promo"); err != nil {
			t.Fatal(err)
		}
		b.model.stuck = nil
		b.again(repair.StatusFixed)
	})
	t.Run("the model's provider was down", func(t *testing.T) {
		b := newSourceBench(t, "")
		b.model.fail = agent.ErrProvider
		b.claim()
		if rep := b.repaired(); rep.Status != repair.StatusUnfixed {
			t.Fatalf("%+v", rep)
		}
		b.model.fail = nil
		b.again(repair.StatusFixed)
	})
	t.Run("the server restarted", func(t *testing.T) {
		b := newSourceBench(t, "")
		b.shown.Store(false)
		failed := b.claim()
		b.quiet("nobody sees the source")
		b.shown.Store(true)
		if err := b.st.Q.InsertRepair(t.Context(), db.InsertRepairParams{
			ID: "rep_cut", Skill: "promo", Ref: failed.Ref, Signature: failed.Failure.Signature(), Tree: failed.Failure.TreeHash, Run: failed.ID, Status: repair.StatusRunning, CreatedAt: b.clock.now().Unix(),
		}); err != nil {
			t.Fatal(err)
		}
		if err := b.st.Q.FailInterruptedRepairs(t.Context(), b.clock.now().Unix()); err != nil {
			t.Fatal(err)
		}
		b.again(repair.StatusFixed)
	})
}

func (b sourceBench) asked(n int) string {
	b.t.Helper()
	for range 500 {
		b.asks.mu.Lock()
		got := append([]string(nil), b.asks.got...)
		b.asks.mu.Unlock()
		if len(got) == n {
			return got[n-1]
		}
		time.Sleep(10 * time.Millisecond)
	}
	b.t.Fatalf("not asked %d times", n)
	return ""
}

func TestAQuestionNobodyAnsweredIsAskedAgain(t *testing.T) {
	t.Parallel()
	b := newSourceBench(t, "ask")
	failed := b.claim()
	if got := b.asked(1); got != failed.ID {
		t.Fatalf("asked about %s", got)
	}
	b.clock.add(24*time.Hour + time.Minute)
	if err := b.rep.Expired(t.Context(), failed.ID); err != nil {
		t.Fatal(err)
	}
	if l, _ := b.rep.List(t.Context(), "promo"); len(l) != 1 || l[0].Status != repair.StatusDeclined {
		t.Fatalf("%+v", l)
	}
	second := b.claim()
	if got := b.asked(2); got != second.ID {
		t.Fatalf("asked about %s", got)
	}
	b.clock.add(48 * time.Hour)
	if _, err := b.rep.Answer(t.Context(), second.ID, false); err != nil {
		t.Fatalf("a late answer: %v", err)
	}
	b.clock.add(25 * time.Hour)
	b.claim()
	b.quiet("the owner left it alone")
	b.asked(2)
}
