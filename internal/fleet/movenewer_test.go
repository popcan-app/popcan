package fleet

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines"
)

// history keeps what was on the disk at every flush since the first.
type history struct {
	disk
	was []map[string][][]any
}

func (h *history) flush() error {
	err := h.disk.flush()
	h.was = append(h.was, h.rows)
	return err
}

func remembered(w *world) *history {
	h := &history{}
	h.w = w
	if err := h.flush(); err != nil {
		w.t.Fatal(err)
	}
	w.m.flush = h.flush
	return h
}

// back gives the server the database of flush i and starts it on that.
func (h *history) back(i int) {
	h.w.t.Helper()
	h.rows = h.was[i]
	h.forget()
	h.w.m.hook = func(machines.PhoneStep, string) {}
	h.w.boot()
	h.w.m.flush = h.disk.flush
}

func (w *world) settles() {
	w.t.Helper()
	for range 6 {
		w.f.resume(context.Background())
		w.round()
	}
	w.f.resume(context.Background())
	if j := w.last(); j.Status == "running" {
		w.t.Fatalf("the move does not end: %+v", j)
	}
}

// after moves the phone to each machine in turn, with the last move cut before stop, and answers where the newest data is,
// empty when both sides have the same.
func (w *world) after(h *history, to []string, stop machines.PhoneStep) string {
	w.t.Helper()
	from := "main"
	for i, machine := range to {
		last := i == len(to)-1
		if w.sides["m1"].arch != w.sides[""].arch {
			if err := w.f.WaitReady(context.Background(), 5*time.Second); err != nil {
				w.t.Fatal(err)
			}
		}
		w.move(machine)
		over := make(chan struct{})
		if last {
			w.m.hook = func(s machines.PhoneStep, _ string) {
				if s == stop {
					runtime.Goexit()
				}
			}
		}
		go func() {
			defer close(over)
			_ = w.m.round(context.Background())
		}()
		<-over
		if last && stop != "end" {
			steps := machines.PhoneMoveSteps[machines.PhoneMoves]
			switch i := slices.Index(steps, stop); {
			case stop == machines.StepConfirm:
				return ""
			case i <= slices.Index(steps, machines.StepSwitch):
				return from
			}
			return machine
		}
		ended(w.t, w.last(), "done", "")
		from = machine
	}
	return from
}

func (w *world) wholeAt(machine string) bool {
	key, _ := w.KeyOf(context.Background(), machine)
	has, err := w.sides[key].Provider.DataID(context.Background(), PhoneID)
	mark, merr := w.sides[key].Mark(context.Background(), PhoneID)
	return err == nil && merr == nil && has == w.data() && !mark.Half
}

// The database of the main server is one of any earlier moment while the world went on: one phone runs in the end, and the
// newest data is whole and is what runs.
func TestAnOlderDatabaseAtAnyPointOfAMove(t *testing.T) {
	t.Parallel()
	steps := append(slices.Clone(machines.PhoneMoveSteps[machines.PhoneMoves]), "end")
	for _, to := range [][]string{{"m1"}, {"m1", "main"}, {"m1", "m2"}} {
		for _, cross := range []bool{false, true} {
			stops := steps
			if len(to) > 1 {
				stops = []machines.PhoneStep{machines.StepLast, machines.StepConfirm, "end"}
			}
			for _, stop := range stops {
				if stop == machines.StepFit && !cross {
					continue
				}
				begin := func(t *testing.T) (*world, *history, string) {
					w := newWorld(t)
					if cross {
						w.sides["m1"].arch = "arm64"
					}
					h := remembered(w)
					return w, h, w.after(h, to, stop)
				}
				_, h, _ := begin(t)
				for i := range h.was {
					t.Run(fmt.Sprintf("%v/%v/%s/%d", to, cross, stop, i), func(t *testing.T) {
						t.Parallel()
						w, h, newest := begin(t)
						number := int64(0)
						if newest != "" {
							key, _ := w.KeyOf(t.Context(), newest)
							mark, _ := w.sides[key].Mark(t.Context(), PhoneID)
							number = mark.Number
						}
						h.back(i)
						// A job that is still the one of now goes on, and what is newest moves with it.
						goes := h.was[i]["server_jobs"] != nil && stop != "end" && w.last().ID != "" && i >= len(h.was)-3
						w.settles()
						if on := w.runs(); len(on) != 1 {
							t.Fatalf("the phone runs on %v, newest %s, %+v", on, newest, w.last())
						}
						check := func(when string) {
							t.Helper()
							on := w.runs()[0]
							if !w.wholeAt(on) {
								t.Fatal(when, "what runs is not whole:", on)
							}
							if newest == "" || goes || on == newest {
								return
							}
							if w.last().Status == "done" && w.last().To == on {
								return
							}
							key, _ := w.KeyOf(t.Context(), newest)
							mark, _ := w.sides[key].Mark(t.Context(), PhoneID)
							if !w.wholeAt(newest) || mark.Number < number {
								t.Fatalf("%s the newest data on %s is gone, %s runs, %+v", when, newest, on, w.last())
							}
							if number > 1 {
								t.Fatalf("%s an older phone runs on %s and not the one on %s, %+v", when, on, newest, w.last())
							}
						}
						check("at once")
						w.later.Store(int64(30 * 24 * time.Hour))
						if err := w.f.WaitReady(t.Context(), 5*time.Second); err != nil {
							t.Fatal(err)
						}
						w.round()
						w.round()
						check("after a month")
						if len(w.runs()) != 1 {
							t.Fatal(w.runs())
						}
					})
				}
			}
		}
	}
}

