package fleet

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
	"github.com/popcan-app/popcan/internal/store/db"
)

// disk is what a power cut leaves of the rows a move writes: what was there at the last flush.
type disk struct {
	w    *world
	rows map[string][][]any
}

func (d *disk) flush() error {
	d.w.point("before flush")
	d.rows = map[string][][]any{}
	for _, table := range []string{"server_jobs", "ways_back", "devices"} {
		list, err := d.w.st.DB.Query("SELECT * FROM " + table)
		if err != nil {
			return err
		}
		cols, err := list.Columns()
		if err != nil {
			return err
		}
		for list.Next() {
			row, to := make([]any, len(cols)), make([]any, len(cols))
			for i := range row {
				to[i] = &row[i]
			}
			if err := list.Scan(to...); err != nil {
				return err
			}
			d.rows[table] = append(d.rows[table], row)
		}
		if err := errors.Join(list.Err(), list.Close()); err != nil {
			return err
		}
		if d.rows[table] == nil {
			d.rows[table] = [][]any{}
		}
	}
	d.w.point("after flush")
	return nil
}

func (d *disk) forget() {
	d.w.t.Helper()
	tx, err := d.w.st.DB.Begin()
	if err != nil {
		d.w.t.Fatal(err)
	}
	for table, rows := range d.rows {
		if _, err := tx.Exec("DELETE FROM " + table); err != nil {
			d.w.t.Fatal(err)
		}
		for _, row := range rows {
			if _, err := tx.Exec("INSERT INTO "+table+" VALUES (?"+strings.Repeat(", ?", len(row)-1)+")", row...); err != nil {
				d.w.t.Fatal(err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		d.w.t.Fatal(err)
	}
}

// powered begins one way of a move and answers what orders it, with everything of before on the disk.
func powered(t *testing.T, way string) (*world, *disk, func() error) {
	t.Helper()
	w := newWorld(t)
	order := func() error { _, err := w.m.Move(context.Background(), "m1"); return err }
	if way == "take" {
		w = reclaimed(t)
		order = func() error { _, err := w.m.Take(context.Background(), "m1"); return err }
	}
	if way == "across" || way == "across and back" {
		w.sides["m1"].arch = "arm64"
	}
	if way == "back" || way == "reclaim" || way == "across and back" {
		w.move("m1")
		ended(t, w.round(), "done", "")
		order = func() error { _, err := w.m.Back(context.Background()); return err }
	}
	if way == "reclaim" {
		if err := w.sides["m1"].Provider.Stop(t.Context(), PhoneID); err != nil {
			t.Fatal(err)
		}
		w.sides["m1"].away.Store(true)
	}
	d := &disk{w: w}
	if err := d.flush(); err != nil {
		t.Fatal(err)
	}
	w.m.flush = d.flush
	return w, d, order
}

// toTheEnd does the move, and brings the owner's word when it is asked for.
func (w *world) toTheEnd(order func() error) error {
	if order != nil {
		if err := order(); err != nil {
			return err
		}
	}
	for range 4 {
		if err := w.m.round(context.Background()); err != nil {
			return err
		}
		if j := w.last(); j.Status != "running" {
			return nil
		} else if j.Code == codeOff {
			if _, err := w.m.Off(context.Background()); err != nil {
				return err
			}
		}
	}
	return fmt.Errorf("the move does not end: %+v", w.last())
}

func TestAPowerCutAtAnyPointOfAMove(t *testing.T) {
	t.Parallel()
	for _, way := range []string{"there", "back", "reclaim", "take", "across", "across and back"} {
		w, _, order := powered(t, way)
		points := []string{}
		w.point = func(what string) { points = append(points, what) }
		if err := w.toTheEnd(order); err != nil {
			t.Fatal(err)
		}
		ended(t, w.last(), "done", "")
		w.point = func(string) {}
		if len(points) < 20 {
			t.Fatal(points)
		}
		for i, what := range points {
			for _, disk := range []string{"forgets", "keeps", "is slow"} {
				t.Run(fmt.Sprintf("%s/%d %s/%s", way, i, what, disk), func(t *testing.T) {
					t.Parallel()
					cutAt(t, way, disk, i)
				})
			}
		}
	}
}

func cutAt(t *testing.T, way, disk string, at int) {
	w, d, order := powered(t, way)
	twice := func() {
		if on := w.runs(); len(on) > 1 {
			t.Errorf("two phones run: %v", on)
		}
	}
	n, taken := 0, false
	w.point = func(string) {
		twice()
		if n++; n == at+1 {
			runtime.Goexit()
		}
	}
	over := make(chan struct{})
	go func() {
		defer close(over)
		err := order()
		if taken = err == nil; taken {
			_ = w.toTheEnd(nil)
		}
	}()
	<-over
	w.point = func(string) { twice() }
	if err := w.sides[""].Provider.Stop(t.Context(), PhoneID); err != nil && !errors.Is(err, devices.ErrNotFound) {
		t.Fatal(err)
	}
	if disk != "keeps" {
		d.forget()
	}
	if disk == "is slow" {
		for _, s := range w.sides {
			if err := s.EndTrial(t.Context(), PhoneID); err != nil && !errors.Is(err, devices.ErrNotFound) {
				t.Fatal(err)
			}
		}
	}
	w.boot()
	w.m.flush = d.flush
	w.f.resume(t.Context())
	twice()
	if j, _, err := w.m.running(t.Context()); err != nil {
		t.Fatal(err)
	} else if j.ID != "" {
		if err := w.toTheEnd(nil); err != nil {
			t.Fatal(err)
		}
	} else {
		w.m.began = time.Time{}
		w.round()
		w.f.resume(t.Context())
		twice()
		if taken && w.last().Status != "done" {
			t.Fatalf("an order that was answered is gone: %+v", w.last())
		}
	}
	place, _ := w.IDOf(t.Context(), w.at().Machine)
	if way == "reclaim" && place == "m1" {
		w.onlyRuns()
	} else {
		w.onlyRuns(place)
	}
	if j := w.last(); j.Status == "done" && place != j.To || j.Status == "failed" || j.Status == "back" {
		t.Fatalf("the phone is on %s after %+v", place, j)
	}
	for key, s := range w.sides {
		id, _ := w.IDOf(t.Context(), key)
		if _, err := s.Provider.DataID(t.Context(), PhoneID); err == nil && id != place && !slices.Contains(w.ways(), id) && way != "reclaim" && (way != "take" || taken) {
			t.Errorf("nobody knows of the phone on %s", id)
		}
	}
}

func TestNothingIsTouchedThatIsNotOnTheDisk(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	broken := errors.New("the disk does not answer")
	w.m.flush = func() error { return broken }
	if _, err := w.m.Move(t.Context(), "m1"); !errors.Is(err, broken) {
		t.Fatal(err)
	}
	if j := w.last(); j.Status == "running" {
		t.Fatalf("%+v", j)
	}
	fails := true
	w.m.flush = func() error {
		if fails {
			return broken
		}
		return nil
	}
	fails = false
	w.move("m1")
	for _, step := range []machines.PhoneStep{machines.StepPrepare, machines.StepStop, machines.StepTrial, machines.StepSwitch} {
		w.m.hook = func(s machines.PhoneStep, _ string) { fails = fails || s == step }
		if err := w.m.round(t.Context()); !errors.Is(err, broken) {
			t.Fatal(step, err)
		}
		switch _, err := w.sides["m1"].DataID(t.Context(), PhoneID); step {
		case machines.StepPrepare:
			if !errors.Is(err, devices.ErrNotFound) {
				t.Fatal("a phone was made:", err)
			}
			w.onlyRuns("main")
		case machines.StepStop:
			w.onlyRuns("main")
		case machines.StepTrial:
			w.onlyRuns()
		case machines.StepSwitch:
			w.onlyRuns("m1")
			if !w.sides["m1"].OnTrial(PhoneID) {
				t.Fatal("confirmed before the switch was on the disk")
			}
		}
		fails = false
	}
	w.m.hook = func(machines.PhoneStep, string) {}
	ended(t, w.round(), "done", "")
	w.onlyRuns("m1")
}

func (w *world) lose(machine string) {
	w.t.Helper()
	ctx := context.Background()
	q := w.st.Q
	_, err := q.MachineRemove(ctx, db.MachineRemoveParams{RemovedAt: 2, ID: machine})
	_, lerr := q.WaysBackLost(ctx, machine)
	_, ferr := q.PhoneFree(ctx)
	if err := errors.Join(err, lerr, ferr); err != nil {
		w.t.Fatal(err)
	}
	w.takes.Lock()
	defer w.takes.Unlock()
	w.taken = append(w.taken, machine)
}

func TestTheOldSideStaysWhenTheMachineOfThePhoneWasRemovedAMomentAgo(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.move("m1")
	ended(t, w.round(), "done", "")
	if err := w.f.WaitReady(t.Context(), 5*time.Second); err != nil {
		t.Fatal(err)
	}
	w.lose("m1")
	w.later.Store(int64(2 * moveKeeps))
	w.round()
	if _, err := w.sides[""].DataID(t.Context(), PhoneID); err != nil {
		t.Fatal("the only phone left is deleted:", err)
	}
}

func TestAPhoneWhoseMachineWasRemovedGoesBackOnlyWhenTheOwnerSaysSo(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.move("m1")
	ended(t, w.round(), "done", "")
	if err := w.sides["m1"].Provider.Stop(t.Context(), PhoneID); err != nil {
		t.Fatal(err)
	}
	w.lose("m1")
	if err := w.f.Start(t.Context()); !errors.Is(err, ErrKept) {
		t.Fatal("turned on:", err)
	}
	w.f.resume(t.Context())
	w.onlyRuns()
	if _, err := w.m.Move(t.Context(), "m2"); !errors.Is(err, machines.ErrKept) {
		t.Fatal(err)
	}
	w.later.Store(int64(2 * moveKeeps))
	w.round()
	s, err := w.m.State(t.Context())
	if err != nil || s.Back == nil || s.Back.Machine != "main" || !s.Back.Loses || s.Back.Until != 0 {
		t.Fatalf("%+v %v", s.Back, err)
	}
	if j, err := w.m.Back(t.Context()); err != nil || j.Kind != machines.PhoneReclaims {
		t.Fatal(j, err)
	}
	ended(t, w.round(), "done", "")
	w.onlyRuns("main")
	if w.at().Machine != "" || len(w.ways()) != 0 {
		t.Fatal(w.at(), w.ways())
	}
}

func TestANewPhoneComesAfterTheOldSideWasDeleted(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"lost", "deleted"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.move("m1")
			ended(t, w.round(), "done", "")
			old, err := w.sides[""].Provider.DataID(t.Context(), PhoneID)
			if err != nil {
				t.Fatal(err)
			}
			if how == "lost" {
				w.lose("m1")
			} else {
				if err := w.f.Remove(t.Context()); err != nil {
					t.Fatal(err)
				}
				if _, err := w.st.Q.PhonePlace(t.Context(), db.PhonePlaceParams{Machine: "", ID: PhoneID}); err != nil {
					t.Fatal(err)
				}
			}
			if err := w.f.Start(t.Context()); !errors.Is(err, ErrKept) {
				t.Fatal("an old side was started:", err)
			}
			if s, err := w.m.State(t.Context()); err != nil || (s.Back != nil) != (how == "lost") {
				t.Fatalf("%+v %v", s.Back, err)
			}
			if err := w.m.Discard(t.Context(), "main"); err != nil {
				t.Fatal(err)
			}
			if at, err := w.st.Q.GetDevice(t.Context(), PhoneID); err != nil || at.Machine != "" || at.DataID != "" {
				t.Fatalf("%+v %v", at, err)
			}
			if err := w.f.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			if now, err := w.sides[""].Provider.DataID(t.Context(), PhoneID); err != nil || now == old {
				t.Fatal(now, old, err)
			}
		})
	}
}

