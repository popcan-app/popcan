package fleet

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/store"
)

type staleProvider struct {
	*fake.Provider
	stale bool
	err   error
	calls []string
}

func (p *staleProvider) Stale(context.Context, string) (bool, error) { return p.stale, p.err }

func (p *staleProvider) Stop(ctx context.Context, id string) error {
	p.calls = append(p.calls, "stop")
	return p.Provider.Stop(ctx, id)
}

func (p *staleProvider) Start(ctx context.Context, id string) error {
	p.calls = append(p.calls, "start")
	p.stale = false
	return p.Provider.Start(ctx, id)
}

func TestARunningPhoneOfAnotherBootStartsAgainWithTheServer(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	c := &testClock{t: time.Unix(1_700_000_000, 0)}
	p := &staleProvider{Provider: fake.New(c.now)}
	m := New(Options{Provider: p, Queries: st.Q, Now: c.now})
	t.Cleanup(func() {
		_ = m.Close()
		_ = p.Close()
		_ = st.Close()
	})
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		stale bool
		err   error
		want  []string
	}{
		{name: "a phone of this boot is left alone"},
		{name: "no answer leaves it alone", stale: true, err: errors.New("no answer")},
		{name: "a phone of another boot", stale: true, want: []string{"stop", "start"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p.stale, p.err, p.calls = tc.stale, tc.err, nil
			if !m.resume(ctx) || !slices.Equal(p.calls, tc.want) {
				t.Fatal(p.calls)
			}
			if d, err := p.Get(ctx, PhoneID); err != nil || d.State != devices.Running {
				t.Fatalf("%+v %v", d, err)
			}
		})
	}
	if err := m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	p.stale, p.err, p.calls = true, nil, nil
	if !m.resume(ctx) || len(p.calls) != 0 {
		t.Fatal("a phone the owner stopped", p.calls)
	}
}
