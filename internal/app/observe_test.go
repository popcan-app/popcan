package app

import (
	"context"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/digest"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/work"
)

func TestChatWorkTakesTheChatsReportLevel(t *testing.T) {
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
	if !(agentTraffic{Ring: traffic.NewRing(1)}).Visible(t.Context()) {
		t.Fatal("hidden by default")
	}
}

func TestARunBorrowedFromATurnOutlivesIt(t *testing.T) {
	m := slots.NewManager(nil, time.Now)
	m.DisplaysPresent("pixel-1", []int{0})
	a := &App{Works: work.New(work.Options{Slots: m})}
	ctx, done := a.chatWork(context.Background(), agent.Chat{Title: "c"})
	w, _ := work.From(ctx)
	if err := a.Works.Acquire(ctx, w, work.Need{Devices: []work.DeviceNeed{{Device: "pixel-1"}}}, time.Second); err != nil {
		t.Fatal(err)
	}
	rctx, id, release, err := runLeases{works: a.Works}.Hold(context.Background(), runs.Request{Device: "pixel-1", Work: w}, "run")
	if err != nil || id != w.ID {
		t.Fatal(id, err)
	}
	done()
	if err := a.Works.Use(rctx, "pixel-1", 0, nil, nil, time.Second); err != nil {
		t.Fatalf("the run lost its lease with the turn: %v", err)
	}
	release()
	if !w.Ended() {
		t.Fatal("the turn's work outlived its last run")
	}
}
