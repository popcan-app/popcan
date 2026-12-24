package fleet

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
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
		again bool
	}{
		{name: "a phone of this boot is left alone"},
		{name: "no answer leaves it alone and is asked again", stale: true, err: errors.New("no answer"), again: true},
		{name: "a phone of another boot", stale: true, want: []string{"stop", "start"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p.stale, p.err, p.calls = tc.stale, tc.err, nil
			if m.resume(ctx) == tc.again || !slices.Equal(p.calls, tc.want) {
				t.Fatal(p.calls)
			}
			if d, err := p.Get(ctx, PhoneID); err != nil || d.State != devices.Running {
				t.Fatalf("%+v %v", d, err)
			}
		})
	}
	p.stale, p.calls = true, nil
	unlock := m.lock(PhoneID)
	if m.resume(ctx) || len(p.calls) != 0 {
		t.Fatal("somebody else is at the phone", p.calls)
	}
	unlock()
	if err := m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	p.stale, p.err, p.calls = true, nil, nil
	if !m.resume(ctx) || len(p.calls) != 0 {
		t.Fatal("a phone the owner stopped", p.calls)
	}
}

func TestAFailedCheckOfTheBootIsLoggedOnce(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	c := &testClock{t: time.Unix(1_700_000_000, 0)}
	p := &staleProvider{Provider: fake.New(c.now), err: errors.New("no answer")}
	m := New(Options{Provider: p, Queries: st.Q, Now: c.now, Log: slog.New(slog.NewTextHandler(&log, nil))})
	t.Cleanup(func() {
		_ = m.Close()
		_ = p.Close()
		_ = st.Close()
	})
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if m.resume(ctx) {
			t.Fatal("gave up")
		}
	}
	if n := strings.Count(log.String(), "level=WARN"); n != 1 {
		t.Fatalf("%d lines: %s", n, log.String())
	}
}
