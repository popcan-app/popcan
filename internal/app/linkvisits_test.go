package app

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store"
)

func TestAnAddressOpenedInAnAppCountsAsAVisit(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	p := fake.New(time.Now)
	m := fleet.New(fleet.Options{Provider: p, Queries: st.Q, Now: time.Now})
	t.Cleanup(func() { _ = m.Close(); _ = p.Close(); _ = st.Close() })
	if _, err := m.EnsurePhone(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if x, err := m.Get(ctx); err == nil && x.Connected {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the phone did not connect")
		}
	}
	var seen []string
	dev := agentDevices{m: m, visited: func(_ context.Context, host string) { seen = append(seen, host) }}
	for _, uri := range []string{"https://shop.example/signup", "geo:1,2", ""} {
		if err := dev.Open(ctx, 0, agenttools.Open{Package: agenttools.Browser, URI: uri}); err != nil {
			t.Logf("%q: %v", uri, err)
		}
	}
	if !slices.Equal(seen, []string{"shop.example"}) {
		t.Fatal(seen)
	}
}
