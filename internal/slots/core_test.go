package slots

import (
	"errors"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

var t0 = time.Unix(1_800_000_000, 0)

func req(kind Kind, id, surface string, apps ...string) Request {
	return Request{Holder: Holder{Kind: kind, ID: id, Name: id}, Surface: surface, Apps: apps}
}

func TestParallelDisplays(t *testing.T) {
	c := NewCore(3)
	var displays []int
	for i, app := range []string{"a.one", "a.two", "a.three"} {
		d, err := c.Submit(req(KindRun, "r"+string(rune('0'+i)), SurfaceAny, app), t0)
		if err != nil || d.Lease == nil || !d.CreateDisplay {
			t.Fatalf("run %d: %+v %v", i, d, err)
		}
		displays = append(displays, d.Lease.Display)
	}
	slices.Sort(displays)
	if displays = slices.Compact(displays); len(displays) != 3 || displays[0] == MainDisplay {
		t.Fatalf("displays %v", displays)
	}
	d, _ := c.Submit(req(KindRun, "r4", SurfaceAny, "a.four"), t0)
	if d.Lease != nil || d.Waiter == nil || d.Waiter.Reason == "" {
		t.Fatalf("over budget granted: %+v", d)
	}
}

func TestOwnerPresenceBlocksMain(t *testing.T) {
	c := NewCore(0)
	c.OwnerActivity(t0)
	d, _ := c.Submit(req(KindMCP, "m", SurfaceMain), t0.Add(time.Second))
	if d.Lease != nil {
		t.Fatal("agent took display 0 while the owner is present")
	}
	if d.Waiter.Reason != "the owner is using display 0" {
		t.Fatalf("reason %q", d.Waiter.Reason)
	}
	ds := c.Pump(t0.Add(3 * time.Minute))
	if len(ds) != 1 || ds[0].Lease.Display != MainDisplay {
		t.Fatalf("not granted after the owner left: %+v", ds)
	}
}

func TestSamePackageQueuesWithReason(t *testing.T) {
	c := NewCore(4)
	first, _ := c.Submit(req(KindRun, "first", SurfaceAny, "app.green"), t0)
	second, _ := c.Submit(req(KindRun, "second", SurfaceAny, "app.green"), t0)
	if second.Lease != nil || second.Waiter.Reason == "" {
		t.Fatalf("second granted: %+v", second)
	}
	ds, err := c.Release(first.Lease.ID, t0.Add(time.Second))
	if err != nil || len(ds) != 1 || ds[0].Waiter.ID != second.Waiter.ID {
		t.Fatalf("not handed over: %+v %v", ds, err)
	}
}

func TestPreemptionCooperative(t *testing.T) {
	c := NewCore(2)
	low, _ := c.Submit(Request{Holder: Holder{Kind: KindSchedule, ID: "s"}, Surface: SurfaceAny, Resources: []Resource{Keyboard}}, t0)
	if err := c.Check(low.Lease.ID, t0); err != nil {
		t.Fatal(err)
	}
	c.EnterAtomic(low.Lease.ID, t0)
	high, _ := c.Submit(Request{Holder: Holder{Kind: KindMCP, ID: "m"}, Surface: SurfaceAny, Resources: []Resource{Keyboard}}, t0)
	if high.Lease != nil || len(high.Preempted) != 1 {
		t.Fatalf("expected preemption mark: %+v", high)
	}
	if err := c.Check(low.Lease.ID, t0.Add(5*time.Second)); err != nil {
		t.Fatalf("atomic section interrupted: %v", err)
	}
	if err := c.Check(low.Lease.ID, t0.Add(25*time.Second)); !errors.Is(err, ErrPreempted) {
		t.Fatalf("atomicMax not enforced: %v", err)
	}
	c.LeaveAtomic(low.Lease.ID)
	ds, _ := c.Release(low.Lease.ID, t0.Add(26*time.Second))
	if len(ds) != 1 || ds[0].Waiter.ID != high.Waiter.ID {
		t.Fatalf("high not granted: %+v", ds)
	}
	if !slices.Contains(ds[0].Lease.Resources, Keyboard) {
		t.Fatal("keyboard missing")
	}
}

func TestAudioShared(t *testing.T) {
	c := NewCore(2)
	a, _ := c.Submit(Request{Holder: Holder{Kind: KindRun, ID: "a"}, Surface: SurfaceAny, Resources: []Resource{Audio}}, t0)
	b, _ := c.Submit(Request{Holder: Holder{Kind: KindRun, ID: "b"}, Surface: SurfaceAny, Resources: []Resource{Audio}}, t0)
	if a.Lease == nil || b.Lease == nil {
		t.Fatal("audio is exclusive")
	}
}

func TestDisplayLossAndRevoke(t *testing.T) {
	c := NewCore(2)
	d, _ := c.Submit(req(KindRun, "r", SurfaceAny, "x.y"), t0)
	_ = c.BindDisplay(d.Lease.Display, 3)
	if lost := c.DisplaysLost([]int{0}); len(lost) != 1 {
		t.Fatalf("lost %v", lost)
	}
	if err := c.Check(d.Lease.ID, t0); !errors.Is(err, ErrDisplayLost) {
		t.Fatal(err)
	}
	o, _ := c.Submit(req(KindTask, "t", SurfaceAny, "z.z"), t0)
	_ = c.Revoke(o.Lease.ID)
	if err := c.Check(o.Lease.ID, t0); !errors.Is(err, ErrRevoked) {
		t.Fatal(err)
	}
}

func TestIdleDisplays(t *testing.T) {
	c := NewCore(2)
	d, _ := c.Submit(req(KindRun, "r", SurfaceAny), t0)
	_ = c.BindDisplay(d.Lease.Display, 4)
	_, _ = c.Release(d.Lease.ID, t0)
	if got := c.Idle(t0.Add(time.Minute)); len(got) != 0 {
		t.Fatalf("idle too early %v", got)
	}
	if got := c.Idle(t0.Add(3 * time.Minute)); !slices.Equal(got, []int{4}) {
		t.Fatalf("idle %v", got)
	}
	again, _ := c.Submit(req(KindRun, "r2", SurfaceAny), t0)
	if again.Lease.Display != 4 || again.CreateDisplay {
		t.Fatalf("free display not reused: %+v", again)
	}
}

func TestAgingCappedBelowNextClass(t *testing.T) {
	c := NewCore(0)
	hold, _ := c.Submit(req(KindMCP, "hold", SurfaceMain), t0)
	low, _ := c.Submit(req(KindSchedule, "low", SurfaceMain), t0)
	now := t0.Add(10 * time.Minute)
	high, _ := c.Submit(req(KindTask, "task", SurfaceMain), now)
	ds, _ := c.Release(hold.Lease.ID, now)
	if len(ds) != 1 || ds[0].Waiter.ID != high.Waiter.ID {
		t.Fatalf("aged schedule jumped over a task: %+v", ds)
	}
	ds, _ = c.Release(ds[0].Lease.ID, now.Add(time.Second))
	if len(ds) != 1 || ds[0].Waiter.ID != low.Waiter.ID {
		t.Fatalf("schedule starved: %+v", ds)
	}
}

func TestValidate(t *testing.T) {
	bad := []Request{
		{Holder: Holder{Kind: "x", ID: "a"}, Surface: SurfaceAny},
		{Holder: Holder{Kind: KindRun}, Surface: SurfaceAny},
		{Holder: Holder{Kind: KindRun, ID: "a"}, Surface: "somewhere"},
		{Holder: Holder{Kind: KindRun, ID: "a"}, Surface: "display:-1"},
		{Holder: Holder{Kind: KindRun, ID: "a"}, Surface: SurfaceAny, Resources: []Resource{"laser"}},
		{Holder: Holder{Kind: KindRun, ID: "a"}, Surface: SurfaceAny, AtomicMax: time.Hour},
		{Holder: Holder{Kind: KindRun, ID: "a"}, Surface: SurfaceAny, Apps: []string{"com.example.app@0"}},
		{Holder: Holder{Kind: KindRun, ID: "a"}, Surface: SurfaceAny, Apps: []string{"com.example.app@1000"}},
	}
	for i, r := range bad {
		if !errors.Is(r.Validate(), ErrInvalid) {
			t.Errorf("%d accepted", i)
		}
	}
}

func TestBudget(t *testing.T) {
	tests := []struct {
		p    Profile
		want int
	}{
		{DefaultProfile(0, 0), 8},
		{DefaultProfile(4096, 0), 5},
		{DefaultProfile(8192, 2000), 2},
		{DefaultProfile(1024, 4000), 0},
	}
	for _, tt := range tests {
		if got := tt.p.MaxDisplays(); got != tt.want {
			t.Errorf("%+v: %d want %d", tt.p, got, tt.want)
		}
	}
}

func TestInvariantsUnderRandomSequences(t *testing.T) {
	kinds := []Kind{KindOwner, KindMCP, KindAgent, KindRun, KindTask, KindSchedule}
	surfaces := []string{SurfaceMain, SurfaceAny, SurfaceNew, "display:0", "display:1001"}
	apps := []string{"p.a", "p.b", "p.c", ""}
	ress := []Resource{Keyboard, Camera, Audio}
	for seed := range uint64(200) {
		rng := rand.New(rand.NewPCG(seed, 7))
		c := NewCore(rng.IntN(4))
		now := t0
		var live []string
		for step := range 120 {
			now = now.Add(time.Duration(rng.IntN(40)) * time.Second)
			switch rng.IntN(5) {
			case 0, 1, 2:
				r := Request{Holder: Holder{Kind: kinds[rng.IntN(len(kinds))], ID: "h"}, Surface: surfaces[rng.IntN(len(surfaces))]}
				if a := apps[rng.IntN(len(apps))]; a != "" {
					r.Apps = []string{a}
				}
				if rng.IntN(2) == 0 {
					r.Resources = []Resource{ress[rng.IntN(len(ress))]}
				}
				d, err := c.Submit(r, now)
				if err == nil && d.Lease != nil {
					live = append(live, d.Lease.ID)
				}
			case 3:
				if len(live) > 0 {
					i := rng.IntN(len(live))
					ds, _ := c.Release(live[i], now)
					live = slices.Delete(live, i, i+1)
					for _, d := range ds {
						live = append(live, d.Lease.ID)
					}
				}
			case 4:
				if rng.IntN(2) == 0 {
					c.OwnerActivity(now)
				}
				for _, d := range c.Pump(now) {
					live = append(live, d.Lease.ID)
				}
			}
			checkInvariants(t, c, seed, step)
		}
	}
}

func checkInvariants(t *testing.T, c *Core, seed uint64, step int) {
	t.Helper()
	apps := map[string]string{}
	res := map[Resource]string{}
	disp := map[int]string{}
	for _, l := range c.sortedLeases() {
		for _, a := range l.Apps {
			if o, ok := apps[a]; ok {
				t.Fatalf("seed %d step %d: app %s held by %s and %s", seed, step, a, o, l.ID)
			}
			apps[a] = l.ID
		}
		for _, r := range l.Resources {
			if !r.Exclusive() {
				continue
			}
			if o, ok := res[r]; ok {
				t.Fatalf("seed %d step %d: %s held twice (%s, %s)", seed, step, r, o, l.ID)
			}
			res[r] = l.ID
		}
		if o, ok := disp[l.Display]; ok {
			t.Fatalf("seed %d step %d: display %d held twice (%s, %s)", seed, step, l.Display, o, l.ID)
		}
		disp[l.Display] = l.ID
	}
	if c.virtualCount() > c.MaxDisplays {
		t.Fatalf("seed %d step %d: %d virtual displays over budget %d", seed, step, c.virtualCount(), c.MaxDisplays)
	}
}

func TestCloneSlotsConcurrency(t *testing.T) {
	c := NewCore(4)
	c.MaxClones = 1
	d1, err := c.Submit(req(KindAgent, "a1", SurfaceAny, "com.example.app"), t0)
	if err != nil || d1.Lease == nil || d1.Lease.CloneSlots["com.example.app"] != 0 {
		t.Fatalf("first agent: %+v %v", d1, err)
	}
	d2, err := c.Submit(req(KindAgent, "a2", SurfaceAny, "com.example.app"), t0)
	if err != nil || d2.Lease == nil || d2.Lease.CloneSlots["com.example.app"] != 1 || d2.Lease.Display == d1.Lease.Display {
		t.Fatalf("second concurrent agent: %+v %v", d2, err)
	}
	d3, err := c.Submit(req(KindAgent, "a3", SurfaceAny, "com.example.app"), t0)
	if err != nil || d3.Lease != nil || d3.Waiter == nil {
		t.Fatalf("third agent beyond clones: %+v %v", d3, err)
	}
	ds, err := c.Release(d1.Lease.ID, t0.Add(time.Second))
	if err != nil || len(ds) != 1 || ds[0].Lease.CloneSlots["com.example.app"] != 0 {
		t.Fatalf("woke up third agent: %+v %v", ds, err)
	}
}

func TestProfileTargetsSeparateAndExclusivePerUser(t *testing.T) {
	c := NewCore(4)
	c.MaxClones = 2
	d0, err := c.Submit(req(KindAgent, "a0", SurfaceAny, "com.example.app"), t0)
	if err != nil || d0.Lease == nil {
		t.Fatalf("user 0: %+v %v", d0, err)
	}
	d10, err := c.Submit(req(KindAgent, "a10", SurfaceAny, "com.example.app@10"), t0)
	if err != nil || d10.Lease == nil || d10.Lease.Users["com.example.app@10"] != 10 {
		t.Fatalf("user 10: %+v %v", d10, err)
	}
	dup, err := c.Submit(req(KindAgent, "a10b", SurfaceAny, "com.example.app@10"), t0)
	if err != nil || dup.Lease != nil || dup.Waiter == nil {
		t.Fatalf("duplicate @10 should queue: %+v %v", dup, err)
	}
}

func TestShapesDoNotShareADisplay(t *testing.T) {
	c := NewCore(3)
	wide := Shape{Width: 1280, Height: 720, DPI: 240}
	take := func(id string, s Shape) Decision {
		t.Helper()
		r := req(KindRun, id, SurfaceAny, "app."+id)
		r.Shape = s
		d, err := c.Submit(r, t0)
		if err != nil || d.Lease == nil {
			t.Fatalf("%+v %v", d, err)
		}
		return d
	}
	a := take("a", wide)
	if !a.CreateDisplay || a.Shape != wide {
		t.Fatalf("%+v", a)
	}
	if _, err := c.Release(a.Lease.ID, t0); err != nil {
		t.Fatal(err)
	}
	if b := take("b", Shape{}); !b.CreateDisplay || b.Lease.Display == a.Lease.Display {
		t.Fatalf("a plain request got the wide display: %+v", b)
	}
	if again := take("c", wide); again.CreateDisplay || again.Lease.Display != a.Lease.Display {
		t.Fatalf("the wide display was not used again: %+v", again)
	}
	r := req(KindRun, "d", SurfaceAny, "app.d")
	r.Shape = Shape{Width: 1, Height: 1, DPI: 1}
	if _, err := c.Submit(r, t0); err == nil {
		t.Fatal("a one pixel display")
	}
}

func TestDriverIsWhoeverHoldsTheDisplayButTheOwner(t *testing.T) {
	agent := Holder{Kind: KindAgent, ID: "a", Name: "Helper"}
	s := Snapshot{Leases: []Lease{
		{Holder: agent, Display: 0},
		{Holder: Holder{Kind: KindOwner}, Display: 1},
		{Holder: agent, Display: 2, Paused: true},
		{Holder: agent, Display: 3, Revoked: true},
	}}
	if h, ok := s.Driver(0); !ok || h.Name != "Helper" {
		t.Fatalf("%+v %v", h, ok)
	}
	for _, d := range []int{1, 2, 3, 4} {
		if _, ok := s.Driver(d); ok {
			t.Errorf("display %d driven", d)
		}
	}
	s.OwnerPinned = true
	if _, ok := s.Driver(0); ok {
		t.Fatal("pinned display 0 driven by an agent")
	}
}
