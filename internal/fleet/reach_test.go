package fleet

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/sidecar"
)

// silent is a network on which nobody answers a connection until it is joined.
type silent struct {
	*fake.Provider
	joined   atomic.Bool
	refusals atomic.Int32
}

func (p *silent) Reach(context.Context) error {
	if p.refusals.Add(-1) >= 0 {
		return errors.New("no network yet")
	}
	p.joined.Store(true)
	return nil
}

func (p *silent) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	if !p.joined.Load() {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return (&net.Dialer{}).DialContext(ctx, network, addr)
}

func TestAFirstConnectionIntoNothingDoesNotHoldThePhoneUp(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	e := newEnv(t)
	e.comesUp(t, 10026)
	p := &silent{Provider: e.p}
	p.refusals.Store(2)
	m := New(Options{Provider: p, Queries: e.st.Q, Dial: func(endpoint, token string) (*sidecar.Client, error) {
		return sidecar.NewClient(endpoint, token, reaching(20*time.Millisecond, p.dial))
	}})
	t.Cleanup(func() { _ = m.Close() })
	began := time.Now()
	if err := m.WaitReady(ctx, dialWait/2); err != nil {
		t.Fatalf("not ready after %s: %v", time.Since(began), err)
	}
}
