package views_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/capacity"
	"github.com/popcan-app/popcan/internal/scripthost"
)

// countingEngine holds every page view until it is let go and keeps the most drawn at once.
type countingEngine struct {
	scripthost.Engine
	hold     chan struct{}
	mu       sync.Mutex
	in, most int
}

func (g *countingEngine) Call(ctx context.Context, files scripthost.Files, entry, name string, params json.RawMessage, mutates bool, e scripthost.Env) (json.RawMessage, error) {
	if name == "page_all" {
		g.mu.Lock()
		g.in++
		g.most = max(g.most, g.in)
		g.mu.Unlock()
		defer func() { g.mu.Lock(); g.in--; g.mu.Unlock() }()
		select {
		case <-g.hold:
		case <-ctx.Done():
		}
	}
	return g.Engine.Call(ctx, files, entry, name, params, mutates, e)
}

func (g *countingEngine) counts() (in, most int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.in, g.most
}

func TestSkillsAreDrawnAsManyAtOnceAsTheLimitSays(t *testing.T) {
	var limit atomic.Int32
	limit.Store(2)
	lanes := capacity.NewSem(func() int { return int(limit.Load()) })
	e := newEnvWith(t, func() time.Time { return time.Unix(1_800_000_000, 0) }, lanes)
	g := &countingEngine{Engine: e.host.Engine, hold: make(chan struct{})}
	e.host.Engine = g
	for i := range 4 {
		slug := fmt.Sprintf("shop%d", i)
		e.save(t, slug, files(scripthost.Files{"pages/all.mdx": signalPage("All", `why: "x"`, "All")}))
		e.approve(t, slug)
	}
	done := make(chan bool)
	go func() { done <- e.views.Flush(t.Context()) }()
	waitUntil(t, func() bool { in, _ := g.counts(); return in == 2 })
	time.Sleep(50 * time.Millisecond)
	if in, most := g.counts(); in != 2 || most != 2 || lanes.Waiting() != 2 {
		t.Fatalf("%d drawn, %d at most, %d waiting at a limit of two", in, most, lanes.Waiting())
	}
	limit.Store(4)
	lanes.Wake()
	waitUntil(t, func() bool { in, _ := g.counts(); return in == 4 })
	close(g.hold)
	if <-done {
		t.Fatal("scripts were gone")
	}
	if lanes.InUse() != 0 {
		t.Fatal(lanes.InUse())
	}
}

func waitUntil(t *testing.T, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("timed out")
		}
	}
}
