package work

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/slots"
)

type noDisplays struct{}

func (noDisplays) CreateDisplay(context.Context, string) (int, error) { return 0, errors.New("no") }
func (noDisplays) RemoveDisplay(context.Context, string, int) error   { return nil }

type rec struct {
	mu     sync.Mutex
	events []string
}

func (r *rec) record(work, kind string, data any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if m, ok := data.(map[string]any); ok {
		r.events = append(r.events, work+":"+m["event"].(string))
	} else if m, ok := data.(map[string]string); ok {
		r.events = append(r.events, work+":"+m["event"])
	}
}

func setup(t *testing.T) (*Service, *rec, *[]string) {
	t.Helper()
	m := slots.NewManager(noDisplays{}, time.Now)
	m.SetBudget("d1", slots.DefaultProfile(0, 0))
	m.SetBudget("d2", slots.DefaultProfile(0, 0))
	m.DisplaysPresent("d1", []int{0, 1, 2})
	m.DisplaysPresent("d2", []int{0, 1})
	r := &rec{}
	var ended []string
	var mu sync.Mutex
	s := New(Options{Slots: m, Now: time.Now, Record: r.record, Ended: func(dev, wk string) { mu.Lock(); ended = append(ended, dev); mu.Unlock() }})
	return s, r, &ended
}

func begin(t *testing.T, s *Service, k Kind) *Work {
	t.Helper()
	w, err := s.Begin(k, "owner:o", string(k), 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.End(w) })
	return w
}

func dev(device string, display int, apps ...string) Need {
	return Need{Devices: []DeviceNeed{{Device: device, Display: display, Apps: apps}}}
}

func TestSameAppQueuesAndKeepsPlace(t *testing.T) {
	s, _, ended := setup(t)
	ctx := context.Background()
	a, b := begin(t, s, KindRun), begin(t, s, KindRun)
	if err := s.Acquire(ctx, a, dev("d1", 1, "p.x"), time.Second); err != nil {
		t.Fatal(err)
	}
	err := s.Acquire(ctx, b, dev("d1", 2, "p.x"), 10*time.Millisecond)
	q, ok := errors.AsType[*Queued](err)
	if !ok || q.Position != 1 || q.HeldBy == nil || q.HeldBy.ID != a.ID || q.WaitingFor[0] != "p.x" || q.RetryAfterMs == 0 || q.HeldFor == "" {
		t.Fatalf("queued answer: %v %+v", err, q)
	}
	s.mu.Lock()
	waiter := s.waits[b.ID]
	s.mu.Unlock()
	s.End(a)
	if err := s.Acquire(ctx, b, dev("d1", 2, "p.x"), time.Second); err != nil {
		t.Fatal(err)
	}
	<-waiter.done
	if waiter.err != nil {
		t.Fatal("the place in the queue was not reused", waiter.err)
	}
	if !s.Holds(b, "d1", "p.x") || s.HolderOf("d1", "p.x") != b.ID {
		t.Fatal("holder")
	}
	if len(*ended) != 1 || (*ended)[0] != "d1" {
		t.Fatalf("ended %v", *ended)
	}
}