func TestCopiesBesideAnOldSideGoOnlyWithTheOwnersWord(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"in time", "undone"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			if err := w.f.Stop(t.Context()); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"Mine", updateSnapshotName} {
				if _, err := w.sides[""].CreateSnapshot(t.Context(), PhoneID, name, nil); err != nil {
					t.Fatal(err)
				}
			}
			w.move("m1")
			ended(t, w.round(), "done", "")
			if how == "undone" {
				w.carry.Fail("last", carry.ErrDiffers)
				if _, err := w.m.Back(t.Context()); err != nil {
					t.Fatal(err)
				}
				ended(t, w.round(), statusBack, codeDiffers)
			} else {
				w.later.Store(int64(2 * moveKeeps))
			}
			w.round()
			s, err := w.m.State(t.Context())
			if err != nil || len(s.Others) != 1 || s.Others[0].Copies != 1 || !s.Others[0].Known || (s.Back != nil) != (how == "in time") {
				t.Fatalf("%+v %v", s, err)
			}
			if err := w.m.Discard(t.Context(), "main"); err != nil {
				t.Fatal(err)
			}
			if _, err := w.sides[""].Provider.DataID(t.Context(), PhoneID); !errors.Is(err, devices.ErrNotFound) {
				t.Fatal(err)
			}
		})
	}
}

