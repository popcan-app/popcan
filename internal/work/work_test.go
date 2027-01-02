package work

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/slots"
)

type noDisplays struct{}

func (noDisplays) CreateDisplay(context.Context, slots.Shape) (int, error) {
	return 0, errors.New("no")
}
func (noDisplays) RemoveDisplay(context.Context, int) error { return nil }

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
	m.SetBudget(slots.DefaultProfile(0, 0))
	m.DisplaysPresent([]int{0, 1, 2})
	r := &rec{}
	var ended []string
	var mu sync.Mutex
	s := New(Options{Slots: m, Now: time.Now, Record: r.record, Ended: func(wk string) { mu.Lock(); ended = append(ended, wk); mu.Unlock() }})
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

func disp(display int, apps ...string) Need {
	return Need{Display: display, DisplaySet: true, Apps: apps}
}

func TestSameAppQueuesAndKeepsPlace(t *testing.T) {
	s, _, ended := setup(t)
	ctx := context.Background()
	a, b := begin(t, s, KindRun), begin(t, s, KindRun)
	if err := s.Acquire(ctx, a, disp(1, "p.x"), time.Second); err != nil {
		t.Fatal(err)
	}
	err := s.Acquire(ctx, b, disp(2, "p.x"), 10*time.Millisecond)
	q, ok := errors.AsType[*Queued](err)
	if !ok || q.Position != 1 || q.HeldBy == nil || q.HeldBy.ID != a.ID || q.WaitingFor[0] != "p.x" || q.RetryAfterMs == 0 || q.HeldFor == "" {
		t.Fatalf("queued answer: %v %+v", err, q)
	}
	s.mu.Lock()
	waiter := s.waits[b.ID]
	s.mu.Unlock()
	s.End(a)
	if err := s.Acquire(ctx, b, disp(2, "p.x"), time.Second); err != nil {
		t.Fatal(err)
	}
	<-waiter.done
	if waiter.err != nil {
		t.Fatal("the place in the queue was not reused", waiter.err)
	}
	if !s.Holds(b, "p.x") || s.HolderOf("p.x") != b.ID {
		t.Fatal("holder")
	}
	if len(*ended) != 1 || (*ended)[0] != a.ID {
		t.Fatalf("ended %v", *ended)
	}
}

