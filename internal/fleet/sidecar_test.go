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
	d, err := m.Create(ctx, CreateInput{Name: "Phone", Kind: devices.Phone})
	if err != nil {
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
	run(0)
	if err := m.Start(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	run(1)
	p.err = devices.ErrUnavailable
	run(6)
	p.err = nil
	unlock := m.lock(d.ID)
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
	d, err := m.Create(ctx, CreateInput{Name: "Phone", Kind: devices.Phone})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	m.reconcile(ctx)
	<-p.pulling
	m.reconcile(ctx)
	stopped := make(chan error, 1)
	go func() { stopped <- m.Stop(ctx, d.ID) }()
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
