package fleet

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/phonefit"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
)

// mute is a machine that says nothing until its caller stops waiting.
type mute struct {
	devices.Provider
	asked atomic.Int32
	began chan struct{}
}

func (m *mute) hangs(ctx context.Context) error {
	m.asked.Add(1)
	select {
	case m.began <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return ctx.Err()
}

func (m *mute) Stop(ctx context.Context, _ string) error { return m.hangs(ctx) }
func (m *mute) Get(ctx context.Context, _ string) (devices.Device, error) {
	return devices.Device{}, m.hangs(ctx)
}

func (m *mute) DataID(ctx context.Context, _ string) (string, error) { return "", m.hangs(ctx) }

type mutes struct {
	*world
	at  string
	p   *mute
	now atomic.Bool
}

func (m *mutes) PhoneAt(ctx context.Context, key string, n int64) (devices.Provider, func() error, error) {
	if key == m.at && m.now.Load() {
		return m.p, func() error { return nil }, nil
	}
	return m.world.PhoneAt(ctx, key, n)
}

func (w *world) muted(at string) *mutes {
	m := &mutes{world: w, at: at, p: &mute{began: make(chan struct{}, 1)}}
	w.m.o.Ground = m
	return m
}

func TestTheOwnersWordEndsTheQuestionAndThePhoneStartsAtOnce(t *testing.T) {
	t.Parallel()
	for _, way := range []string{"trial", "reclaim"} {
		t.Run(way, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			g := w.muted("m1")
			if way == "trial" {
				w.sides["m1"].PublishImage(fake.DefaultImage, "sha256:sick", false)
				w.m.up = 50 * time.Millisecond
				w.move("m1")
				w.m.hook = func(s machines.PhoneStep, _ string) {
					if s == machines.StepTrial {
						w.sides["m1"].away.Store(true)
					}
				}
				ended(t, w.round(), "running", codeAway)
				if _, err := w.m.Stop(t.Context()); err != nil {
					t.Fatal(err)
				}
				ended(t, w.round(), "running", codeOff)
			} else {
				w.move("m1")
				ended(t, w.round(), "done", "")
				if err := w.sides["m1"].Provider.Stop(t.Context(), PhoneID); err != nil {
					t.Fatal(err)
				}
				w.sides["m1"].away.Store(true)
				if _, err := w.m.Back(t.Context()); err != nil {
					t.Fatal(err)
				}
				ended(t, w.round(), "running", codeOff)
			}
			g.now.Store(true)
			over := make(chan error, 1)
			go func() { over <- w.m.round(context.Background()) }()
			<-g.p.began
			began := time.Now()
			if _, err := w.m.Off(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := <-over; err != nil {
				t.Fatal(err)
			}
			if took := time.Since(began); took > offAsk/2 {
				t.Fatal("the word waited for the machine that is off:", took)
			}
			w.round()
			w.onlyRuns("main")
			if took := time.Since(began); took > offAsk+3*time.Second {
				t.Fatal("the phone came back after", took)
			}
			if n := g.p.asked.Load(); n < 2 {
				t.Fatal("a machine that is off was asked", n, "times")
			}
		})
	}
}

func TestAMachineThatAnswersIsNotOffWhateverTheOwnerSays(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.m.up = 50 * time.Millisecond
	w.sides["m1"].PublishImage(fake.DefaultImage, "sha256:sick", false)
	w.move("m1")
	w.m.hook = func(s machines.PhoneStep, _ string) {
		if s == machines.StepTrial {
			w.sides["m1"].away.Store(true)
		}
	}
	w.round()
	if _, err := w.m.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	ended(t, w.round(), "running", codeOff)
	if _, err := w.m.Off(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.sides["m1"].away.Store(false)
	w.sides["m1"].refuses.Store(true)
	ended(t, w.round(), "running", codeOff)
	w.sides["m1"].refuses.Store(false)
	ended(t, w.round(), statusBack, codeStopped)
	w.onlyRuns("main")
}

// slowStop answers at once and needs longer than the question to stop its phone.
type slowStop struct{ devices.Provider }

func (s slowStop) Stop(ctx context.Context, id string) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(offAsk + time.Second):
		return s.Provider.Stop(ctx, id)
	}
}

type slowStops struct{ *world }

