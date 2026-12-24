package app

import (
	"context"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/digest"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/work"
)

func TestChatWorkTakesTheChatsReportLevel(t *testing.T) {
	t.Parallel()
	a := &App{Works: work.New(work.Options{Slots: slots.NewManager(nil, time.Now)})}
	for _, c := range []struct {
		observe string
		want    digest.Mode
	}{{"none", digest.None}, {"full", digest.Full}, {"", digest.Brief}} {
		ctx, done := a.chatWork(context.Background(), agent.Chat{Title: "c", Observe: c.observe})
		w, ok := work.From(ctx)
		if !ok || digest.Of(w).Mode() != c.want {
			t.Fatalf("%q: %v", c.observe, digest.Of(w).Mode())
		}
		done()
	}
}

func TestChatWorkLastsTheWholeTurn(t *testing.T) {
	t.Parallel()
	a := &App{Works: work.New(work.Options{Slots: slots.NewManager(nil, time.Now), Now: func() time.Time { return time.Unix(1, 0) }})}
	ctx, done := a.chatWork(context.Background(), agent.Chat{Title: "c"})
	w, _ := work.From(ctx)
	if w.Idle != 0 {
		t.Fatalf("idle limit %v", w.Idle)
	}
	a.Works.End(w)
	fresh, err := a.Works.Renew(ctx)
	if err != nil || fresh == w {
		t.Fatal(err)
	}
	done()
	if !fresh.Ended() || len(a.Works.List()) != 0 {
		t.Fatal("the turn's fresh work outlived the turn")
	}
}

func TestAgentTrafficVisibleWithoutSettings(t *testing.T) {
	t.Parallel()
	if !(agentTraffic{Ring: traffic.NewRing(1)}).Visible(t.Context()) {
		t.Fatal("hidden by default")
	}
}

func TestARunBorrowedFromATurnOutlivesIt(t *testing.T) {
	t.Parallel()
	m := slots.NewManager(nil, time.Now)
	m.DisplaysPresent([]int{0})
	a := &App{Works: work.New(work.Options{Slots: m})}
	ctx, done := a.chatWork(context.Background(), agent.Chat{Title: "c"})
	w, _ := work.From(ctx)
	if err := a.Works.Acquire(ctx, w, work.Need{Display: 0, DisplaySet: true}, time.Second); err != nil {
		t.Fatal(err)
	}
	rctx, id, release, err := runLeases{works: a.Works}.Hold(context.Background(), runs.Request{Work: w}, "run")
	if err != nil || id != w.ID {
		t.Fatal(id, err)
	}
	done()
	if err := a.Works.Use(rctx, 0, nil, nil, time.Second); err != nil {
		t.Fatalf("the run lost its lease with the turn: %v", err)
	}
	release()
	if !w.Ended() {
		t.Fatal("the turn's work outlived its last run")
	}
}

func TestARunThatGoesOnKeepsTheWorkOfTheOneBeforeIt(t *testing.T) {
	t.Parallel()
	sm := slots.NewManager(nil, time.Now)
	sm.DisplaysPresent([]int{0})
	l := runLeases{works: work.New(work.Options{Slots: sm})}
	_, id, before, err := l.Hold(t.Context(), runs.Request{Caller: skills.Caller{Kind: "task", ID: "t"}}, "first")
	if err != nil {
		t.Fatal(err)
	}
	w, err := l.works.Get(id, callerKey("task", "t"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, got, after, err := l.Hold(t.Context(), runs.Request{Work: w}, "second")
	if err != nil || got != id {
		t.Fatal(got, err)
	}
	before()
	if err := l.works.Use(ctx, 0, nil, nil, time.Second); err != nil {
		t.Fatalf("the waiting run took the lease of the one that goes on: %v", err)
	}
	after()
	if !w.Ended() {
		t.Fatal("the work outlived its last run")
	}
}