func TestTheOwnersFilesWaitForTheNextTry(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.sides["m1"].arch = "arm64"
	if err := w.f.WaitReady(t.Context(), 5*time.Second); err != nil {
		t.Fatal(err)
	}
	w.carry.Fail("warm", carry.ErrDiffers)
	w.move("m1")
	ended(t, w.round(), statusBack, codeDiffers)
	if w.swaps.cleared.Load() != 1 || w.swaps.kept.Load() != 1 {
		t.Fatal(w.swaps.cleared.Load(), w.swaps.kept.Load())
	}
	w.carry.Fail("warm", nil)
	w.move("m1")
	ended(t, w.round(), "done", "")
	if w.swaps.kept.Load() != 1 {
		t.Fatal("files stay after the move")
	}
}

func TestAWholeCopyStaysWhenTheSideThatGaveItDied(t *testing.T) {
	t.Parallel()
	for step, whole := range map[machines.PhoneStep]bool{machines.StepLast: false, machines.StepTrial: true} {
		t.Run(string(step), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.move("m1")
			ended(t, w.round(), "done", "")
			w.move("m2")
			w.m.hook = func(s machines.PhoneStep, _ string) {
				if s == step {
					w.sides["m1"].away.Store(true)
					if err := w.sides["m1"].Provider.Stop(context.Background(), PhoneID); err != nil {
						t.Error(err)
					}
				}
			}
			ended(t, w.round(), "running", codeAway)
			if _, err := w.m.Stop(t.Context()); err != nil {
				t.Fatal(err)
			}
			ended(t, w.round(), statusBack, codeStopped)
			w.round()
			if _, err := w.sides["m2"].Provider.DataID(t.Context(), PhoneID); err != nil {
				t.Fatal("the copy is gone:", err)
			}
			s, err := w.m.State(t.Context())
			if err != nil || s.Back == nil || (s.Back.Machine == "m2") != whole {
				t.Fatalf("%+v %v", s.Back, err)
			}
			if !whole {
				return
			}
			w.lose("m1")
			if j, err := w.m.Back(t.Context()); err != nil || j.Kind != machines.PhoneReclaims {
				t.Fatal(j, err)
			}
			ended(t, w.round(), "done", "")
			w.onlyRuns("m2")
		})
	}
}

func TestAMachineThatDiedRightAfterTheSwitchCanBeRemoved(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.move("m1")
	w.m.hook = func(s machines.PhoneStep, _ string) {
		if s == machines.StepConfirm {
			w.sides["m1"].away.Store(true)
			if err := w.sides["m1"].Provider.Stop(context.Background(), PhoneID); err != nil {
				t.Error(err)
			}
		}
	}
	ended(t, w.round(), "running", codeAway)
	w.lose("m1")
	ended(t, w.round(), "done", "")
	w.onlyRuns()
	if _, err := w.m.Back(t.Context()); err != nil {
		t.Fatal(err)
	}
	ended(t, w.round(), "done", "")
	w.onlyRuns("main")
}

func TestANewPhoneCanBeMadeWhenTheOldSideIsGoneByItself(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.move("m1")
	ended(t, w.round(), "done", "")
	w.lose("m1")
	if err := w.sides[""].Provider.Delete(t.Context(), PhoneID); err != nil {
		t.Fatal(err)
	}
	w.round()
	if at, err := w.st.Q.GetDevice(t.Context(), PhoneID); err != nil || at.Machine != "" || at.DataID != "" {
		t.Fatalf("%+v %v", at, err)
	}
}
