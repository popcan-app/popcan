package app

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/blocklist"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/store"
)

type noTokens struct{}

func (noTokens) Device(string) (string, bool) { return "", false }
func (noTokens) Allowed(string, string) bool  { return false }

func TestWireEgress(t *testing.T) {
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err := a.Settings.Set(ctx, "devices.provider", "fake"); err != nil {
		t.Fatal(err)
	}
	lists := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/off" {
			t.Error("disabled list fetched")
		}
		_, _ = io.WriteString(w, "0.0.0.0 ads.example.com\n")
	}))
	defer lists.Close()
	got := make(chan blocklist.List, 1)
	e := a.wireEgress(ctx, EgressDeps{
		Tokens:  noTokens{},
		OnList:  func(id string, l blocklist.List, err error) { got <- l },
		sources: []blocklist.Source{{ID: "ads", URL: lists.URL}, {ID: "malware", URL: lists.URL + "/off"}},
		enabled: func(context.Context) []string { return []string{"ads"} },
		client:  lists.Client(),
		port:    -1,
	})
	select {
	case l := <-got:
		if !slices.Equal(l.Domains, []string{"ads.example.com"}) {
			t.Fatal(l.Domains)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no block list")
	}
	saved, err := e.Blocklists.Load("ads")
	if err != nil || len(saved.Domains) != 1 {
		t.Fatal(saved, err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for e.Server.Addr() == nil {
		if time.Now().After(deadline) {
			t.Fatal("egress never listened")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if ap := netip.MustParseAddrPort(e.Server.Addr().String()); !ap.Addr().IsLoopback() {
		t.Fatal(ap)
	}
	if adv, err := e.Addr.EgressAddr(ctx); err != nil || !adv.IsGlobalUnicast() {
		t.Fatal("fake egress address must pass netplan validation", adv, err)
	}
	if _, err := e.Blocklists.Load("malware"); err == nil {
		t.Fatal("disabled list fetched")
	}
	if len(e.Pool.Health()) != 0 {
		t.Fatal("pool not empty")
	}
}
