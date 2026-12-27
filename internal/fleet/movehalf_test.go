package fleet

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
	"github.com/popcan-app/popcan/internal/store/db"
)

// marks does to the data what the engine does before the first byte of a copy.
type marks struct{ *world }

func (m marks) Open(ctx context.Context, j carry.Job) (carry.Carrying, error) {
	c, err := m.carry.Open(ctx, j)
	if err == nil {
		m.sides[j.To.Machine].Begin(PhoneID, j.ID)
	}
	return c, err
}

func (m marks) End(ctx context.Context, j carry.Job) error { return m.carry.End(ctx, j) }

// putBack is Popcan with a database from before the move.
func (w *world) putBack() {
	w.t.Helper()
	if _, err := w.st.DB.ExecContext(w.t.Context(), "DELETE FROM server_jobs"); err != nil {
		w.t.Fatal(err)
	}
	w.boot()
}

func (w *world) state() machines.PhoneMoveState {
	w.t.Helper()
	s, err := w.m.State(w.t.Context())
	if err != nil {
		w.t.Fatal(err)
	}
	return s
}

func TestHalfACopyIsNoPhone(t *testing.T) {
	t.Parallel()
	for _, step := range []string{"warm", "last", "compare"} {
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.carry.Fail(step, carry.ErrFailed)
			w.move("m1")
			ended(t, w.round(), "running", codeLine)
			w.putBack()
			w.round()
			s := w.state()
			if len(s.Others) != 1 || !s.Others[0].Half || s.Others[0].Same || s.Others[0].Known || s.Back != nil {
				t.Fatalf("%+v %+v", s.Others, s.Back)
			}
			if _, err := w.m.Take(t.Context(), "m1"); !errors.Is(err, devices.ErrUnfinished) {
				t.Fatal("half a copy is taken:", err)
			}
			if _, err := w.m.Move(t.Context(), "m1"); !errors.Is(err, devices.ErrUnfinished) {
				t.Fatal(err)
			}
			if err := w.sides["m1"].Provider.Start(t.Context(), PhoneID); !errors.Is(err, devices.ErrUnfinished) {
				t.Fatal("a phone starts on half a copy:", err)
			}
			if err := w.m.Discard(t.Context(), "m1"); err != nil {
				t.Fatal(err)
			}
			w.carry.Fail(step, nil)
			w.move("m1")
			ended(t, w.round(), "done", "")
			w.onlyRuns("m1")
		})
	}
}

func TestAnOldSideThatIsHalfWrittenOverIsNoWayBack(t *testing.T) {
	t.Parallel()
	for _, mine := range []bool{true, false} {
		w := newWorld(t)
		w.move("m1")
		ended(t, w.round(), "done", "")
		job := "sjob_of_a_time_that_was_forgotten"
		if mine {
			w.carry.Fail("last", carry.ErrDiffers)
			w.move("main")
			ended(t, w.round(), statusBack, codeDiffers)
			w.carry.Fail("last", nil)
			job = w.last().ID
			if _, err := w.sides[""].Create(t.Context(), devices.Spec{ID: PhoneID, Name: "Phone", Kind: devices.Phone, SidecarToken: "pcs_0123456789abcdef0123456789abcdef", DataID: w.data()}); err != nil && !errors.Is(err, devices.ErrExists) {
				t.Fatal(err)
			}
			if err := w.st.Q.WayBackPut(t.Context(), db.WayBackPutParams{Job: "sjob_left", Thing: MoveThing, Kind: "move", Placement: w.at().Placement, DeleteAt: 1 << 40}); err != nil {
				t.Fatal(err)
			}
		}
		w.sides[""].Begin(PhoneID, job)
		w.f.resumed.Store(true)
		if err := w.f.WaitReady(t.Context(), 5*time.Second); err != nil {
			t.Fatal(err)
		}
		w.round()
		w.round()
		s := w.state()
		_, err := w.sides[""].DataID(t.Context(), PhoneID)
		if s.Back != nil || errors.Is(err, devices.ErrNotFound) != mine {
			t.Fatalf("%v: %+v %+v %v", mine, s.Back, s.Others, err)
		}
		if !mine && (len(s.Others) != 1 || !s.Others[0].Half || s.Others[0].Known) {
			t.Fatalf("%+v", s.Others)
		}
		w.onlyRuns("m1")
	}
}

