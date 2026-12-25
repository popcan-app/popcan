package fleet

import (
	"context"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/store"
)

type sidecarProvider struct {
	*fake.Provider
	calls   []string
	err     error
	pulling chan struct{}
	release chan struct{}
	during  func()
}

func (p *sidecarProvider) PullSidecar(context.Context) error {
	if p.release != nil {
		p.pulling <- struct{}{}
		<-p.release
	}
	return nil
}

func (p *sidecarProvider) UpdateSidecar(_ context.Context, id string) (bool, error) {
	p.calls = append(p.calls, id)
	if p.during != nil {
		p.during()
	}
	return p.err == nil, p.err
}

func TestRunningDevicesGetTheirSidecarChecked(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	c := &testClock{t: time.Unix(1_700_000_000, 0)}
	p := &sidecarProvider{Provider: fake.New(c.now)}
	m := New(Options{Provider: p, Queries: st.Q, Now: c.now})
	t.Cleanup(func() {
		m.reviving.Wait()
		_ = m.Close()
		_ = p.Close()
		_ = st.Close()
	})
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	run := func(want int) {
		t.Helper()
		p.calls = nil
		for range 60 {
			m.reconcile(ctx)
			m.reviving.Wait()
			c.add(10 * time.Second)
		}
		if len(p.calls) != want {
			t.Fatal("checks in ten minutes:", len(p.calls))
		}
	}
	_ = m.Stop(ctx)
	run(0)
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	run(1)
	p.err = devices.ErrUnavailable
	run(6)
	p.err = nil
	unlock := m.lock(PhoneID)
	run(0)
	unlock()
	run(1)
}

func TestHangingSidecarPullDoesNotHoldTheDevice(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	c := &testClock{t: time.Unix(1_700_000_000, 0)}
	p := &sidecarProvider{Provider: fake.New(c.now), pulling: make(chan struct{}, 1), release: make(chan struct{})}
	m := New(Options{Provider: p, Queries: st.Q, Now: c.now})
	t.Cleanup(func() {
		m.reviving.Wait()
		_ = m.Close()
		_ = p.Close()
		_ = st.Close()
	})
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	m.reconcile(ctx)
	<-p.pulling
	m.reconcile(ctx)
	stopped := make(chan error, 1)
	go func() { stopped <- m.Stop(ctx) }()
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("stop waits for the sidecar image pull")
	}
	close(p.release)
	m.reviving.Wait()
}

func TestThePhoneSaysThatItsSidecarIsReplaced(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	c := &testClock{t: time.Unix(1_700_000_000, 0)}
	p := &sidecarProvider{Provider: fake.New(c.now)}
	m := New(Options{Provider: p, Queries: st.Q, Now: c.now})
	t.Cleanup(func() {
		m.reviving.Wait()
		_ = m.Close()
		_ = p.Close()
		_ = st.Close()
	})
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	during := false
	p.during = func() {
		d, err := m.Seen(ctx)
		during = err == nil && d.Replacing
	}
	m.reconcile(ctx)
	m.reviving.Wait()
	if d, err := m.Seen(ctx); err != nil || d.Replacing || !during {
		t.Fatalf("%v %v %+v", during, err, d)
	}
}
