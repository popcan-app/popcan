package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/apptest"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/store/db"
)

func orders(all []string) [][]string {
	if len(all) == 0 {
		return [][]string{nil}
	}
	var out [][]string
	for i, x := range all {
		for _, rest := range orders(slices.Concat(all[:i], all[i+1:])) {
			out = append(out, append([]string{x}, rest...))
		}
	}
	return out
}

// TestOlderDataRunsOnlyByItsName has a server that has not come with an older side of an app, copies that are still read, the
// button for all apps, the answer for this one and a restart, in every order. After each the clock and the queue get a turn.
func TestOlderDataRunsOnlyByItsName(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	_ = m.end()
	left := clock.Now().Add(-time.Hour).Unix()
	source := p.backup()
	edit(t, source, func(q *db.Queries) error {
		return errors.Join(rowOf(ctx, q, "notes", "", 2), q.WayBackPut(ctx, db.WayBackPutParams{Job: "job_notes", Thing: "app:notes", Kind: "move", Machine: m.id, Placement: 1, LeftAt: left, DeleteAt: 1 << 40}))
	})
	p.dark.Store(true)
	for _, tc := range []struct {
		name   string
		copied int64
		answer string
	}{
		{"an older copy", left - 60, ""},
		{"a newer copy", left + 60, ""},
		{"an older copy the owner takes", left - 60, "copy"},
		{"an older side the owner takes", left - 60, "side"},
	} {
		events := []string{"heard", "known", "button", "restart"}
		if tc.answer != "" {
			events = append(events, "answer")
		}
		for _, order := range orders(events) {
			t.Run(tc.name+"/"+strings.Join(order, ","), func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				if err := os.CopyFS(dir, os.DirFS(source)); err != nil {
					t.Fatal(err)
				}
				w := &settling{t: t, n: machinetest.NewNet(1), clock: clock, dir: dir, copied: tc.copied, left: left, helper: m.id, line: p.line.Load()}
				w.start()
				defer w.stop()
				if _, err := w.q.TakeOver(ctx, true, false); err != nil {
					t.Fatal(err)
				}
				w.turn()
				for _, e := range order {
					w.happens(e, tc.answer)
					w.turn()
				}
				w.turn()
				wants := 1
				if tc.copied < left && !w.named {
					wants = 0
				}
				if w.brought != wants {
					t.Errorf("the copy came back %d times instead of %d", w.brought, wants)
				}
				if told := slices.Contains(w.said, "An app waits for your choice"); told && tc.copied > left || !told && tc.copied < left && tc.answer == "" {
					t.Errorf("the owner heard of a choice: %v", told)
				}
			})
		}
	}
}

// settling is a server that took over while it learns what there is.
type settling struct {
	t                   *testing.T
	n                   *machinetest.Net
	clock               *machinetest.Clock
	q                   *popcan
	dir, helper         string
	copied, left        int64
	known, named, sided bool
	brought             int
	said                []string
	// line is one tunnel for all: with the race detector each costs seconds, and nobody comes through it here.
	line *line
}

func (w *settling) stop() {
	w.q.line.Store(nil)
	_ = w.q.Close()
}

func (w *settling) start() {
	w.q = built(w.t, w.n, thirdAt, w.dir, w.clock, func(o *Options) {
		o.HTTP, o.Bind = nil, w.n.Bind(thirdAt)
		o.CopyOf = func(context.Context, string) (string, int64, error) {
			if w.known {
				return "has", w.copied, nil
			}
			return "looks", 0, nil
		}
		o.CopiesRead = func(context.Context, string) (bool, error) { return w.known, nil }
		o.Bring = func(context.Context, string, bool) (string, string, error) {
			if !w.known {
				return bringWaits, "", nil
			}
			w.comes("the queue")
			return bringBack, "", nil
		}
		o.Tell = func(_ context.Context, title, _ string) { w.said = append(w.said, title) }
	})
	me, err := w.q.load(w.t.Context())
	if err != nil {
		w.t.Fatal(err)
	}
	w.q.mu.Lock()
	w.q.self = me
	w.q.mu.Unlock()
	w.q.line.Store(w.line)
}