func (s slowStops) PhoneAt(ctx context.Context, key string, n int64) (devices.Provider, func() error, error) {
	p, free, err := s.world.PhoneAt(ctx, key, n)
	if key == "m1" {
		p = slowStop{p}
	}
	return p, free, err
}

func TestAPhoneThatStopsSlowlyIsNotTakenForOff(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.m.up = 50 * time.Millisecond
	w.move("m1")
	w.m.hook = func(s machines.PhoneStep, _ string) {
		if s == machines.StepTrial {
			w.sides["m1"].away.Store(true)
		}
	}
	w.round()
	if _, err := w.m.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	ended(t, w.round(), "running", codeOff)
	if _, err := w.m.Off(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.sides["m1"].away.Store(false)
	if err := w.sides["m1"].Provider.Start(t.Context(), PhoneID); err != nil {
		t.Fatal(err)
	}
	w.m.o.Ground = slowStops{w}
	ended(t, w.round(), statusBack, codeStopped)
	w.onlyRuns("main")
}

func TestATrialThatIsOverIsNotWaitedFor(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.m.up = time.Minute
	w.move("m1")
	w.point = func(what string) {
		if what == "m1 after trial" {
			_ = w.sides["m1"].EndTrial(context.Background(), PhoneID)
		}
	}
	began := time.Now()
	ended(t, w.round(), statusBack, string(machines.StepTrial))
	if took := time.Since(began); took > 10*time.Second {
		t.Fatal("a phone that is off was waited for:", took)
	}
	w.onlyRuns("main")
}

func reclaimed(t *testing.T) *world {
	t.Helper()
	w := newWorld(t)
	w.move("m1")
	ended(t, w.round(), "done", "")
	if err := w.sides["m1"].Provider.Stop(t.Context(), PhoneID); err != nil {
		t.Fatal(err)
	}
	w.sides["m1"].away.Store(true)
	if _, err := w.m.Take(t.Context(), "m1"); !errors.Is(err, machines.ErrNoWay) && !errors.Is(err, wire.ErrAway) {
		t.Fatal(err)
	}
	if _, err := w.m.Back(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.round()
	if _, err := w.m.Off(t.Context()); err != nil {
		t.Fatal(err)
	}
	ended(t, w.round(), "done", "")
	w.sides["m1"].away.Store(false)
	w.m.hushes.Wait()
	w.round()
	return w
}

func TestTheOwnerTakesTheStateThatWasLeftElsewhere(t *testing.T) {
	t.Parallel()
	w := reclaimed(t)
	if _, err := w.m.Take(t.Context(), "m2"); !errors.Is(err, machines.ErrNoWay) {
		t.Fatal("nothing lies there:", err)
	}
	calls := len(w.carry.Calls())
	j, err := w.m.Take(t.Context(), "m1")
	if err != nil || j.Kind != machines.PhoneTakes {
		t.Fatal(j, err)
	}
	ended(t, w.round(), "done", "")
	w.onlyRuns("m1")
	if w.at().Machine != "m1" || !slices.Equal(w.ways(), []string{"main"}) || w.sides["m1"].OnTrial(PhoneID) {
		t.Fatal(w.at(), w.ways())
	}
	if slices.Contains(w.carry.Calls()[calls:], "warm") || slices.Contains(w.carry.Calls()[calls:], "last") {
		t.Fatal("something was copied:", w.carry.Calls()[calls:])
	}
	for _, to := range []string{"main", "m1"} {
		if _, err := w.m.Back(t.Context()); err != nil {
			t.Fatal(err)
		}
		ended(t, w.round(), "done", "")
		w.onlyRuns(to)
	}
}

func TestAStateThatDoesNotStartIsLeftAsItWas(t *testing.T) {
	t.Parallel()
	w := reclaimed(t)
	w.m.up = 50 * time.Millisecond
	w.carry.Fail("end", errors.New("no containers of a copy are there"))
	if _, err := w.m.Take(t.Context(), "m1"); err != nil {
		t.Fatal(err)
	}
	w.point = func(what string) {
		if what == "m1 after trial" {
			_ = w.sides["m1"].EndTrial(context.Background(), PhoneID)
		}
	}
	ended(t, w.round(), statusBack, string(machines.StepStart))
	w.onlyRuns("main")
	if _, err := w.sides["m1"].DataID(t.Context(), PhoneID); err != nil || len(w.ways()) != 0 {
		t.Fatal("the state nobody else has is gone:", err, w.ways())
	}
	w.point = func(string) {}
	if _, err := w.m.Take(t.Context(), "m1"); err != nil {
		t.Fatal(err)
	}
	ended(t, w.round(), "done", "")
	w.onlyRuns("m1")
}

func TestFilesOfTheOldSideAreTakenBeforeTheyAreWrittenOver(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.sides["m1"].arch = "arm64"
	signer := []string{"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"}
	app := func(pkg string, code int64, fate phonefit.Fate) phonefit.App {
		return phonefit.App{Package: pkg, Code: code, Signers: signer, ABIs: []string{"x86_64"}, Fate: fate}
	}
	says := func(on string, apps ...phonefit.App) {
		w.sides[on].OnFit(func(phonefit.Job) (phonefit.Report, error) { return phonefit.Report{Apps: apps}, nil })
	}
	w.move("m1")
	ended(t, w.round(), "done", "")
	says("m1", app("org.mine", 3, phonefit.Off), app("org.newer", 5, phonefit.Off), app("org.owner", 1, phonefit.Off))
	says("", app("org.mine", 3, phonefit.Runs), app("org.newer", 4, phonefit.Runs), app("org.owner", 1, phonefit.Runs))
	w.swaps.files = map[string]machines.PhoneApp{"org.owner": {Fate: machines.AppFile}}
	if err := w.f.WaitReady(t.Context(), 5*time.Second); err != nil {
		t.Fatal(err)
	}
	apps, err := w.m.Apps(t.Context(), "main")
	if err != nil || len(apps) != 3 || apps[0].Fate != machines.AppKept || apps[1].Fate != machines.AppOff || apps[2].Fate != machines.AppFile {
		t.Fatalf("%+v %v", apps, err)
	}
	saved := ""
	w.carry.During = func(call string) {
		if call != "open" || saved != "" {
			return
		}
		saved = "copied first"
		for _, j := range w.sides[""].Fits() {
			if j.Save && j.Arch == "amd64" && slices.Equal(j.Kept, []string{"org.mine"}) {
				saved = "in time"
			}
		}
	}
	before := len(w.sides[""].Fits())
	if _, err := w.m.Back(t.Context()); err != nil {
		t.Fatal(err)
	}
	ended(t, w.round(), "done", "")
	fits := w.sides[""].Fits()[before:]
	last := fits[len(fits)-1]
	if saved != "in time" || last.Save || last.Look || !slices.Equal(last.Kept, []string{"org.mine"}) || len(last.Swaps) != 1 || last.Swaps[0].Package != "org.owner" {
		t.Fatalf("%s: %+v", saved, fits)
	}
}

func TestATargetSaysWhatAMoveCosts(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.move("m1")
	ended(t, w.round(), "done", "")
	w.sides["m2"].arch = "arm64"
	if err := w.f.WaitReady(t.Context(), 5*time.Second); err != nil {
		t.Fatal(err)
	}
	s, err := w.m.State(t.Context())
	if err != nil || s.Targets[0].Seconds != 0 || s.Targets[0].Pause != 0 {
		t.Fatalf("a line that was never measured: %+v %v", s.Targets, err)
	}
	w.m.o.LineSpeed = func(_ context.Context, from, to string) int64 {
		if from != "m1" || to == "m1" {
			t.Errorf("from %q to %q", from, to)
		}
		return 8 << 10
	}
	s, err = w.m.State(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	home, other := s.Targets[0], s.Targets[2]
	if home.Bytes == 0 || home.Seconds != max(1, home.Bytes>>10) || home.Pause < moveRests || other.Pause != home.Pause+moveFits {
		t.Fatalf("%+v", s.Targets)
	}
	if !home.Way || s.Targets[1].Way || other.Way {
		t.Fatalf("which one has the way back: %+v", s.Targets)
	}
}

func TestADiskThatFailsIsNoLineThatIsCut(t *testing.T) {
	t.Parallel()
	for _, call := range []string{"warm", "last", "compare"} {
		w := newWorld(t)
		w.carry.Fail(call, carry.ErrBroken)
		w.move("m1")
		ended(t, w.round(), statusBack, codeBroken)
		w.onlyRuns("main")
	}
}

type unread struct{ devices.Provider }

func (unread) ListSnapshots(context.Context, string) ([]devices.Snapshot, error) {
	return nil, devices.ErrUnavailable
}

type unreads struct{ *world }

func (u unreads) PhoneAt(ctx context.Context, key string, n int64) (devices.Provider, func() error, error) {
	p, free, err := u.world.PhoneAt(ctx, key, n)
	return unread{p}, free, err
}

func TestCopiesNobodyCanCountAreNotNone(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.move("m1")
	ended(t, w.round(), "done", "")
	w.m.o.Ground = unreads{w}
	w.later.Store(int64(2 * moveKeeps))
	w.round()
	s, err := w.m.State(t.Context())
	if err != nil || len(s.Others) != 1 || s.Others[0].Copies != -1 {
		t.Fatalf("%+v %v", s.Others, err)
	}
	if _, err := w.sides[""].DataID(t.Context(), PhoneID); err != nil {
		t.Fatal("deleted with copies nobody could count:", err)
	}
}

func TestAClockThatJumpsAWeekTakesNoWayBack(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.m.dueAfter = 80 * time.Millisecond
	w.move("m1")
	ended(t, w.round(), "done", "")
	if err := w.f.WaitReady(t.Context(), 5*time.Second); err != nil {
		t.Fatal(err)
	}
	there := func() bool {
		w.round()
		_, err := w.sides[""].DataID(t.Context(), PhoneID)
		return err == nil
	}
	for range 2 {
		w.later.Store(int64(moveKeeps + time.Hour))
		if !there() {
			t.Fatal("a wrong clock deleted the old side")
		}
		w.later.Store(0)
		time.Sleep(2 * w.m.dueAfter)
		if !there() {
			t.Fatal("not over any more")
		}
	}
	w.later.Store(int64(moveKeeps + time.Hour))
	there()
	time.Sleep(2 * w.m.dueAfter)
	if there() {
		t.Fatal("it stays for ever")
	}
}

func TestAClockThatIsSetBackDoesNotKeepThePhoneOff(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.carry.Fail("last", carry.ErrFailed)
	w.move("m1")
	ended(t, w.round(), "running", codeLine)
	w.later.Store(int64(-7 * 24 * time.Hour))
	ended(t, w.round(), "running", codeLine)
	w.later.Store(int64(-7*24*time.Hour + 2*moveLast + time.Minute))
	ended(t, w.round(), statusBack, codeLine)
	w.onlyRuns("main")
}

// slowLook answers what it saw before the stop only after it.
type slowLook struct {
	devices.Full
	hold    atomic.Bool
	looks   chan struct{}
	release chan struct{}
}

func (s *slowLook) Get(ctx context.Context, id string) (devices.Device, error) {
	if s.hold.CompareAndSwap(true, false) {
		d, err := s.Full.Get(ctx, id)
		d.State = devices.Starting
		close(s.looks)
		<-s.release
		return d, err
	}
	return s.Full.Get(ctx, id)
}

func TestNothingStartsAfterAStop(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	if err := e.m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	for _, how := range []string{"get", "refresh"} {
		s := &slowLook{Full: devices.Fill(e.p), looks: make(chan struct{}), release: make(chan struct{})}
		s.hold.Store(true)
		e.m.p = s
		got := make(chan devices.State, 1)
		go func() {
			if how == "refresh" {
				e.m.refresh(ctx, PhoneID)
				got <- ""
				return
			}
			d, _ := e.m.Get(ctx)
			got <- d.State
		}()
		<-s.looks
		if err := e.m.stop(ctx); err != nil {
			t.Fatal(err)
		}
		if d, err := e.m.last(ctx); err != nil || d.State == devices.Starting || d.State == devices.Running {
			t.Fatalf("right after the stop: %+v %v", d.State, err)
		}
		close(s.release)
		if state := <-got; state == devices.Starting {
			t.Fatal("a look from before the stop says that it starts")
		}
		if d, err := e.m.last(ctx); err != nil || d.State == devices.Starting {
			t.Fatalf("%s: %+v %v", how, d.State, err)
		}
	}
}