func TestAddingReleasesEverythingAndRequeues(t *testing.T) {
	s, r, _ := setup(t)
	ctx := context.Background()
	a, b := begin(t, s, KindChat), begin(t, s, KindRun)
	steps := []Need{
		dev("d1", 1),
		dev("d1", 1, "p.a"),
		{Devices: []DeviceNeed{{Device: "d1", Display: 1, Apps: []string{"p.b"}, Resources: []slots.Resource{slots.Keyboard}}}},
		{Keys: []string{"line:1"}},
	}
	for _, n := range steps {
		if err := s.Acquire(ctx, a, n, time.Second); err != nil {
			t.Fatal(err)
		}
	}
	if !s.Holds(a, "d1", "p.a") || !s.Holds(a, "d1", "p.b") || len(s.View(a).Named) != 1 {
		t.Fatalf("lost what was held: %+v", s.View(a))
	}
	if err := s.Acquire(ctx, b, Need{Keys: []string{"line:2"}}, time.Second); err != nil {
		t.Fatal(err)
	}
	if _, ok := errors.AsType[*Queued](s.Acquire(ctx, a, Need{Keys: []string{"line:2"}}, 10*time.Millisecond)); !ok {
		t.Fatal("line:2 is held by b")
	}
	if s.Holds(a, "d1", "p.a") || len(s.View(a).Named) != 0 {
		t.Fatal("a work held something while it waited for its keys")
	}
	if v := s.View(a); v.Waiting == nil || len(v.Waiting.Need) != 1 || len(v.Waiting.Keys) != 2 || v.Waiting.Device != "" || v.Waiting.Position != 1 {
		t.Fatalf("view of the wait: %+v", v.Waiting)
	}
	s.End(b)
	if err := s.Acquire(ctx, a, Need{Keys: []string{"line:2"}}, time.Second); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"p.a", "p.b"} {
		if !s.Holds(a, "d1", p) {
			t.Fatal("requeue lost", p)
		}
	}
	if v := s.View(a); !slices.Equal(v.Named, []string{"line:1", "line:2"}) {
		t.Fatalf("keys %v", v.Named)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !slices.Contains(r.events, a.ID+":requeued") {
		t.Fatalf("no requeue record: %v", r.events)
	}
}

