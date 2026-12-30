package service

import (
	"context"
	"errors"
	"slices"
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

func TestTheTermForAnotherMachine(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	id, now := p.MainSelf()
	next, err := p.MainTerm(m.id)
	if err != nil || next.Number <= now.Number || !p.me().key.Proves(next) {
		t.Fatalf("%+v after %+v, %v", next, now, err)
	}
	if _, after := p.MainSelf(); after != now {
		t.Error("asking for it changed the term of this machine")
	}
	if _, err := p.MainTerm(id); !errors.Is(err, machines.ErrState) {
		t.Errorf("a term for itself: %v", err)
	}
	if _, err := p.MainAt(ctx, id); !errors.Is(err, machines.ErrMain) {
		t.Errorf("orders for itself: %v", err)
	}
	to, err := p.MainAt(ctx, m.id)
	if err != nil {
		t.Fatal(err)
	}
	if side, err := to.MainSide(ctx); err != nil || side != nil {
		t.Errorf("%+v %v", side, err)
	}
	if s, err := p.Taking(ctx); err != nil || s.State != "none" {
		t.Errorf("%+v %v", s, err)
	}
	if _, err := p.TakeOver(ctx, false, false); !errors.Is(err, machines.ErrWord) {
		t.Error(err)
	}
	if _, err := p.TakeOver(ctx, true, false); !errors.Is(err, machines.ErrNoWay) {
		t.Error(err)
	}
}

func against(t *testing.T, more ...func(*Options)) func(int64) []machines.ProblemCode {
	t.Helper()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock, more...)
	m := joined(t, n, p)
	return func(bytes int64) []machines.ProblemCode {
		t.Helper()
		list, err := p.MainTargets(ctx, bytes, false)
		if err != nil || len(list) != 1 || list[0].Machine != m.id || list[0].Pause == 0 {
			t.Fatalf("%+v %v", list, err)
		}
		out := []machines.ProblemCode{}
		for _, x := range list[0].Problems {
			if !x.Hard {
				t.Errorf("%+v", x)
			}
			out = append(out, x.Code)
		}
		return out
	}
}

func TestAServerThatDoesNotKnowItsImageIsNoMainMachine(t *testing.T) {
	t.Parallel()
	if got := against(t)(1); !slices.Contains(got, machines.ProblemMove) {
		t.Error(got)
	}
}

func TestWhatSpeaksAgainstAMainMachine(t *testing.T) {
	t.Parallel()
	codes := against(t, func(o *Options) { o.Digest = func(context.Context) (string, error) { return "", nil } })
	until(t, "a machine that fits", func() bool { return len(codes(1)) == 0 })
	if got := codes(1 << 50); !slices.Equal(got, []machines.ProblemCode{machines.ProblemDisk}) {
		t.Error(got)
	}
}

func TestTheAddressOfAnotherPanelHasThePortOfThatMachine(t *testing.T) {
	t.Parallel()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := newMachine(t, n)
	facts := fits
	facts.Port = 9090
	m.facts.Store(&facts)
	if _, err := m.join(p.code().Command); err != nil {
		t.Fatal(err)
	}
	m.run()
	want := "http://" + helperAt.Addr().String() + ":9090"
	until(t, "the address with that port", func() bool {
		list, err := p.MainTargets(t.Context(), 1, false)
		return err == nil && len(list) == 1 && list[0].Panel == want
	})
}

func TestAMachineThatJustJoinedIsWaitedForAndNotRefused(t *testing.T) {
	t.Parallel()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	p.appsOn.Store(true)
	m := newMachine(t, n)
	made := &late{Fake: &apptest.Fake{Fake: runtest.NewFake(time.Now)}}
	m.apps = made
	if _, err := m.join(p.code().Command); err != nil {
		t.Fatal(err)
	}
	m.run()
	fit := func() []machines.Problem {
		all, err := p.AppMachines(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(all, func(x machines.AppMachine) bool { return x.ID == m.id })
		room, err := p.AppsRoom(t.Context(), m.id)
		if i < 0 || err != nil {
			t.Fatal(all, err)
		}
		return machines.FitApp(all[i], 1<<30, room.Memory, room.Disk)
	}
	until(t, "a machine that gets ready", func() bool {
		got := fit()
		return len(got) == 1 && got[0].Code == machines.ProblemStarting && got[0].Hard
	})
	made.ready.Store(true)
	if err := p.AppsReady(t.Context(), m.id); err != nil {
		t.Fatal(err)
	}
	if got := fit(); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

// late is an engine for server apps that needs a while after it was asked for.
type late struct {
	*apptest.Fake
	ready atomic.Bool
}

func (l *late) Room(context.Context) (memory, disk int64) {
	if !l.ready.Load() {
		return 0, 0
	}
	return 4 << 30, 50 << 30
}

func TestTheOthersHearWhereTheNextMainMachineIs(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	told := func() wire.Addresses {
		f := p.farFor(m.id)
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.looked
	}
	next := &wire.Addresses{Panel: "http://10.0.0.2:8080", UDP: []string{"10.0.0.2:20001", mainAt.String()}}
	until(t, "the machine", func() bool { return told().Panel == p.panel.URL })
	p.MainNews(ctx, next)
	if got := told(); got.Panel != next.Panel || !slices.Equal(got.UDP, []string{mainAt.String(), "10.0.0.2:20001"}) {
		t.Errorf("%+v", got)
	}
	p.MainNews(ctx, nil)
	if got := told(); got.Panel != p.panel.URL || !slices.Equal(got.UDP, []string{mainAt.String()}) {
		t.Errorf("%+v", got)
	}
}

func TestNothingBeginsWhilePopcanMoves(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	if err := p.st.Q.PutSetting(ctx, db.PutSettingParams{Key: machines.Setting, Value: "true"}); err != nil {
		t.Fatal(err)
	}
	if err := p.st.Q.ServerJobCreate(ctx, db.ServerJobCreateParams{ID: "sjob_aaaaaaaaaaaaaaaa", Thing: machines.MainJobs, Kind: "main-move", Step: "warm", Data: "{}", Actor: "owner", StartedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.NewCode(ctx); !errors.Is(err, machines.ErrMainMoves) {
		t.Error("a machine would join:", err)
	}
	if _, err := p.Remove(ctx, m.id, false); !errors.Is(err, machines.ErrMainMoves) {
		t.Error("a machine would go:", err)
	}
}