func (w *settling) comes(by string) {
	w.brought++
	if w.copied < w.left && !w.named {
		w.t.Errorf("%s put the older copy back, and nobody chose it", by)
	}
	if w.sided {
		w.t.Errorf("%s put the copy back over what the owner chose", by)
	}
	if _, err := w.q.st.DB.ExecContext(w.t.Context(), "UPDATE server_apps SET placement = 3 WHERE id = 'notes'"); err != nil {
		w.t.Fatal(err)
	}
}

func (w *settling) happens(e, answer string) {
	w.t.Helper()
	ctx := w.t.Context()
	var err error
	switch e {
	case "heard":
		err = w.q.change(func(t *taking) {
			t.Compared[w.helper] = []finding{{Kind: kindApp, ID: "notes", Fate: fateOlder, Placement: 1, Is: "x", At: w.left}}
			t.Obeys[w.helper] = true
		})
	case "known":
		w.known = true
	case "button":
		_, err = w.q.BringApps(ctx)
	case "restart":
		w.stop()
		w.start()
	case "answer":
		if answer == "copy" {
			w.named = true
			_, err = w.q.AnswerFinding(ctx, w.q.me().id, kindApp, "notes", true)
			break
		}
		if t, _ := w.q.took(); t.Compared[w.helper] == nil {
			return
		}
		w.sided = true
		err = w.q.keepAnswer(kept{w.helper, kindApp, "notes", true})
	}
	if err != nil {
		w.t.Fatal(fmt.Errorf("%s: %w", e, err))
	}
}

// turn is what the minute brings: the queue of the button, and the clock that puts back whatever nothing speaks against.
func (w *settling) turn() {
	ctx := w.t.Context()
	w.q.bringNext(ctx)
	for w.q.bringing.Load() {
		time.Sleep(time.Millisecond)
	}
	w.q.tellChoices(ctx)
	for w.q.telling.Load() {
		time.Sleep(time.Millisecond)
	}
	row, err := w.q.st.Q.ServerAppGet(ctx, "notes")
	if err != nil {
		w.t.Fatal(err)
	}
	if w.known && row.Placement == 2 && !w.q.Held(ctx, kindApp, "notes") && !w.q.Brings("notes") {
		w.comes("the clock")
	}
}