func TestMovingDisplaysReplacesTheLease(t *testing.T) {
	s, _, _ := setup(t)
	ctx := context.Background()
	a := begin(t, s, KindChat)
	if err := s.Acquire(ctx, a, dev("d1", 1, "p.a"), time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.Acquire(ctx, a, dev("d1", 2), time.Second); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.DisplayOf(a, "d1"); n != 2 || s.Holds(a, "d1", "p.a") {
		t.Fatalf("display %d", n)
	}
}

func TestOverlappingSetsNeverDeadlock(t *testing.T) {
	s, _, _ := setup(t)
	ctx := context.Background()
	w1, w2 := begin(t, s, KindChat), begin(t, s, KindChat)
	if err := s.Acquire(ctx, w1, dev("d1", 1, "p.a"), time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.Acquire(ctx, w2, Need{Keys: []string{"line:1"}}, time.Second); err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 2)
	go func() { errs <- s.Acquire(ctx, w1, Need{Keys: []string{"line:1"}}, 5*time.Second) }()
	go func() { errs <- s.Acquire(ctx, w2, dev("d1", 2, "p.a"), 5*time.Second) }()
	first := <-errs
	if first != nil {
		t.Fatal(first)
	}
	winner, loser := w1, w2
	if s.Holds(w2, "d1", "p.a") {
		winner, loser = w2, w1
	}
	s.End(winner)
	if err := <-errs; err != nil {
		t.Fatal("the loser was never granted", err)
	}
	if v := s.View(loser); len(v.Named) != 1 || len(v.Leases) != 1 {
		t.Fatalf("loser holds %+v", v)
	}
}

func TestRandomOverlappingWorksAllFinish(t *testing.T) {
	s, _, _ := setup(t)
	items := []Need{
		{Keys: []string{"line:1"}},
		{Keys: []string{"alias:a@example.test"}},
		dev("d1", 1, "p.a"),
		dev("d1", 1, "p.b"),
		dev("d2", 1, "p.a"),
		{Devices: []DeviceNeed{{Device: "d2", Display: 1, Resources: []slots.Resource{slots.Keyboard}}}},
	}
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for i := range 8 {
		wg.Go(func() {
			rng := rand.New(rand.NewPCG(uint64(i), 7))
			kinds := []Kind{KindChat, KindRun, KindTask, KindMCP}
			for range 6 {
				w, err := s.Begin(kinds[rng.IntN(len(kinds))], "owner:o", "w", 0)
				if err != nil {
					errs <- err
					return
				}
				for range 1 + rng.IntN(3) {
					if err := s.Acquire(context.Background(), w, items[rng.IntN(len(items))], 10*time.Second); err != nil {
						errs <- err
						s.End(w)
						return
					}
				}
				time.Sleep(time.Duration(rng.IntN(500)) * time.Microsecond)
				s.End(w)
			}
		})
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatalf("works stuck: %+v", s.List())
	}
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

func TestNamedIsSharedAcrossDevices(t *testing.T) {
	s, _, _ := setup(t)
	ctx := context.Background()
	a, b := begin(t, s, KindRun), begin(t, s, KindRun)
	if err := s.Acquire(ctx, a, Need{Keys: []string{"line:1"}, Devices: dev("d1", 1).Devices}, time.Second); err != nil {
		t.Fatal(err)
	}
	err := s.Acquire(ctx, b, Need{Keys: []string{"line:1"}, Devices: dev("d2", 1).Devices}, 10*time.Millisecond)
	if q, ok := errors.AsType[*Queued](err); !ok || q.HeldBy.ID != a.ID || q.WaitingFor[0] != "line:1" {
		t.Fatalf("%v", err)
	}
	if v := s.View(b); len(v.Leases) != 0 {
		t.Fatal("b took its device before the line")
	}
	if err := s.Acquire(ctx, a, Need{Keys: []string{"line:1"}}, time.Second); err != nil {
		t.Fatal("re-asking for a held key", err)
	}
}

func TestUseGate(t *testing.T) {
	s, _, _ := setup(t)
	ctx := context.Background()
	if err := s.Use(ctx, "d1", 1, nil, nil, time.Second); !errors.Is(err, ErrNoLease) {
		t.Fatal(err)
	}
	w := begin(t, s, KindMCP)
	wctx := With(ctx, w)
	if err := s.Use(wctx, "d1", 1, []string{"p.a"}, nil, time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.o.Slots.OwnerAction("d1", 1, slots.ActionStop); err != nil {
		t.Fatal(err)
	}
	if err := s.Use(wctx, "d1", 1, []string{"p.a"}, nil, time.Second); !errors.Is(err, slots.ErrRevoked) {
		t.Fatal(err)
	}
	if s.Holds(w, "d1", "p.a") {
		t.Fatal("revoked lease kept")
	}
	if err := s.Use(wctx, "d1", 1, []string{"p.a"}, nil, time.Second); err != nil {
		t.Fatal("asking again after a revoke", err)
	}
}

func TestOwnershipSweepAndEnd(t *testing.T) {
	s, _, _ := setup(t)
	w, err := s.Begin(KindMCP, "token:a", "client", time.Nanosecond)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(w.ID, "token:b"); !errors.Is(err, ErrNotFound) {
		t.Fatal("another caller named the work")
	}
	if _, err := s.Get(w.ID, "token:a"); err != nil {
		t.Fatal(err)
	}
	if err := s.Acquire(context.Background(), w, dev("d1", 1, "p.a"), time.Second); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Millisecond)
	s.Sweep()
	if _, err := s.Get(w.ID, "token:a"); !errors.Is(err, ErrNotFound) {
		t.Fatal("idle work survived")
	}
	if err := s.Acquire(context.Background(), w, dev("d1", 1), time.Second); !errors.Is(err, ErrEnded) {
		t.Fatal(err)
	}
	if len(s.List()) != 0 {
		t.Fatal("list")
	}
	if _, err := s.Begin("robot", "", "", 0); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}

func TestHoldingsAPI(t *testing.T) {
	s, _, _ := setup(t)
	e := apitest.New(t)
	Register(e.API, s)
	e.Start()
	e.Owner()
	w := begin(t, s, KindTask)
	if err := s.Acquire(context.Background(), w, Need{Keys: []string{"line:1"}, Devices: dev("d1", 1, "p.a").Devices}, time.Second); err != nil {
		t.Fatal(err)
	}
	code, body := e.Do(http.MethodGet, "/api/v1/works", "")
	if code != http.StatusOK || !strings.Contains(body, `"apps":["p.a"]`) || !strings.Contains(body, `"line:1"`) || !strings.Contains(body, w.ID) {
		t.Fatal(code, body)
	}
}

func TestAtomicSectionIsNotPreempted(t *testing.T) {
	for _, tc := range []struct {
		name   string
		atomic bool
	}{{"outside a section the run is preempted", false}, {"inside a section it keeps the lease", true}} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, _ := setup(t)
			ctx := context.Background()
			run := begin(t, s, KindRun)
			rctx := With(ctx, run)
			need := Need{Devices: []DeviceNeed{{Device: "d1", Display: 1, Apps: []string{"com.authenticator.example"}}}}
			if err := s.Acquire(ctx, run, need, time.Second); err != nil {
				t.Fatal(err)
			}
			if tc.atomic {
				if err := s.Atomic(rctx, "d1", true); err != nil {
					t.Fatal(err)
				}
			}
			mcp := begin(t, s, KindMCP)
			err := s.Acquire(ctx, mcp, Need{Devices: []DeviceNeed{{Device: "d1", Display: 2, Apps: []string{"com.authenticator.example"}}}}, 20*time.Millisecond)
			if _, ok := errors.AsType[*Queued](err); !ok {
				t.Fatalf("the higher work did not queue: %v", err)
			}
			err = s.Use(rctx, "d1", 1, []string{"com.authenticator.example"}, nil, time.Second)
			if tc.atomic != (err == nil) {
				t.Fatalf("use inside=%v: %v", tc.atomic, err)
			}
			if !tc.atomic {
				if !errors.Is(err, slots.ErrPreempted) {
					t.Fatal(err)
				}
				return
			}
			if err := s.Atomic(rctx, "d1", false); err != nil {
				t.Fatal(err)
			}
			if err := s.Use(rctx, "d1", 1, []string{"com.authenticator.example"}, nil, 20*time.Millisecond); !errors.Is(err, slots.ErrPreempted) {
				t.Fatalf("after the section: %v", err)
			}
		})
	}
	s, _, _ := setup(t)
	if err := s.Atomic(context.Background(), "d1", true); !errors.Is(err, ErrNoLease) {
		t.Fatal(err)
	}
}

