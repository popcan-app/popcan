package fleet

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

func TestAConnectionIsStartedBeforeAnybodyCanDropIt(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	e.create(t)
	if err := e.m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	d, err := e.p.Get(ctx, PhoneID)
	if err != nil {
		t.Fatal(err)
	}
	for range 100 {
		var wg sync.WaitGroup
		wg.Go(func() { e.m.ensure(ctx, PhoneID, d) })
		for range 4 {
			wg.Go(func() {
				for range 500 {
					e.m.drop(PhoneID)
				}
			})
		}
		wg.Wait()
	}
}

// TestAStopAtTheEndOfWorkCounts has the owner's stop at work while something asks whether the phone is to run.
func TestAStopAtTheEndOfWorkCounts(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		runs bool
		ends func(*Manager, context.Context) error
	}{
		"a copy that starts it again":     {false, (*Manager).powerWanted},
		"an update that leaves it as was": {true, (*Manager).haltUnwanted},
	} {
		m, p, _ := clocked(t)
		ctx := t.Context()
		if err := m.Start(ctx); err != nil {
			t.Fatal(err)
		}
		if !tc.runs {
			if err := m.stop(ctx); err != nil {
				t.Fatal(err)
			}
		}
		free := m.lock(PhoneID)
		done := make(chan error, 1)
		go func() { done <- tc.ends(m, ctx) }()
		time.Sleep(100 * time.Millisecond)
		if err := m.setDesired(ctx, desiredStopped); err != nil {
			t.Fatal(err)
		}
		free()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if d, err := p.Get(ctx, PhoneID); err != nil || d.State != devices.Stopped {
			t.Errorf("%s: %+v %v", name, d, err)
		}
	}
}

func TestAPhoneThatStoppedWhileItWasLookedAtIsOff(t *testing.T) {
	t.Parallel()
	m, p, _ := clocked(t)
	ctx := t.Context()
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	stops := m.stopsSoFar()
	d, err := p.Get(ctx, PhoneID)
	if err != nil || d.State != devices.Running {
		t.Fatalf("%+v %v", d, err)
	}
	if err := m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	r, err := m.row(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if v := m.view(r, &d, stops); v.State != devices.Stopped || v.Booting {
		t.Errorf("%+v", v)
	}
}