func TestAFreeLeaseIsNeverAnsweredAsQueued(t *testing.T) {
	slow := func() time.Time { time.Sleep(20 * time.Millisecond); return time.Now() }
	m := slots.NewManager(noDisplays{}, slow)
	m.SetBudget(slots.DefaultProfile(0, 0))
	m.DisplaysPresent([]int{0, 1})
	s := New(Options{Slots: m, Named: slots.NewNamed(slow)})
	a, b := begin(t, s, KindMCP), begin(t, s, KindMCP)
	need := func(display int, key string) Need {
		return Need{Keys: []string{key}, Display: display, DisplaySet: true}
	}
	if err := s.Acquire(t.Context(), a, need(0, "line:k"), 0); err != nil {
		t.Fatal("a free lease that took a moment", err)
	}
	var q *Queued
	if err := s.Acquire(t.Context(), b, need(1, "line:k"), 0); !errors.As(err, &q) || !slices.Contains(q.WaitingFor, "line:k") || q.HeldBy == nil || q.HeldBy.ID != a.ID {
		t.Fatalf("a held key: %v %+v", err, q)
	}
	s.Release(b)
	if err := s.Acquire(t.Context(), b, need(0, "line:other"), 0); !errors.As(err, &q) || q.HeldBy == nil || q.HeldBy.ID != a.ID {
		t.Fatalf("a held display: %v %+v", err, q)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.Acquire(ctx, begin(t, s, KindMCP), need(1, "line:third"), time.Minute); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestAddingReleasesEverythingAndRequeues(t *testing.T) {
	s, r, _ := setup(t)
	ctx := context.Background()
	a, b := begin(t, s, KindChat), begin(t, s, KindRun)
	steps := []Need{
		disp(1),
		disp(1, "p.a"),
		{Display: 1, DisplaySet: true, Apps: []string{"p.b"}, Resources: []slots.Resource{slots.Keyboard}},
		{Keys: []string{"line:1"}},
	}
	for _, n := range steps {
		if err := s.Acquire(ctx, a, n, time.Second); err != nil {
			t.Fatal(err)
		}
	}
	if !s.Holds(a, "p.a") || !s.Holds(a, "p.b") || len(s.View(a).Named) != 1 {
		t.Fatalf("lost what was held: %+v", s.View(a))
	}
	if err := s.Acquire(ctx, b, Need{Keys: []string{"line:2"}}, time.Second); err != nil {
		t.Fatal(err)
	}
	if _, ok := errors.AsType[*Queued](s.Acquire(ctx, a, Need{Keys: []string{"line:2"}}, 10*time.Millisecond)); !ok {
		t.Fatal("line:2 is held by b")
	}
	if s.Holds(a, "p.a") || len(s.View(a).Named) != 0 {
		t.Fatal("a work held something while it waited for its keys")
	}
	if v := s.View(a); v.Waiting == nil || len(v.Waiting.Need) != 1 || len(v.Waiting.Keys) != 2 || v.Waiting.Position != 1 {
		t.Fatalf("view of the wait: %+v", v.Waiting)
	}
	s.End(b)
	if err := s.Acquire(ctx, a, Need{Keys: []string{"line:2"}}, time.Second); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"p.a", "p.b"} {
		if !s.Holds(a, p) {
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
	if err := s.Acquire(ctx, a, disp(1, "p.a"), time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.Acquire(ctx, a, disp(2), time.Second); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.DisplayOf(a); n != 2 || s.Holds(a, "p.a") {
		t.Fatalf("display %d", n)
	}
}

func TestOverlappingSetsNeverDeadlock(t *testing.T) {
	s, _, _ := setup(t)
	ctx := context.Background()
	w1, w2 := begin(t, s, KindChat), begin(t, s, KindChat)
	if err := s.Acquire(ctx, w1, disp(1, "p.a"), time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.Acquire(ctx, w2, Need{Keys: []string{"line:1"}}, time.Second); err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 2)
	go func() { errs <- s.Acquire(ctx, w1, Need{Keys: []string{"line:1"}}, 5*time.Second) }()
	go func() { errs <- s.Acquire(ctx, w2, disp(2, "p.a"), 5*time.Second) }()
	first := <-errs
	if first != nil {
		t.Fatal(first)
	}
	winner, loser := w1, w2
	if s.Holds(w2, "p.a") {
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
		disp(1, "p.a"),
		disp(1, "p.b"),
		disp(2, "p.a"),
		{Display: 2, DisplaySet: true, Resources: []slots.Resource{slots.Keyboard}},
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

func TestNamedBlocksBeforePhoneLease(t *testing.T) {
	s, _, _ := setup(t)
	ctx := context.Background()
	a, b := begin(t, s, KindRun), begin(t, s, KindRun)
	if err := s.Acquire(ctx, a, Need{Keys: []string{"line:1"}, Display: 1, DisplaySet: true}, time.Second); err != nil {
		t.Fatal(err)
	}
	err := s.Acquire(ctx, b, Need{Keys: []string{"line:1"}, Display: 2, DisplaySet: true}, 10*time.Millisecond)
	if q, ok := errors.AsType[*Queued](err); !ok || q.HeldBy.ID != a.ID || q.WaitingFor[0] != "line:1" {
		t.Fatalf("%v", err)
	}
	if v := s.View(b); len(v.Leases) != 0 {
		t.Fatal("b took its display before the line")
	}
	if err := s.Acquire(ctx, a, Need{Keys: []string{"line:1"}}, time.Second); err != nil {
		t.Fatal("re-asking for a held key", err)
	}
}

func TestUseGate(t *testing.T) {
	s, _, _ := setup(t)
	ctx := context.Background()
	if err := s.Use(ctx, 1, nil, nil, time.Second); !errors.Is(err, ErrNoLease) {
		t.Fatal(err)
	}
	w := begin(t, s, KindMCP)
	wctx := With(ctx, w)
	if err := s.Use(wctx, 1, []string{"p.a"}, nil, time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.o.Slots.OwnerAction(1, slots.ActionStop); err != nil {
		t.Fatal(err)
	}
	if err := s.Use(wctx, 1, []string{"p.a"}, nil, time.Second); !errors.Is(err, slots.ErrRevoked) {
		t.Fatal(err)
	}
	if s.Holds(w, "p.a") {
		t.Fatal("revoked lease kept")
	}
	if err := s.Use(wctx, 1, []string{"p.a"}, nil, time.Second); err != nil {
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
	if err := s.Acquire(context.Background(), w, disp(1, "p.a"), time.Second); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Millisecond)
	s.Sweep()
	if _, err := s.Get(w.ID, "token:a"); !errors.Is(err, ErrNotFound) {
		t.Fatal("idle work survived")
	}
	if err := s.Acquire(context.Background(), w, disp(1), time.Second); !errors.Is(err, ErrEnded) {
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
	if err := s.Acquire(context.Background(), w, Need{Keys: []string{"line:1"}, Display: 1, DisplaySet: true, Apps: []string{"p.a"}}, time.Second); err != nil {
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
			need := Need{Display: 1, DisplaySet: true, Apps: []string{"com.authenticator.example"}}
			if err := s.Acquire(ctx, run, need, time.Second); err != nil {
				t.Fatal(err)
			}
			if tc.atomic {
				if err := s.Atomic(rctx, true); err != nil {
					t.Fatal(err)
				}
			}
			mcp := begin(t, s, KindMCP)
			err := s.Acquire(ctx, mcp, Need{Display: 2, DisplaySet: true, Apps: []string{"com.authenticator.example"}}, 20*time.Millisecond)
			if _, ok := errors.AsType[*Queued](err); !ok {
				t.Fatalf("the higher work did not queue: %v", err)
			}
			err = s.Use(rctx, 1, []string{"com.authenticator.example"}, nil, time.Second)
			if tc.atomic != (err == nil) {
				t.Fatalf("use inside=%v: %v", tc.atomic, err)
			}
			if !tc.atomic {
				if !errors.Is(err, slots.ErrPreempted) {
					t.Fatal(err)
				}
				return
			}
			if err := s.Atomic(rctx, false); err != nil {
				t.Fatal(err)
			}
			if err := s.Use(rctx, 1, []string{"com.authenticator.example"}, nil, 20*time.Millisecond); !errors.Is(err, slots.ErrPreempted) {
				t.Fatalf("after the section: %v", err)
			}
		})
	}
	s, _, _ := setup(t)
	if err := s.Atomic(context.Background(), true); !errors.Is(err, ErrNoLease) {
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
	if err := s.Use(tctx, 1, nil, nil, time.Second); err != nil {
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
	if err := s.Acquire(context.Background(), w, disp(1, "p.a"), time.Second); err != nil {
		t.Fatal(err)
	}
	one, zero := 1, 0
	for _, tc := range []struct {
		name    string
		owner   string
		display *int
		want    bool
	}{
		{"held display", "owner:o", &one, true},
		{"any display", "owner:o", nil, true},
		{"other display", "owner:o", &zero, false},
		{"other owner", "token:x", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, n, ok := s.Holding(tc.owner, tc.display)
			if ok != tc.want || ok && (got != w || n != 1) {
				t.Fatal(ok, got, n)
			}
		})
	}
}

func TestProfileAppTargets(t *testing.T) {
	s, _, _ := setup(t)
	ctx := context.Background()
	w0, w10 := begin(t, s, KindChat), begin(t, s, KindChat)
	if err := s.Acquire(ctx, w0, disp(1, "com.example.app"), time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.Acquire(ctx, w10, disp(2, "com.example.app@10"), time.Second); err != nil {
		t.Fatal(err)
	}
	if !s.Holds(w0, "com.example.app") || s.Holds(w0, "com.example.app@10") {
		t.Fatal("w0 holds mismatch")
	}
	if !s.Holds(w10, "com.example.app@10") || s.Holds(w10, "com.example.app") {
		t.Fatal("w10 holds mismatch")
	}
	if s.UserOf(w0, "com.example.app") != 0 || s.UserOf(w10, "com.example.app@10") != 10 {
		t.Fatal("user mismatch")
	}
	if s.HolderOf("com.example.app") != w0.ID || s.HolderOf("com.example.app@10") != w10.ID {
		t.Fatal("holderOf mismatch")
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
			if err := s.Acquire(context.Background(), w, disp(0), time.Second); err != nil {
				t.Fatal(err)
			}
			other := begin(t, s, KindMCP)
			if err := s.Acquire(context.Background(), other, disp(1, "p.x"), time.Second); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			if tc.cancel {
				time.AfterFunc(20*time.Millisecond, cancel)
			} else {
				defer cancel()
			}
			if err := s.Extend(ctx, w, disp(0, "p.x"), 50*time.Millisecond); err == nil {
				t.Fatal("granted an app another work holds")
			}
			if n, ok := s.DisplayOf(w); !ok || n != 0 {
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
	if err := s.Acquire(context.Background(), w, disp(0), time.Second); err != nil {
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
	if err := s.Use(With(context.Background(), w), 0, nil, nil, time.Second); err != nil {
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

func TestPauseLetsOthersUseThePhone(t *testing.T) {
	s, _, _ := setup(t)
	ctx := t.Context()
	a, b := begin(t, s, KindRun), begin(t, s, KindRun)
	if _, ok := s.Pause(a); ok {
		t.Fatal("a work without the phone let go of it")
	}
	if err := s.Acquire(ctx, a, disp(0, "com.example.shop"), time.Second); err != nil {
		t.Fatal(err)
	}
	resume, ok := s.Pause(a)
	if !ok {
		t.Fatal("not paused")
	}
	if err := s.Acquire(ctx, b, disp(0, "com.example.shop"), time.Second); err != nil {
		t.Fatal("the phone is still held", err)
	}
	if err := resume(ctx, 50*time.Millisecond); err == nil {
		t.Fatal("two works hold one app")
	}
	s.Release(b)
	if err := resume(ctx, time.Second); err != nil {
		t.Fatal(err)
	}
	if d, ok := s.DisplayOf(a); !ok || d != 0 {
		t.Fatal(d, ok)
	}
}

type slowDisplays struct {
	noDisplays
	made chan struct{}
}

func (d slowDisplays) CreateDisplay(ctx context.Context, _ slots.Shape) (int, error) {
	select {
	case <-d.made:
		return 4, nil
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}

func TestADisplayThatIsBeingMadeIsNotAQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := slowDisplays{made: make(chan struct{})}
		m := slots.NewManager(d, time.Now)
		m.SetBudget(slots.DefaultProfile(0, 0))
		m.DisplaysPresent([]int{0})
		s := New(Options{Slots: m})
		w := begin(t, s, KindMCP)
		var q *Queued
		start := time.Now()
		if err := s.Acquire(t.Context(), w, Need{Own: true}, 0); !errors.As(err, &q) || q.Position != 0 || len(q.WaitingFor) != 1 || time.Since(start) < makeWait {
			t.Fatalf("a phone that takes long: %v %+v after %s", err, q, time.Since(start))
		}
		time.AfterFunc(time.Second, func() { close(d.made) })
		if err := s.Acquire(t.Context(), w, Need{Own: true}, 0); err != nil {
			t.Fatal("nobody was in front", err)
		}
		if n, ok := s.DisplayOf(w); !ok || n != 4 {
			t.Fatal(n, ok)
		}
		s.End(w)
	})
}

func TestAChainHearsOfItsPhoneAndItsEnd(t *testing.T) {
	m := slots.NewManager(noDisplays{}, time.Now)
	m.DisplaysPresent([]int{0, 1})
	var heard []string
	var s *Service
	s = New(Options{
		Slots: m, Now: time.Now,
		Granted: func(w *Work) {
			d, ok := s.DisplayOf(w)
			heard = append(heard, fmt.Sprint("granted ", w.Chain(), " ", d, ok))
		},
		Ending: func(w *Work) {
			_, held := s.DisplayOf(w)
			heard = append(heard, fmt.Sprint("ending ", w.Chain(), " held ", held, " in chain ", s.InChain(w.Chain())))
		},
	})
	live := begin(t, s, KindChat)
	if err := s.Acquire(t.Context(), live, disp(1), time.Second); err != nil {
		t.Fatal(err)
	}
	s.End(live)
	w := begin(t, s, KindTask)
	w.SetChain("task:a", "")
	if !s.InChain("task:a") || s.InChain("task:b") {
		t.Fatal("chains are mixed up")
	}
	if err := s.Acquire(t.Context(), w, disp(0), time.Second); err != nil {
		t.Fatal(err)
	}
	s.End(w)
	if want := []string{"granted task:a 0 true", "ending task:a held true in chain false"}; !slices.Equal(heard, want) {
		t.Fatalf("%q", heard)
	}
}

func TestARenewedWorkStaysInItsChain(t *testing.T) {
	s, _, _ := setup(t)
	w := begin(t, s, KindChat)
	w.SetChain("task:a", "")
	ctx := WithTurn(t.Context(), w)
	s.End(w)
	next, err := s.Renew(ctx)
	if err != nil || next.Chain() != "task:a" {
		t.Fatal(next, err)
	}
	s.End(next)
}
