package fleet

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/store"
)

type counted struct {
	*fake.Provider
	gets atomic.Int32
	lost atomic.Bool
}

func (c *counted) Get(ctx context.Context, id string) (devices.Device, error) {
	c.gets.Add(1)
	if c.lost.Load() {
		return devices.Device{}, devices.ErrUnavailable
	}
	return c.Provider.Get(ctx, id)
}

func TestSeenAsksTheProviderOnlyWhenItsReadingIsOld(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	var passed atomic.Int64
	now := func() time.Time { return time.Unix(1_700_000_000, 0).Add(time.Duration(passed.Load())) }
	p := &counted{Provider: fake.New(now)}
	m := New(Options{Provider: p, Queries: st.Q, Now: now})
	t.Cleanup(func() { _ = m.Close(); _ = p.Close(); _ = st.Close() })
	look := func(want devices.State, asked int32) {
		t.Helper()
		before := p.gets.Load()
		d, err := Watched{m}.Get(ctx)
		if err != nil || d.State != want || p.gets.Load()-before != asked {
			t.Fatalf("%v %v after %d questions, want %v after %d", d.State, err, p.gets.Load()-before, want, asked)
		}
	}
	look(devices.Stopped, 1)
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	look(devices.Running, 0)

	before := p.gets.Load()
	for pass := range 6 {
		m.reconcile(ctx)
		for range 3 {
			look(devices.Running, 0)
		}
		if got := p.gets.Load() - before; got != int32(pass+1) {
			t.Fatalf("%d questions in %d passes", got, pass+1)
		}
		passed.Add(int64(m.tick))
	}

	if err := p.Stop(ctx, PhoneID); err != nil {
		t.Fatal(err)
	}
	m.refresh(ctx, PhoneID)
	look(devices.Stopped, 0)

	p.lost.Store(true)
	m.reconcile(ctx)
	look(devices.Stopped, 0)
	passed.Add(int64(2 * m.tick))
	if _, err := m.Seen(ctx); !errors.Is(err, devices.ErrUnavailable) {
		t.Fatalf("an engine that does not answer looks like a phone that does: %v", err)
	}
	p.lost.Store(false)
	look(devices.Stopped, 1)

	if err := p.Delete(ctx, PhoneID); err != nil {
		t.Fatal(err)
	}
	m.reconcile(ctx)
	look(devices.Missing, 0)
}