// used says that somebody used the phone at a machine that a move left behind, which this server does not know.
func (w *world) used(key string) {
	w.t.Helper()
	if err := w.sides[key].Used(w.t.Context(), PhoneID, 50); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) ready() {
	w.t.Helper()
	if err := w.f.WaitReady(w.t.Context(), 5*time.Second); err != nil {
		w.t.Fatal(err)
	}
}

func TestAnOldSideThatWasInUseSinceIsNeitherWrittenOverNorDeleted(t *testing.T) {
	t.Parallel()
	for what, order := range map[string]func(w *world) error{
		"move":    func(w *world) error { _, err := w.m.Move(t.Context(), "main"); return err },
		"go back": func(w *world) error { _, err := w.m.Back(t.Context()); return err },
		"a month": func(w *world) error {
			w.later.Store(int64(30 * 24 * time.Hour))
			w.round()
			w.round()
			return nil
		},
	} {
		w := newWorld(t)
		w.move("m1")
		ended(t, w.round(), "done", "")
		w.f.resumed.Store(true)
		w.ready()
		w.used("")
		calls := len(w.carry.Calls())
		if err := order(w); what != "a month" && !errors.Is(err, machines.ErrNewer) {
			t.Fatal(what, err)
		}
		w.round()
		w.onlyRuns("m1")
		s := w.state()
		if s.Back != nil || len(s.Others) != 1 || s.Others[0].Machine != "main" || !s.Others[0].Same || s.Others[0].Known {
			t.Fatalf("%s: %+v %+v", what, s.Back, s.Others)
		}
		if _, err := w.sides[""].DataID(t.Context(), PhoneID); err != nil || len(w.carry.Calls()) != calls {
			t.Fatal(what, err, w.carry.Calls()[calls:])
		}
		if _, err := w.m.Take(t.Context(), "main"); err != nil {
			t.Fatal(what, "the owner cannot use it:", err)
		}
		ended(t, w.round(), "done", "")
		w.onlyRuns("main")
	}
}

func TestAMoveTakesANumberAboveThatOfAMachineWithoutAPhone(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	g := &numbers{world: w, held: 40}
	w.m.o.Ground = g
	w.move("m1")
	for range 4 {
		if w.round().Status == "done" {
			break
		}
	}
	ended(t, w.last(), "done", "")
	w.onlyRuns("m1")
	if at := w.at(); at.Placement <= 40 {
		t.Fatal(at)
	}
}

func TestASecondOrderDuringAMoveSaysThatOneRuns(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.move("m1")
	if _, err := w.sides["m1"].Create(t.Context(), devices.Spec{ID: PhoneID, Name: "Phone", Kind: devices.Phone, SidecarToken: "pcs_0123456789abcdef0123456789abcdef", DataID: w.data()}); err != nil {
		t.Fatal(err)
	}
	w.sides["m1"].Begin(PhoneID, w.last().ID)
	for _, to := range []string{"m1", "m2"} {
		if _, err := w.m.Move(t.Context(), to); !errors.Is(err, machines.ErrMoving) {
			t.Fatal(to, err)
		}
	}
}

func TestTheOwnersWordComesBeforeTheNextStep(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.move("m1")
	w.m.said = true
	if j := w.round(); j.Step != machines.StepCheck || len(w.carry.Calls()) > 0 {
		t.Fatalf("%+v %v", j, w.carry.Calls())
	}
	w.m.said = false
	ended(t, w.round(), "done", "")
}

func TestAMoveThatKeepsThePhoneOffIsTriedAgainSoon(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if p := w.m.pause(); p != moveAgain {
		t.Fatal(p)
	}
	if err := w.m.hold(); err != nil {
		t.Fatal(err)
	}
	if p := w.m.pause(); p > 5*time.Second {
		t.Fatal("the phone is off for", p, "more")
	}
}

// timed is a machine that notes the most one try of asking may take while its phone is on trial.
type timed struct {
	*side
	most *atomic.Int64
}

func (s timed) Get(ctx context.Context, id string) (devices.Device, error) {
	if s.OnTrial(id) {
		left := time.Hour
		if at, ok := ctx.Deadline(); ok {
			left = time.Until(at)
		}
		s.most.Store(max(s.most.Load(), int64(left)))
	}
	return s.side.Get(ctx, id)
}