func (w *world) data() string {
	w.t.Helper()
	r, err := w.st.Q.GetDevice(w.t.Context(), PhoneID)
	if err != nil {
		w.t.Fatal(err)
	}
	return r.DataID
}

// A server that was put back can take a half copy for the phone in use while the whole one is the way back.
func TestAHalfPhoneInUseIsNotCopiedOverTheWholeOne(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.move("m1")
	ended(t, w.round(), "done", "")
	if err := w.f.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.sides["m1"].Begin(PhoneID, "sjob_of_a_time_that_was_forgotten")
	w.later.Store(int64(30 * 24 * time.Hour))
	w.round()
	w.round()
	if has, err := w.sides[""].DataID(t.Context(), PhoneID); err != nil || has == "" {
		t.Fatal("the last whole phone was deleted:", err)
	}
	if _, err := w.m.Move(t.Context(), "main"); !errors.Is(err, devices.ErrUnfinished) {
		t.Fatal(err)
	}
	if _, err := w.m.write(t.Context(), machines.PhoneMoves, ""); err != nil {
		t.Fatal(err)
	}
	ended(t, w.round(), statusFailed, codeUnfinished)
	if len(w.ways()) != 1 {
		t.Fatal("no way back is left")
	}
	if j, err := w.m.Back(t.Context()); err != nil || j.Kind != machines.PhoneTakes {
		t.Fatal(j.Kind, err)
	}
	ended(t, w.round(), "done", "")
	if w.at().Machine != "" {
		t.Fatal(w.at())
	}
}

func TestALostPhoneDoesNotComeBackAsHalfACopy(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.move("m1")
	ended(t, w.round(), "done", "")
	w.sides[""].Begin(PhoneID, "sjob_of_a_time_that_was_forgotten")
	w.sides["m1"].away.Store(true)
	if _, err := w.m.Back(t.Context()); err != nil {
		t.Fatal(err)
	}
	ended(t, w.round(), "running", codeOff)
	if _, err := w.m.Off(t.Context()); err != nil {
		t.Fatal(err)
	}
	ended(t, w.round(), statusFailed, codeUnfinished)
	w.onlyRuns("m1")
}

func TestACopyForAnotherProcessorIsHalfUntilItFits(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.sides["m1"].arch = "arm64"
	half := false
	w.m.hook = func(s machines.PhoneStep, _ string) {
		if s == machines.StepFit {
			half, _ = unfinished(context.Background(), w.sides["m1"])
		}
	}
	w.move("m1")
	ended(t, w.round(), "done", "")
	if !half {
		t.Fatal("whole before its apps fit")
	}
	w.onlyRuns("m1")
}

// tried is a move whose other side went silent with the phone on, and waits for the owner's word.
func tried(t *testing.T) *world {
	t.Helper()
	w := newWorld(t)
	w.m.up, w.m.each = 50*time.Millisecond, 5*time.Millisecond
	w.point = func(what string) {
		if what == "m1 after trial" {
			w.sides["m1"].away.Store(true)
		}
	}
	w.move("m1")
	ended(t, w.round(), "running", codeOff)
	w.onlyRuns("m1")
	return w
}

func TestAMachineThatComesBackRightAfterTheWordIsAskedFirst(t *testing.T) {
	t.Parallel()
	w := tried(t)
	both := false
	w.point = func(what string) {
		if what == " before start" && slices.Contains(w.runs(), "m1") {
			both = true
		}
	}
	if _, err := w.m.Off(t.Context()); err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(100*time.Millisecond, func() { w.sides["m1"].away.Store(false) })
	ended(t, w.round(), statusBack, string(machines.StepTrial))
	if both {
		t.Fatal("two phones ran")
	}
	w.onlyRuns("main")
}

