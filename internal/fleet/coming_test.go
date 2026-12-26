package fleet

import (
	"context"
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
)

func TestAPhoneThatWaitsForAnotherOneDoesNotStart(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx, coming := t.Context(), true
	e.m.coming = func() bool { return coming }
	if err := e.m.Start(ctx); !errors.Is(err, ErrComing) || !errors.Is(err, devices.ErrState) {
		t.Fatal(err)
	}
	if d, err := e.m.Get(ctx); err != nil || d.Desired != desiredStopped {
		t.Fatalf("it starts as soon as it can: %+v %v", d, err)
	}
	if err := errors.Join(e.m.Make(ctx), e.m.setDesired(ctx, desiredRunning)); err != nil {
		t.Fatal(err)
	}
	e.m.resume(ctx)
	e.off(t)
	if err := e.m.Restart(ctx); !errors.Is(err, ErrComing) {
		t.Fatal(err)
	}
	if _, err := e.m.InstallImage(ctx, "sha256:fake0004", 0); !errors.Is(err, ErrComing) {
		t.Fatal(err)
	}
	e.off(t)
	coming = false
	e.m.resume(ctx)
	if d, err := e.p.Get(ctx, PhoneID); err != nil || d.State != devices.Running {
		t.Fatalf("%+v %v", d, err)
	}
}

func TestAReplacedPhoneStopsOnceAndIsReadBefore(t *testing.T) {
	t.Parallel()
	e, _, snap, ends := tornPhone(t, 0)
	ctx := t.Context()
	stops := 0
	e.m.restored = func(_ context.Context, _ string, err error) { *ends = append(*ends, err) }
	boom := errors.New("boom")
	for _, fails := range []error{boom, nil} {
		err := e.m.Replace(ctx, snap, func(d PhoneData) error {
			stops++
			if d.Volume == "" || d.Arch == "" {
				t.Errorf("%+v", d)
			}
			e.off(t)
			return fails
		})
		if !errors.Is(err, fails) {
			t.Fatal(err)
		}
		if d, err := e.p.Get(ctx, PhoneID); err != nil || d.State != devices.Running {
			t.Fatalf("%+v %v", d, err)
		}
	}
	if stops != 2 || len(*ends) != 1 || (*ends)[0] != nil {
		t.Fatal(stops, *ends)
	}
}

func TestAPhoneThatIsNotWholeIsNotRead(t *testing.T) {
	t.Parallel()
	e, _, snap, _ := tornPhone(t, choreTries)
	ctx := t.Context()
	_ = e.m.RestoreSnapshot(ctx, snap)
	for range choreTries + 1 {
		_ = e.m.finish(ctx)
	}
	asked := false
	if err := e.m.Replace(ctx, snap, func(d PhoneData) error {
		asked = d.Volume == ""
		return nil
	}); err != nil || !asked {
		t.Fatal(asked, err)
	}
}