type timing struct {
	*world
	most atomic.Int64
}

func (g *timing) PhoneAt(ctx context.Context, key string, n int64) (devices.Provider, func() error, error) {
	p, free, err := g.world.PhoneAt(ctx, key, n)
	if err == nil && key == "m1" {
		p = timed{side: g.sides[key], most: &g.most}
	}
	return p, free, err
}

func TestOneTryOfAskingAPhoneOnTrialIsShort(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.m.up = time.Minute
	g := &timing{world: w}
	w.m.o.Ground = g
	w.move("m1")
	ended(t, w.round(), "done", "")
	if most := time.Duration(g.most.Load()); most == 0 || most > 5*time.Second {
		t.Fatal(most)
	}
}

func TestANewerPhoneOnAMachineThatIsNotUpYetIsWaitedForAtTheStart(t *testing.T) {
	t.Parallel()
	for _, undone := range []bool{false, true} {
		for _, at := range []string{"m1", "m2"} {
			w := newWorld(t)
			w.move("m1")
			w.m.hook = func(s machines.PhoneStep, _ string) {
				if s == machines.StepWarm {
					runtime.Goexit()
				}
			}
			over := make(chan struct{})
			go func() {
				defer close(over)
				_ = w.m.round(context.Background())
			}()
			<-over
			if undone {
				j, d, err := w.m.running(t.Context())
				d.Back = codeLine
				if err := errors.Join(err, w.m.note(t.Context(), j.ID, machines.StepWarm, d)); err != nil {
					t.Fatal(err)
				}
			}
			far := w.sides[at]
			_, err := far.Create(t.Context(), devices.Spec{ID: PhoneID, Name: "Phone", Kind: devices.Phone, SidecarToken: "pcs_0123456789abcdef0123456789abcdef", DataID: w.data()})
			if at == "m1" && errors.Is(err, devices.ErrExists) {
				err = nil
			}
			if err := errors.Join(err, far.Used(t.Context(), PhoneID, 50), far.Provider.Start(t.Context(), PhoneID), w.sides[""].Provider.Stop(t.Context(), PhoneID)); err != nil {
				t.Fatal(err)
			}
			far.away.Store(true)
			w.boot()
			w.round()
			w.f.resume(t.Context())
			w.onlyRuns(at)
			far.away.Store(false)
			w.settles()
			w.onlyRuns(at)
			ended(t, w.last(), statusFailed, codeNewer)
		}
	}
}

// TestAnOldDatabaseAsksBeforeAnOlderPhoneStarts has a database of before the move while the machine with the newer phone is
// silent for good.
func TestAnOldDatabaseAsksBeforeAnOlderPhoneStarts(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := newWorld(t)
	h := remembered(w)
	last := h.after(w)
	w.sides["m1"].away.Store(true)
	h.back(0)
	w.m.o.Highest = func(data string) int64 {
		if data != w.data() {
			t.Errorf("asked for %q", data)
		}
		return last
	}
	w.round()
	if s := w.state(); len(s.Asks) != 0 {
		t.Fatal("the owner is asked before the machine had its time:", s.Asks)
	}
	w.m.began = time.Time{}
	w.round()
	w.f.resume(ctx)
	if s := w.state(); !slices.Equal(s.Asks, []string{"m1"}) {
		t.Fatal(s.Asks)
	}
	if d, err := w.sides[""].Provider.Get(ctx, PhoneID); err == nil && d.State == devices.Running {
		t.Fatal("the older phone runs unasked")
	}
	if _, err := w.m.Off(ctx); err != nil {
		t.Fatal(err)
	}
	w.round()
	w.f.resume(ctx)
	if d, err := w.sides[""].Provider.Get(ctx, PhoneID); err != nil || d.State != devices.Running {
		t.Fatalf("%+v %v", d, err)
	}
	if s := w.state(); len(s.Asks) != 0 || w.at().Placement <= last {
		t.Errorf("%v %+v", s.Asks, w.at())
	}
}

func TestAnOldDatabaseFindsTheNewerPhoneOnceItsMachineAnswers(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	h := remembered(w)
	last := h.after(w)
	w.sides["m1"].away.Store(true)
	h.back(0)
	w.m.o.Highest = func(string) int64 { return last }
	w.m.began = time.Time{}
	w.round()
	w.sides["m1"].away.Store(false)
	w.round()
	w.f.resume(t.Context())
	w.onlyRuns("m1")
	if s := w.state(); len(s.Asks) != 0 {
		t.Error(s.Asks)
	}
}

// after moves the phone to m1 and answers its number there.
func (h *history) after(w *world) int64 {
	w.t.Helper()
	w.after(h, []string{"m1"}, "end")
	return w.at().Placement
}
