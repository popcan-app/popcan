package slots

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

func TestBlockersByDisplay(t *testing.T) {
	c := NewCore(4)
	c.AddDisplay(5)
	h, _ := c.Submit(req(KindTask, "holder", "display:5"), t0)
	w, _ := c.Submit(req(KindRun, "waiter", "display:5"), t0)
	if h.Lease == nil || w.Waiter == nil {
		t.Fatal("setup")
	}
	bl := c.Blockers(w.Waiter.ID)
	if len(bl) != 1 || bl[0].ID != "holder" {
		t.Fatalf("%+v", bl)
	}
	if c.Blockers("nope") != nil {
		t.Fatal("unknown waiter")
	}
}

func TestPauseHoldsHolderUntilResume(t *testing.T) {
	m := NewManager(&fakeOps{}, (&clock{t: t0}).now)
	m.SetBudget("d", DefaultProfile(0, 0))
	h, _ := m.Acquire(context.Background(), "d", req(KindAgent, "a", SurfaceAny))
	_ = m.OwnerAction("d", h.Display(), ActionPause)
	if err := h.Check(); !errors.Is(err, ErrPaused) {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- h.Active(context.Background()) }()
	select {
	case <-done:
		t.Fatal("paused holder went on")
	case <-time.After(20 * time.Millisecond):
	}
	_ = m.OwnerAction("d", h.Display(), ActionResume)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestTicketWaitsAndCancels(t *testing.T) {
	m := NewManager(&fakeOps{}, (&clock{t: t0}).now)
	m.SetBudget("d", DefaultProfile(0, 0))
	ctx := context.Background()
	b, _ := m.Acquire(ctx, "d", req(KindRun, "b", SurfaceAny, "p.b"))
	tk, err := m.Enqueue("d", req(KindAgent, "a", SurfaceAny, "p.b"))
	if err != nil || tk.Granted() {
		t.Fatal(err)
	}
	if w, ok := m.Waiting("d", tk.Waiter()); !ok || w.Position != 1 {
		t.Fatalf("waiting %+v", w)
	}
	if bl := m.Blockers("d", tk.Waiter()); len(bl) != 1 || bl[0].ID != "b" {
		t.Fatalf("blockers %+v", bl)
	}
	if h, ok := m.AppHolder("d", "p.b"); !ok || h.ID != "b" {
		t.Fatalf("holder %+v", h)
	}
	tk.Cancel()
	if len(m.Snapshot("d").Queue) != 0 {
		t.Fatal("cancel left a waiter")
	}
	tk, _ = m.Enqueue("d", req(KindAgent, "a", SurfaceAny, "p.b"))
	b.Release()
	h, err := tk.Wait(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if l, _ := h.Lease(); !slices.Contains(l.Apps, "p.b") {
		t.Fatalf("lease %+v", l)
	}
}

func TestNamed(t *testing.T) {
	clk := &clock{t: t0}
	n := NewNamed(clk.now)
	ctx := context.Background()
	for _, tc := range []struct {
		keys []string
		ok   bool
	}{
		{[]string{"line:+15550100"}, true},
		{[]string{"alias:a@example.test", "account:main"}, true},
		{[]string{"app:*/p.a"}, true},
		{[]string{"line:"}, false},
		{[]string{"wifi:home"}, false},
		{[]string{"line:a b"}, false},
		{nil, false},
	} {
		_, err := n.Enqueue(Holder{Kind: KindRun, ID: "v", Name: "v"}, tc.keys)
		if (err == nil) != tc.ok {
			t.Fatalf("%v: %v", tc.keys, err)
		}
	}
	n = NewNamed(clk.now)
	h1, err := n.Acquire(ctx, Holder{Kind: KindTask, ID: "t1", Name: "t1"}, []string{"line:1"})
	if err != nil {
		t.Fatal(err)
	}
	low, _ := n.Enqueue(Holder{Kind: KindSchedule, ID: "s", Name: "s"}, []string{"line:1"})
	clk.add(time.Second)
	high, _ := n.Enqueue(Holder{Kind: KindMCP, ID: "m", Name: "m"}, []string{"line:1", "alias:x"})
	if w, _ := n.Waiting(high.Waiter()); w.Position != 1 {
		t.Fatalf("priority order: %+v", n.Snapshot().Queue)
	}
	if bl := n.Blockers(low.Waiter()); len(bl) != 1 || bl[0].ID != "t1" {
		t.Fatalf("blockers %+v", bl)
	}
	h1.Release()
	got, err := high.Wait(ctx)
	if err != nil || !slices.Equal(got.Keys(), []string{"alias:x", "line:1"}) {
		t.Fatal(err, got)
	}
	if low.Granted() {
		t.Fatal("low granted while high holds")
	}
	low.Cancel()
	got.Release()
	if s := n.Snapshot(); len(s.Leases) != 0 || len(s.Queue) != 0 {
		t.Fatalf("%+v", s)
	}
}

func TestNamedAgingAndCap(t *testing.T) {
	clk := &clock{t: t0}
	n := NewNamed(clk.now)
	_, _ = n.Acquire(context.Background(), Holder{Kind: KindOwner, ID: "o", Name: "o"}, []string{"line:1"})
	for i := range maxQueue {
		if _, err := n.Enqueue(Holder{Kind: KindTask, ID: "t", Name: "t"}, []string{"line:1"}); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, err := n.Enqueue(Holder{Kind: KindTask, ID: "t", Name: "t"}, []string{"line:1"}); !errors.Is(err, ErrQueueFull) {
		t.Fatal(err)
	}
}

func FuzzValidKey(f *testing.F) {
	for _, s := range []string{"line:1", "alias:", "account:\x00", "app:*/p"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if ValidKey(s) && (len(s) > maxKeyLen || !slices.ContainsFunc(namedPrefixes, func(p string) bool { return len(s) > len(p) && s[:len(p)] == p })) {
			t.Fatal(s)
		}
	})
}