// TestTheWordForTheOtherSideIsNoneForTheCopy has the owner choose the copy, then the newer side, which goes with its machine.
func TestTheWordForTheOtherSideIsNoneForTheCopy(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	_ = m.end()
	p.dark.Store(true)
	dir := p.backup()
	edit(t, dir, func(q *db.Queries) error { return rowOf(ctx, q, "notes", "", 2) })
	left := clock.Now().Add(-time.Hour).Unix()
	q := built(t, n, otherAt, dir, clock, func(o *Options) {
		o.CopyOf = func(context.Context, string) (string, int64, error) { return "has", left - 60, nil }
		o.Missing = func(context.Context, string, string, bool) error { return ErrSettles }
	})
	t.Cleanup(func() { _ = q.Close() })
	if _, err := q.TakeOver(ctx, true, false); err != nil {
		t.Fatal(err)
	}
	if err := q.change(func(t *taking) {
		t.Compared[m.id] = []finding{{Kind: kindApp, ID: "notes", Fate: fateOlder, Placement: 1, Is: "x", At: left}}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.AnswerFinding(ctx, q.me().id, kindApp, "notes", true); err != nil {
		t.Fatal(err)
	}
	if q.Held(ctx, kindApp, "notes") {
		t.Error("the copy the owner chose may not come")
	}
	if err := errors.Join(q.keepAnswer(kept{m.id, kindApp, "notes", true}), q.dropAnswer(kindApp, "notes")); err != nil {
		t.Fatal(err)
	}
	if !q.Held(ctx, kindApp, "notes") {
		t.Error("the older copy comes after the owner chose the newer side")
	}
	if err := q.takeOut(ctx, m.id); err != nil {
		t.Fatal(err)
	}
	if _, err := q.AnswerFinding(ctx, m.id, kindApp, "notes", true); !errors.Is(err, machines.ErrNotFound) {
		t.Error(err)
	}
	if s, _ := q.took(); s.Missing[kindApp+":notes"] != "" {
		t.Error("the word for the side was taken for the copy")
	}
}

// TestAnOlderSideCountsOnceTheServerOfTheAppIsGivenUp has an app that moved from one helper to another one, which is lost too.
func TestAnOlderSideCountsOnceTheServerOfTheAppIsGivenUp(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m, other := joined(t, n, p), joined(t, n, p)
	_, _ = m.end(), other.end()
	p.dark.Store(true)
	left := clock.Now().Add(-time.Hour).Unix()
	dir := p.backup()
	edit(t, dir, func(q *db.Queries) error {
		return errors.Join(rowOf(ctx, q, "notes", other.id, 2), q.WayBackPut(ctx, db.WayBackPutParams{Job: "job_notes", Thing: "app:notes", Kind: "move", Machine: m.id, Placement: 1, LeftAt: left, DeleteAt: 1 << 40}))
	})
	q := built(t, n, otherAt, dir, clock, func(o *Options) {
		o.CopyOf = func(context.Context, string) (string, int64, error) { return "has", left - 60, nil }
	})
	t.Cleanup(func() { _ = q.Close() })
	if _, err := q.TakeOver(ctx, true, false); err != nil {
		t.Fatal(err)
	}
	if err := q.change(func(t *taking) {
		t.Compared[m.id] = t.compare(m.id, wire.Held{Apps: []wire.HeldApp{{App: "notes", Placement: 1, Plan: "x"}}}, "")
	}); err != nil {
		t.Fatal(err)
	}
	if f := thingOf(q.taken(), m.id, "notes"); f.ID != "" {
		t.Errorf("the owner is asked about an app that lives: %+v", f)
	}
	if _, err := q.AnswerFinding(ctx, m.id, kindApp, "notes", true); !errors.Is(err, machines.ErrNotFound) {
		t.Error(err)
	}
	if err := q.takeOut(ctx, other.id); err != nil {
		t.Fatal(err)
	}
	if f := thingOf(q.taken(), m.id, "notes"); f.Fate != fateOlder || !q.Held(ctx, kindApp, "notes") {
		t.Errorf("the older copy may come in silence: %+v", f)
	}
}

func TestTheOwnersAnswerIsKeptWhileAJobWorksOnTheApp(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	_ = m.end()
	p.dark.Store(true)
	dir := p.backup()
	edit(t, dir, func(q *db.Queries) error { return rowOf(ctx, q, "notes", "", 2) })
	busy, asked := true, 0
	q := built(t, n, otherAt, dir, clock, func(o *Options) {
		o.Missing = func(context.Context, string, string, bool) error {
			if busy {
				return ErrSettles
			}
			asked++
			return nil
		}
	})
	t.Cleanup(func() { _ = q.Close() })
	if _, err := q.TakeOver(ctx, true, false); err != nil {
		t.Fatal(err)
	}
	me := q.me().id
	s, err := q.AnswerFinding(ctx, me, kindApp, "notes", true)
	if err != nil || thingOf(s, me, "notes").Answer != answerTake {
		t.Fatalf("%+v %v", s, err)
	}
	pass := func() {
		q.carryOut(ctx)
		for q.keeping.Load() {
			time.Sleep(time.Millisecond)
		}
	}
	pass()
	if asked != 0 {
		t.Fatal("it was done while a job worked on the app")
	}
	busy = false
	pass()
	pass()
	if asked != 1 {
		t.Errorf("the answer was carried out %d times", asked)
	}
	if _, err := q.AnswerFinding(ctx, me, kindApp, "nothing", true); !errors.Is(err, machines.ErrNotFound) {
		t.Error(err)
	}
}

// TestTheOlderSideIsTakenOnceTheJobIsOver gives the answer while the copy is on its way back.
func TestTheOlderSideIsTakenOnceTheJobIsOver(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := newMachine(t, n)
	apps := &apptest.Fake{Fake: runtest.NewFake(time.Now), Memory: 1 << 30, Disk: 2 << 30}
	m.apps = apps
	if _, err := m.join(p.code().Command); err != nil {
		t.Fatal(err)
	}
	putApp(t, apps, runtest.Bench{Image: testImage}.Plan("notes", "1"), 1)
	if err := apps.Stop(ctx, "notes", 1); err != nil {
		t.Fatal(err)
	}
	left := clock.Now().Add(-time.Hour).Unix()
	dir := p.backup()
	edit(t, dir, func(q *db.Queries) error {
		return errors.Join(rowOf(ctx, q, "notes", "", 2), q.WayBackPut(ctx, db.WayBackPutParams{Job: "job_notes", Thing: "app:notes", Kind: "move", Machine: m.id, Placement: 1, LeftAt: left, DeleteAt: 1 << 40}))
	})
	p.dark.Store(true)
	var busy atomic.Bool
	var adopted atomic.Int32
	busy.Store(true)
	q := begin(t, n, otherAt, dir, clock, func(o *Options) {
		o.CopyOf = func(context.Context, string) (string, int64, error) { return "has", left - 60, nil }
		o.Adopt = func(_ context.Context, a Adoption) error {
			if busy.Load() {
				return ErrSettles
			}
			adopted.Add(1)
			return nil
		}
	})
	if _, err := q.TakeOver(ctx, true, false); err != nil {
		t.Fatal(err)
	}
	m.goesTo(q)
	until(t, "the machine obeys", func() bool { return q.taken().State == "taken" })
	if !q.Held(ctx, kindApp, "notes") {
		t.Error("the older copy may come in silence")
	}
	s, err := q.AnswerFinding(ctx, m.id, kindApp, "notes", true)
	if err != nil || thingOf(s, m.id, "notes").Answer != answerTake || !q.Held(ctx, kindApp, "notes") {
		t.Fatalf("%+v %v", s, err)
	}
	if f := thingOf(s, q.me().id, "notes"); f.Code != "" {
		t.Errorf("the page still wants a choice: %+v", f)
	}
	busy.Store(false)
	until(t, "the answer is carried out", func() bool { return adopted.Load() == 1 && !q.Held(ctx, kindApp, "notes") })
	if s := q.taken(); thingOf(s, m.id, "notes").Answer != answerTake || thingOf(s, q.me().id, "notes").ID != "" {
		t.Errorf("%+v", s.Things)
	}
}

// TestThePageSaysAtOnceWhatAnAppWaitsFor has an app that is behind another one in the queue, with an older side elsewhere.
func TestThePageSaysAtOnceWhatAnAppWaitsFor(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	_ = m.end()
	p.dark.Store(true)
	dir := p.backup()
	edit(t, dir, func(q *db.Queries) error {
		return errors.Join(rowOf(ctx, q, "films", "", 2), rowOf(ctx, q, "notes", "", 2))
	})
	left := clock.Now().Add(-time.Hour).Unix()
	read, said := false, []string{}
	q := built(t, n, otherAt, dir, clock, func(o *Options) {
		o.CopyOf = func(context.Context, string) (string, int64, error) { return "has", left - 60, nil }
		o.CopiesRead = func(context.Context, string) (bool, error) { return read, nil }
		o.Bring = func(_ context.Context, app string, _ bool) (string, string, error) {
			if app == "notes" {
				t.Error("the older copy comes, and nobody chose it")
			}
			return bringComes, "", nil
		}
		o.Tell = func(_ context.Context, title, _ string) { said = append(said, title) }
	})
	t.Cleanup(func() { _ = q.Close() })
	if _, err := q.TakeOver(ctx, true, false); err != nil {
		t.Fatal(err)
	}
	if err := q.change(func(t *taking) {
		t.Compared[m.id] = []finding{{Kind: kindApp, ID: "notes", Fate: fateOlder, Placement: 1, Is: "x", At: left}}
		t.Obeys[m.id] = true
	}); err != nil {
		t.Fatal(err)
	}
	me := q.me().id
	if f := thingOf(q.taken(), me, "notes"); f.Back != "" || f.Code != codeReads {
		t.Errorf("before the order: %+v", f)
	}
	if _, err := q.BringApps(ctx); err != nil {
		t.Fatal(err)
	}
	q.bringNext(ctx)
	for q.bringing.Load() {
		time.Sleep(time.Millisecond)
	}
	s := q.taken()
	if f := thingOf(s, me, "notes"); f.Back != bringWaits || f.Code != codeReads {
		t.Errorf("while the copies are read: %+v", f)
	}
	if f := thingOf(s, me, "films"); f.Back != bringComes || f.Code != "" {
		t.Errorf("%+v", f)
	}
	read = true
	q.tellChoices(ctx)
	for q.telling.Load() {
		time.Sleep(time.Millisecond)
	}
	if f := thingOf(q.taken(), me, "notes"); f.Back != "" || f.Code != codeAsks || !slices.Equal(said, []string{"An app waits for your choice"}) {
		t.Errorf("once both ages are known: %+v %v", f, said)
	}
	if !q.Held(ctx, kindApp, "notes") {
		t.Error("the older copy may come in silence")
	}
}