func TestAMachineThatWasNotOffIsStoppedWithinTheFirstMinute(t *testing.T) {
	t.Parallel()
	w := tried(t)
	if _, err := w.m.Off(t.Context()); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	ended(t, w.round(), statusBack, string(machines.StepTrial))
	if took := time.Since(began); took > offNow+3*time.Second {
		t.Fatal("the phone waited for a machine that is off:", took)
	}
	w.onlyRuns("main", "m1")
	w.sides["m1"].away.Store(false)
	w.m.hushes.Wait()
	w.onlyRuns("main")
}

func TestAMachineThatWasNotOffStopsTheStartOfTheOldSide(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.m.each = 5 * time.Millisecond
	w.move("m1")
	ended(t, w.round(), "done", "")
	w.sides["m1"].away.Store(true)
	if _, err := w.m.Back(t.Context()); err != nil {
		t.Fatal(err)
	}
	ended(t, w.round(), "running", codeOff)
	if _, err := w.m.Off(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.point = func(what string) {
		if what == " after trial" {
			w.sides["m1"].away.Store(false)
			time.Sleep(200 * time.Millisecond)
		}
	}
	ended(t, w.round(), statusBack, codeReturned)
	w.onlyRuns("m1")
	if w.at().Machine != "m1" {
		t.Fatal(w.at())
	}
}

func TestASilentTrialAsksForTheWordSoon(t *testing.T) {
	t.Parallel()
	for _, back := range []bool{false, true} {
		w := newWorld(t)
		w.m.up, w.m.silence, w.m.each = time.Minute, 20*time.Millisecond, 5*time.Millisecond
		w.point = func(what string) {
			if what == "m1 after trial" {
				w.sides["m1"].away.Store(true)
			}
		}
		w.move("m1")
		over := make(chan error, 1)
		go func() { over <- w.m.round(context.Background()) }()
		for until := time.Now().Add(10 * time.Second); w.last().Code != codeOff; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(until) {
				t.Fatalf("the owner is not asked: %+v", w.last())
			}
		}
		if back {
			w.sides["m1"].away.Store(false)
			if err := <-over; err != nil {
				t.Fatal(err)
			}
			ended(t, w.last(), "done", "")
			w.onlyRuns("m1")
			continue
		}
		if _, err := w.m.Off(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := <-over; err != nil {
			t.Fatal(err)
		}
		ended(t, w.round(), statusBack, string(machines.StepTrial))
		w.sides["m1"].away.Store(false)
		w.m.hushes.Wait()
		w.onlyRuns("main")
	}
}

// numbered is a machine that knows the number of the phone and refuses lower ones.
type numbered struct {
	*side
	n    int64
	held *int64
}

func (x numbered) Facts(context.Context) (wire.Facts, error) {
	return wire.Facts{Placed: *x.held}, nil
}

func (x numbered) order(exact bool) error {
	if x.n < *x.held || exact && x.n != *x.held {
		return wire.ErrPlacement
	}
	*x.held = x.n
	return nil
}

func (x numbered) Stop(ctx context.Context, id string) error {
	if err := x.order(false); err != nil {
		return err
	}
	return x.side.Stop(ctx, id)
}

func (x numbered) Delete(ctx context.Context, id string) error {
	if err := x.order(true); err != nil {
		return err
	}
	return x.side.Delete(ctx, id)
}

func (x numbered) DropCarry(ctx context.Context, id string) error {
	if err := x.order(false); err != nil {
		return err
	}
	return x.side.DropCarry(ctx, id)
}

type numbers struct {
	*world
	held int64
}

func (g *numbers) PhoneAt(ctx context.Context, key string, n int64) (devices.Provider, func() error, error) {
	p, free, err := g.world.PhoneAt(ctx, key, n)
	if err == nil && key == "m1" {
		p = numbered{side: g.sides[key], n: n, held: &g.held}
	}
	return p, free, err
}

func TestAMachineWithAHigherNumberStillDeletesAndEndsItsCopy(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.carry.Fail("warm", carry.ErrFailed)
	w.move("m1")
	w.round()
	w.putBack()
	g := &numbers{world: w, held: 40}
	w.m.o.Ground = g
	w.round()
	w.round()
	if n := w.sides["m1"].Drops(); n != 1 {
		t.Fatal("containers of a copy nobody knows were ended", n, "times")
	}
	if n := w.sides[""].Drops(); n != 1 {
		t.Fatal("beside the phone in use:", n)
	}
	if err := w.m.Discard(t.Context(), "m1"); err != nil {
		t.Fatal(err)
	}
	if n, err := w.st.Q.PhonePlacementNext(t.Context(), PhoneID); err != nil || n <= g.held || g.held <= 40 {
		t.Fatal("a number is given twice:", n, g.held, err)
	}
}

func TestTheListFollowsTheMoveAtOnce(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.move("m1")
	<-w.m.wake
	ended(t, w.round(), "done", "")
	select {
	case <-w.m.wake:
	default:
		t.Fatal("nobody looks before a minute is over")
	}
	w.m.others = []machines.PhoneOther{{Machine: "m1", Same: true}, {Machine: "main", Same: true, Known: true}}
	if s := w.state(); len(s.Others) != 1 || s.Others[0].Machine != "main" {
		t.Fatalf("%+v", s.Others)
	}
	w.m.Look()
	if len(w.m.wake) != 1 {
		t.Fatal("a machine that came back wakes nobody")
	}
}

func TestTheLastCopySaysHowFastTheNextOneIs(t *testing.T) {
	t.Parallel()
	job := func(d moveData) db.ServerJob { return db.ServerJob{Data: d.encode()} }
	whole := moveData{To: carry.Slot{Machine: "m1"}, Warmed: 100 << 20, All: 100 << 20, WarmFor: 50_000}
	based, small, cut := whole, whole, whole
	based.Based, small.Warmed, small.All, cut.All = true, 1<<20, 1<<20, 1<<30
	for name, c := range map[string]struct {
		d    moveData
		want int64
	}{"a whole one": {whole, 2 << 20}, "over old data": {based, 0}, "too small": {small, 0}, "one that was cut": {cut, 0}} {
		for _, way := range [][2]string{{"", "m1"}, {"m1", ""}} {
			if got := copiedAt([]db.ServerJob{job(c.d)}, way[0], way[1]); got != c.want {
				t.Errorf("%s: %d", name, got)
			}
		}
	}
	if copiedAt([]db.ServerJob{job(whole)}, "", "m2") != 0 {
		t.Error("the speed of another machine")
	}

	w := newWorld(t)
	w.sides[""].SetDataUsage(PhoneID, 1<<30)
	w.move("m1")
	w.round()
	w.move("m2")
	if err := w.f.WaitReady(t.Context(), 5*time.Second); err != nil {
		t.Fatal(err)
	}
	w.m.o.LineSpeed = func(context.Context, string, string) int64 { return 8 << 10 }
	j, err := w.st.Q.ServerJobLast(t.Context(), MoveThing)
	if err != nil {
		t.Fatal(err)
	}
	d := whole
	d.From, d.To = carry.Slot{Machine: "m1"}, carry.Slot{Machine: "m2"}
	if _, err := w.st.Q.ServerJobStep(t.Context(), db.ServerJobStepParams{Step: "warm", Data: d.encode(), ID: j.ID}); err != nil {
		t.Fatal(err)
	}
	s := w.state()
	if home, there := s.Targets[0], s.Targets[2]; home.Seconds != max(1, home.Bytes>>10) || there.Seconds != max(1, there.Bytes/(2<<20)) {
		t.Fatalf("%+v", s.Targets)
	} else if home.Pause != moveRests+home.Bytes/50>>10 {
		t.Fatalf("the phone is said to be off for %d s", home.Pause)
	}
}
