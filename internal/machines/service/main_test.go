package service

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/wire"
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

func TestWhatSpeaksAgainstAMainMachine(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	codes := func(bytes int64) []machines.ProblemCode {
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
	if got := codes(1); !slices.Contains(got, machines.ProblemMove) {
		t.Errorf("a server that does not know its image: %v", got)
	}
	p.o.Digest = func(context.Context) (string, error) { return "", nil }
	until(t, "a machine that fits", func() bool { return len(codes(1)) == 0 })
	if got := codes(1 << 50); !slices.Equal(got, []machines.ProblemCode{machines.ProblemDisk}) {
		t.Error(got)
	}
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