func TestTurnRenewsAnEndedWork(t *testing.T) {
	s, r, _ := setup(t)
	ctx := context.Background()
	w, err := s.Begin(KindChat, "agent:a", "chat", 0)
	if err != nil {
		t.Fatal(err)
	}
	w.Attached(func() any { return "cursor" })
	tctx := WithTurn(ctx, w)
	if got, err := s.Renew(tctx); err != nil || got != w {
		t.Fatalf("live work: %v %v", got, err)
	}
	s.End(w)
	fresh, err := s.Renew(tctx)
	if err != nil || fresh == w || fresh.Kind != KindChat || fresh.Owner != "agent:a" || fresh.Label != "chat" || fresh.Ended() {
		t.Fatalf("renewed: %+v %v", fresh, err)
	}
	t.Cleanup(func() { s.End(fresh) })
	if cur, ok := From(tctx); !ok || cur != fresh {
		t.Fatal("the turn does not see the fresh work")
	}
	if again, err := s.Renew(tctx); err != nil || again != fresh {
		t.Fatal("a second call renewed again")
	}
	if fresh.Attached(func() any { return "new" }) != "cursor" {
		t.Fatal("the fresh work lost what was attached")
	}
	if err := s.Use(tctx, "d1", 1, nil, nil, time.Second); err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	renewed := slices.Contains(r.events, fresh.ID+":renewed")
	r.mu.Unlock()
	if !renewed {
		t.Fatal("no renewed event")
	}

	run, err := s.Begin(KindRun, "agent:a", "run", 0)
	if err != nil {
		t.Fatal(err)
	}
	rctx := With(ctx, run)
	s.End(run)
	if _, err := s.Renew(rctx); !errors.Is(err, ErrEnded) {
		t.Fatalf("a run's ended work was renewed: %v", err)
	}
	if _, err := s.Renew(ctx); !errors.Is(err, ErrNoLease) {
		t.Fatal(err)
	}
}

