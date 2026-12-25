package fleet

import (
	"context"
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
)

type torn struct {
	*fake.Provider
	fails int
}

func (p *torn) RestoreSnapshot(ctx context.Context, id, snap string) error {
	if p.fails > 0 {
		p.fails--
		return devices.ErrUnavailable
	}
	return p.Provider.RestoreSnapshot(ctx, id, snap)
}

func tornPhone(t *testing.T, fails int) (*env, *torn, string, *[]error) {
	t.Helper()
	e := newEnv(t)
	p := &torn{Provider: e.p, fails: fails}
	e.m.p = p
	var ends []error
	e.m.restored = func(_ context.Context, _ string, err error) { ends = append(ends, err) }
	ctx := t.Context()
	if err := e.m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	var snap devices.Snapshot
	if err := e.m.Paused(ctx, WorkCopy, func() (err error) {
		snap, err = e.m.CreateSnapshot(ctx, "Mine")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return e, p, snap.ID, &ends
}

func (e *env) off(t *testing.T) {
	t.Helper()
	if d, err := e.p.Get(t.Context(), PhoneID); err != nil || d.State == devices.Running {
		t.Fatalf("a half phone runs: %+v %v", d, err)
	}
}

func TestAHalfPhoneStaysOffAndIsTriedAgain(t *testing.T) {
	t.Parallel()
	e, _, snap, ends := tornPhone(t, 2)
	ctx := t.Context()
	if err := e.m.RestoreSnapshot(ctx, snap); !errors.Is(err, ErrHalf) || len(*ends) != 0 {
		t.Fatal(err, *ends)
	}
	e.off(t)
	if err := e.m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	e.off(t)
	if err := e.m.finish(ctx); !errors.Is(err, ErrHalf) {
		t.Fatal(err)
	}
	if err := e.m.finish(ctx); err != nil || len(*ends) != 1 || (*ends)[0] != nil {
		t.Fatal(err, *ends)
	}
	if r, err := e.m.row(ctx); err != nil || r.Maintenance != "" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestAHalfPhoneIsHeldUntilAnotherCopyIsBack(t *testing.T) {
	t.Parallel()
	e, _, snap, ends := tornPhone(t, choreTries)
	ctx := t.Context()
	_ = e.m.RestoreSnapshot(ctx, snap)
	for range choreTries + 2 {
		_ = e.m.finish(ctx)
	}
	if len(*ends) != 1 || !errors.Is((*ends)[0], ErrGivenUp) {
		t.Fatal(*ends)
	}
	e.off(t)
	if err := e.m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	e.off(t)
	if err := e.m.RestoreSnapshot(ctx, "nosuch"); !errors.Is(err, devices.ErrNotFound) {
		t.Fatal(err)
	}
	e.off(t)
	if err := e.m.RestoreSnapshot(ctx, snap); err != nil {
		t.Fatal(err)
	}
	if d, err := e.p.Get(ctx, PhoneID); err != nil || d.State != devices.Running {
		t.Fatalf("%+v %v", d, err)
	}
}

func TestAServerThatEndsWhileACopyIsPutBackLeavesNoHalfPhone(t *testing.T) {
	t.Parallel()
	e, _, snap, _ := tornPhone(t, 0)
	ctx := t.Context()
	if err := e.m.write(ctx, chore{Kind: choreRestore, Snapshot: snap, Half: true, Tries: choreTries}); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(e.m.halt(ctx), e.m.finish(ctx), e.m.Start(ctx)); err != nil {
		t.Fatal(err)
	}
	e.off(t)
}
