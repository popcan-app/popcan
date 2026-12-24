package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/blocklist"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/network"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/upkeep"
)

type noTokens struct{}

func (noTokens) Device(string) (string, bool) { return "", false }
func (noTokens) Allowed(string, string) bool  { return false }

func TestWireEgress(t *testing.T) {
	t.Parallel()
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

func TestServiceTimeCountsTheListsItRefreshed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	lists := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/down" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, "0.0.0.0 ads.example.com\n")
	}))
	defer lists.Close()
	var mu sync.Mutex
	on := []string{"ads", "malware"}
	a.wireEgress(ctx, EgressDeps{
		Tokens:  noTokens{},
		sources: []blocklist.Source{{ID: "ads", URL: lists.URL}, {ID: "malware", URL: lists.URL + "/down"}},
		enabled: func(context.Context) []string {
			mu.Lock()
			defer mu.Unlock()
			return slices.Clone(on)
		},
		client: lists.Client(),
		port:   -1,
	})
	out, err := a.upkeepBlocklists(ctx)
	if !errors.Is(err, errBlocklists) || out.Count != 1 {
		t.Fatalf("one list failed: %+v %v", out, err)
	}
	mu.Lock()
	on = on[:1]
	mu.Unlock()
	if out, err := a.upkeepBlocklists(ctx); err != nil || out.Status != "" || out.Count != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	mu.Lock()
	on = nil
	mu.Unlock()
	if out, err := a.upkeepBlocklists(ctx); err != nil || out.Status != upkeep.Nothing {
		t.Fatalf("nothing enabled: %+v %v", out, err)
	}
}

func TestTheOwnerSeesAListThatIsGone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	var back atomic.Bool
	lists := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !back.Load() {
			w.WriteHeader(http.StatusGone)
		}
		_, _ = io.WriteString(w, "0.0.0.0 bad.example.com\n")
	}))
	defer lists.Close()
	malware := func() network.Blocklist {
		t.Helper()
		all, err := a.Network.Blocklists(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return all[slices.IndexFunc(all, func(l network.Blocklist) bool { return l.ID == "malware" })]
	}
	// The server's own fetcher is refused by loopbackOnly; it has to be done with the list before this one starts.
	for end := time.Now().Add(20 * time.Second); malware().Error == ""; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the server did not try the list")
		}
	}
	a.wireEgress(ctx, EgressDeps{
		Tokens:  noTokens{},
		OnList:  recordBlocklist(ctx, a.Network),
		sources: []blocklist.Source{{ID: "malware", URL: lists.URL}},
		enabled: func(context.Context) []string { return []string{"malware"} },
		client:  lists.Client(),
		port:    -1,
	})
	if _, err := a.refreshBlocklists(ctx); !errors.Is(err, errBlocklists) || malware().Error == "" {
		t.Fatalf("%v %+v", err, malware())
	}
	back.Store(true)
	if _, err := a.refreshBlocklists(ctx); err != nil || malware().Error != "" || malware().Domains != 1 {
		t.Fatalf("%v %+v", err, malware())
	}
}
