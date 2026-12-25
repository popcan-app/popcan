package fleet

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
)

type leavingProvider struct {
	*fake.Provider
	leaving atomic.Bool
}

func (p *leavingProvider) Start(ctx context.Context, id string) error {
	if p.leaving.Load() {
		return devices.ErrState
	}
	return p.Provider.Start(ctx, id)
}

func (p *leavingProvider) Fault(context.Context, string) (devices.Fault, error) {
	return devices.Fault{Exit: 137}, nil
}

func TestAPhoneThatStillGoesDownHasNoFault(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	m, fp, c := clocked(t)
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := fp.Stop(ctx, PhoneID); err != nil {
		t.Fatal(err)
	}
	p := &leavingProvider{Provider: fp}
	p.leaving.Store(true)
	next := New(Options{Provider: p, Queries: m.q, Now: c.now})
	defer next.Close()
	look := func(want devices.State, code string) {
		t.Helper()
		next.takeUp(ctx)
		next.reconcile(ctx)
		next.reviving.Wait()
		if want == devices.Running {
			if err := next.WaitReady(ctx, 5*time.Second); err != nil {
				t.Fatal(err)
			}
		}
		d, err := next.Get(ctx)
		f, ferr := next.Fault(ctx)
		if err != nil || ferr != nil || d.State != want || f.Code != code {
			t.Fatalf("%s with %q, want %s with %q: %v %v", d.State, f.Code, want, code, err, ferr)
		}
	}
	look(devices.Starting, "")
	c.add(10 * time.Second)
	look(devices.Starting, "")
	c.add(leaveWait)
	look(devices.Failed, "engine")
	c.add(time.Minute)
	p.leaving.Store(false)
	look(devices.Running, "")
	if err := fp.Stop(ctx, PhoneID); err != nil {
		t.Fatal(err)
	}
	next.resumed.Store(false)
	p.leaving.Store(true)
	look(devices.Starting, "")
	p.leaving.Store(false)
	look(devices.Running, "")
}