func TestTouchKeepsAnIdleWork(t *testing.T) {
	m := slots.NewManager(noDisplays{}, time.Now)
	now := time.Unix(1000, 0)
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	advance := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }
	s := New(Options{Slots: m, Now: clock})
	w, err := s.Begin(KindMCP, "token:a", "client", DefaultIdle)
	if err != nil {
		t.Fatal(err)
	}
	chat, err := s.Begin(KindChat, "agent:a", "chat", 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.End(chat) })
	advance(DefaultIdle - time.Second)
	s.Touch(w)
	advance(DefaultIdle - time.Second)
	s.Sweep()
	if w.Ended() {
		t.Fatal("a touched work was swept")
	}
	advance(DefaultIdle)
	s.Sweep()
	if !w.Ended() {
		t.Fatal("an idle work survived")
	}
	advance(time.Hour)
	s.Sweep()
	if chat.Ended() {
		t.Fatal("a work without an idle limit was swept")
	}
}

func TestHoldingFindsTheOwnersWork(t *testing.T) {
	s, _, _ := setup(t)
	w := begin(t, s, KindMCP)
	if err := s.Acquire(context.Background(), w, dev("d1", 1, "p.a"), time.Second); err != nil {
		t.Fatal(err)
	}
	one, zero := 1, 0
	for _, tc := range []struct {
		name    string
		owner   string
		device  string
		display *int
		want    bool
	}{
		{"held display", "owner:o", "d1", &one, true},
		{"any display", "owner:o", "d1", nil, true},
		{"other display", "owner:o", "d1", &zero, false},
		{"other device", "owner:o", "d2", nil, false},
		{"other owner", "token:x", "d1", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, n, ok := s.Holding(tc.owner, tc.device, tc.display)
			if ok != tc.want || ok && (got != w || n != 1) {
				t.Fatal(ok, got, n)
			}
		})
	}
}

func TestExtendKeepsTheOwnersLease(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cancel bool
	}{
		{"timeout", false},
		{"cancelled", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, _ := setup(t)
			w := begin(t, s, KindChat)
			if err := s.Acquire(context.Background(), w, dev("d1", 0), time.Second); err != nil {
				t.Fatal(err)
			}
			other := begin(t, s, KindMCP)
			if err := s.Acquire(context.Background(), other, dev("d1", 1, "p.x"), time.Second); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			if tc.cancel {
				time.AfterFunc(20*time.Millisecond, cancel)
			} else {
				defer cancel()
			}
			if err := s.Extend(ctx, w, dev("d1", 0, "p.x"), 50*time.Millisecond); err == nil {
				t.Fatal("granted an app another work holds")
			}
			if n, ok := s.DisplayOf(w, "d1"); !ok || n != 0 {
				t.Fatal("the work lost its display", n, ok)
			}
			s.mu.Lock()
			_, waiting := s.waits[w.ID]
			s.mu.Unlock()
			if waiting {
				t.Fatal("the work is still queued for the app")
			}
		})
	}
}

func TestFinishWaitsForBorrows(t *testing.T) {
	s, _, _ := setup(t)
	w := begin(t, s, KindChat)
	if err := s.Acquire(context.Background(), w, dev("d1", 0), time.Second); err != nil {
		t.Fatal(err)
	}
	release, ok := s.Borrow(w)
	if !ok {
		t.Fatal("not borrowed")
	}
	s.Finish(w)
	if w.Ended() {
		t.Fatal("ended under a borrowed run")
	}
	if err := s.Use(With(context.Background(), w), "d1", 0, nil, nil, time.Second); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Borrow(w); ok {
		t.Fatal("borrowed a finished work")
	}
	release()
	release()
	if !w.Ended() {
		t.Fatal("not ended after the last borrow")
	}
}
