package service

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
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
	if _, err := p.TakeOver(ctx, false); !errors.Is(err, machines.ErrWord) {
		t.Error(err)
	}
	if _, err := p.TakeOver(ctx, true); !errors.Is(err, machines.ErrNotBuilt) {
		t.Error(err)
	}
}
