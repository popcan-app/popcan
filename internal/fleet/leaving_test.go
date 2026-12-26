package fleet

import (
	"context"
	"errors"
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

func TestStartsRefusedWhileThePhoneGoesDownDoNotCount(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	m, fp, c := clocked(t)
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	p := &leavingProvider{Provider: fp}
	next := New(Options{Provider: p, Queries: m.q, Now: c.now})
	defer next.Close()
	next.takeUp(ctx)
	for range reviveTries + 1 {
		if err := fp.Stop(ctx, PhoneID); err != nil {
			t.Fatal(err)
		}
		p.leaving.Store(true)
		next.reconcile(ctx)
		next.reviving.Wait()
		if d, err := next.Get(ctx); err != nil || d.State != devices.Starting || d.GaveUp || len(next.downs) != 0 {
			t.Fatalf("%+v %v, %d counted", d, err, len(next.downs))
		}
		p.leaving.Store(false)
		next.takeUp(ctx)
		if d, err := next.Get(ctx); err != nil || d.State != devices.Running {
			t.Fatalf("%+v %v", d, err)
		}
		c.add(2 * leaveWait)
	}
}

func TestTheOwnerStartsAPhoneThatStillGoesDown(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	m, fp, c := clocked(t)
	if err := errors.Join(m.Start(ctx), m.Stop(ctx)); err != nil {
		t.Fatal(err)
	}
	p := &leavingProvider{Provider: fp}
	p.leaving.Store(true)
	next := New(Options{Provider: p, Queries: m.q, Now: c.now})
	defer next.Close()
	next.takeUp(ctx)
	if err := next.Start(ctx); err != nil {
		t.Fatal(err)
	}
	next.takeUp(ctx)
	if d, err := next.Get(ctx); err != nil || d.Desired != desiredRunning || d.State != devices.Starting {
		t.Fatalf("%+v %v", d, err)
	}
	p.leaving.Store(false)
	next.takeUp(ctx)
	if d, err := next.Get(ctx); err != nil || d.State != devices.Running {
		t.Fatalf("%+v %v", d, err)
	}
}

// slowEnd is a phone whose parts end one after the other, as in Docker.
type slowEnd struct {
	*fake.Provider
	ends chan chan struct{}
}

func (p *slowEnd) Stop(ctx context.Context, id string) error {
	next := make(chan struct{})
	p.ends <- next
	<-next
	return p.Provider.Stop(ctx, id)
}

func (p *slowEnd) Get(ctx context.Context, id string) (devices.Device, error) {
	d, err := p.Provider.Get(ctx, id)
	if d.State == devices.Running {
		d.State = devices.Starting
	}
	return d, err
}

func TestAPhoneThatIsBeingStoppedDoesNotStart(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	m, fp, _ := clocked(t)
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	p := &slowEnd{Provider: fp, ends: make(chan chan struct{})}
	m.p = p
	for name, stop := range map[string]func() error{
		"for a backup": func() error { return m.Paused(ctx, WorkCopy, func() error { return nil }) },
		"by its owner": func() error { return m.Stop(ctx) },
	} {
		if err := m.Start(ctx); err != nil {
			t.Fatal(name, err)
		}
		done := make(chan error, 1)
		go func() { done <- stop() }()
		next := <-p.ends
		if d, err := m.Get(ctx); err != nil || d.State != devices.Stopped || d.Booting {
			t.Errorf("%s: %s, booting %v: %v", name, d.State, d.Booting, err)
		}
		close(next)
		if err := <-done; err != nil {
			t.Fatal(name, err)
		}
	}
}
