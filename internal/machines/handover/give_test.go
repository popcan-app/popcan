package handover

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/role"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

// other is the new server as the old one sees it.
type other struct {
	standing
	side  *wire.MainSide
	drops error
	began int
	// before is called with each order to begin.
	before func()
}

func (o *other) MainSide(context.Context) (*wire.MainSide, error) {
	if o.side == nil {
		return nil, devices.ErrUnavailable
	}
	return o.side, nil
}
func (o *other) MainDrop(context.Context, string) error { return o.drops }
func (o *other) MainBegin(context.Context, wire.MainBegins) error {
	o.before()
	o.began++
	return wire.ErrUnknown
}
func (*other) Close() error { return nil }

func TestTheRoleComesBackOnlyWhenTheOtherServerCannotBegin(t *testing.T) {
	t.Parallel()
	const job = "sjob_aaaaaaaaaaaaaaaa"
	waits := func(code string) *wire.MainSide {
		return &wire.MainSide{State: string(role.Waits), Job: job, Code: code}
	}
	for name, x := range map[string]struct {
		asked, late bool
		way         error
		o           other
		// code is empty for a server that goes on giving.
		code string
	}{
		"it never answered":                     {late: true, code: codeAway},
		"there was never a way to it":           {late: true, way: errors.New("no way"), code: codeAway},
		"it did not answer yet":                 {},
		"it was asked and says nothing":         {asked: true, late: true},
		"it was asked and there is no way":      {asked: true, late: true, way: errors.New("no way")},
		"it was asked and does not begin":       {asked: true, late: true, o: other{side: waits("")}, code: codeLate},
		"it refuses":                            {o: other{side: waits(codeData)}, code: codeData},
		"it does not promise":                   {late: true, o: other{side: waits(""), drops: devices.ErrState}},
		"it begins, whatever is written here":   {late: true, o: other{side: &wire.MainSide{State: string(role.Begun), Job: job}}},
		"it was asked and begins":               {asked: true, late: true, o: other{side: &wire.MainSide{State: string(role.Begun), Job: job}}},
		"it was asked and is of another job":    {asked: true, late: true, o: other{side: &wire.MainSide{State: string(role.Waits), Job: "sjob_bbbbbbbbbbbbbbbb"}}},
		"it answers and is asked for the first": {o: other{side: waits("")}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			key := machinetest.NewKey(t)
			own, err := newOwn()
			must(t, err)
			must(t, put(filepath.Join(dir, "main.key"), []byte(key.Open())))
			p := plan{Job: job, Own: own, Asked: x.asked, Data: Data{Was: home, To: attic, Address: "10.77.0.2", Term: key.Prove(5, home)}}
			must(t, writePlan(dir, p))
			must(t, role.Change(dir, role.Role{State: role.Frozen, Job: job}, false, time.Now()))
			must(t, role.Change(dir, role.Role{State: role.Given, Job: job, Term: key.Prove(6, attic), To: attic}, false, time.Now()))
			ctx, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer stop()
			o := &Old{Data: dir, Dir: dir, gives: time.Hour, pause: time.Millisecond, open: func(plan) (standing, error) { return &x.o, x.way }}
			if x.late {
				o.gives = time.Nanosecond
			}
			x.o.before = func() {
				if p, err := readPlan(dir); err != nil || !p.Asked {
					t.Error("asked before that was on the disk:", p.Asked, err)
				}
			}
			err = o.Give(ctx)
			r, rerr := role.Read(dir)
			must(t, rerr)
			p, rerr = readPlan(dir)
			must(t, rerr)
			if r.Orders() != (x.code != "") || p.Code != x.code || r.Orders() && err != nil {
				t.Errorf("%+v, code %q, %v", r, p.Code, err)
			}
			if x.late && x.o.began > 0 {
				t.Error("an order to begin after the deadline")
			}
			if term := (wire.Term{}); r.Orders() && (readNote(filepath.Join(dir, "term.json"), &term) != nil || term.Number <= 6) {
				t.Error("the term is not newer than the one that was given:", term.Number)
			}
		})
	}
}

func TestAServerThatWasNeverAskedIsWaitedForOnlyAShortWhile(t *testing.T) {
	t.Parallel()
	for asked, over := range map[bool]bool{false: true, true: false} {
		dir := t.TempDir()
		key := machinetest.NewKey(t)
		own, err := newOwn()
		must(t, err)
		must(t, put(filepath.Join(dir, "main.key"), []byte(key.Open())))
		must(t, writePlan(dir, plan{Own: own, Asked: asked, Data: Data{Was: home, To: attic, Address: "10.77.0.2", Term: key.Prove(5, home)}}))
		must(t, role.Change(dir, role.Role{State: role.Frozen}, false, time.Now()))
		must(t, role.Change(dir, role.Role{State: role.Given, Term: key.Prove(6, attic), To: attic}, false, time.Now()))
		ctx, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer stop()
		o := &Old{Data: dir, Dir: dir, gave: time.Now().Add(-AsksFor), pause: time.Millisecond, open: func(plan) (standing, error) { return &other{}, nil }}
		_ = o.Give(ctx)
		r, err := role.Read(dir)
		must(t, err)
		w := o.Waits()
		if r.Orders() != over || w == nil || w.Asked != asked || w.Back.IsZero() != asked || time.Since(w.Heard) < AsksFor {
			t.Errorf("asked %v: %+v %+v", asked, r, w)
		}
	}
}

func TestADeadlineNeverMakesTwoMainServers(t *testing.T) {
	t.Parallel()
	cuts(t, func(t *testing.T, w *world) {
		w.mu.Lock()
		w.gives = 5 * time.Millisecond
		w.mu.Unlock()
		var got string
		for range 30 {
			if got = w.moves(attic); got == "done " {
				break
			}
			if !slices.Contains([]string{"back away", "back late"}, got) && w.boss() == nil {
				t.Fatal(got, w.says())
			}
			w.mu.Lock()
			w.gives *= 2
			w.mu.Unlock()
		}
		if got != "done " {
			t.Fatal(got, w.says())
		}
		w.moved(home, attic)
	}, "asks", "give", "told", "begin")
}
