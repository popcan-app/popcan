package docker

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/egress"
)

var _ egress.AddrSource = (*Provider)(nil)

func TestEgressAddr(t *testing.T) {
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/version":
			_, _ = w.Write([]byte(`{"MinAPIVersion":"1.24"}`))
		case apiVersion + "/containers/popcan-server/json":
			_, _ = w.Write([]byte(`{"Id":"x","NetworkSettings":{"Networks":{"popcan-devices":{"IPAddress":"172.30.0.5"},"popcan-uplink":{"IPAddress":"172.31.0.5"}}}}`))
		case apiVersion + "/containers/lonely/json":
			_, _ = w.Write([]byte(`{"Id":"y","NetworkSettings":{"Networks":{"bridge":{"IPAddress":"172.17.0.2"}}}}`))
		case apiVersion + "/networks/popcan-devices":
			_, _ = w.Write([]byte(`{"IPAM":{"Config":[{"Gateway":""},{"Gateway":"172.30.0.1"}]}}`))
		case apiVersion + "/networks/broken":
			_, _ = w.Write([]byte(`{"IPAM":{"Config":[{"Gateway":"0.0.0.0"}]}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"no such object"}`))
		}
	}))
	defer hs.Close()
	for _, c := range []struct {
		self, network string
		want          string
		err           error
	}{
		{"popcan-server", "", "172.30.0.5", nil},
		{"", "", "172.30.0.1", nil},
		{"lonely", "", "", devices.ErrUnavailable},
		{"", "broken", "", devices.ErrUnavailable},
		{"", "missing", "", devices.ErrNotFound},
	} {
		p := New(func(context.Context) Config { return Config{Socket: hs.URL, Self: c.self, Network: c.network} }, nil)
		got, err := p.EgressAddr(t.Context())
		if c.err != nil {
			if !errors.Is(err, c.err) {
				t.Fatalf("%+v: %v", c, err)
			}
			continue
		}
		if err != nil || got != netip.MustParseAddr(c.want) {
			t.Fatalf("%+v: %v %v", c, got, err)
		}
	}
}

func TestEgressAddrJoinsTheNetworkOnce(t *testing.T) {
	f, hs := startFake(t)
	f.networks["popcan-devices"] = true
	f.containers["upgraded"] = &fakeContainer{ID: "u", Name: "upgraded", Status: "running", IPs: map[string]string{"bridge": "172.17.0.2"}}
	p := provider(hs.URL, func(c *Config) { c.Self = "upgraded" })
	if err := p.Reach(t.Context()); err != nil {
		t.Fatal(err)
	}
	first, err := p.EgressAddr(t.Context())
	if err != nil || !first.IsGlobalUnicast() {
		t.Fatal("a recreated server never joins the management network", first, err)
	}
	if again, err := p.EgressAddr(t.Context()); err != nil || again != first {
		t.Fatal(again, err)
	}
	joins := 0
	for _, r := range f.requests {
		if r == "POST /networks/popcan-devices/connect" {
			joins++
		}
	}
	if joins != 1 {
		t.Fatal("joins", joins)
	}
}

func TestAHelperKeepsItsAddress(t *testing.T) {
	f, hs := startFake(t)
	f.networks["popcan-devices"] = true
	join := func(name string) string {
		f.containers[name] = &fakeContainer{ID: name, Name: name, Status: "running", IPs: map[string]string{}}
		a, err := provider(hs.URL, func(c *Config) { c.Self, c.Keeps = name, true }).EgressAddr(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return a.String()
	}
	if got := join("first"); got != "172.30.0.254" {
		t.Fatal(got)
	}
	if got := join("beside"); got == "172.30.0.254" {
		t.Fatal("two have one address")
	}
	delete(f.containers, "first")
	if got := join("next"); got != "172.30.0.254" {
		t.Fatal("a new helper has another address", got)
	}
}

func TestAHelperThatHasJoinedNeverLeaves(t *testing.T) {
	f, hs := startFake(t)
	f.networks["popcan-devices"] = true
	f.containers["helper"] = &fakeContainer{ID: "h", Name: "helper", Status: "running", IPs: map[string]string{}}
	p := provider(hs.URL, func(c *Config) { c.Self, c.Keeps = "helper", true })
	c, e := p.config(t.Context())
	var all sync.WaitGroup
	for range 8 {
		all.Go(func() {
			if err := p.ensureNetwork(t.Context(), c, e); err != nil {
				t.Error(err)
			}
			if a, err := p.EgressAddr(t.Context()); err != nil || a.String() != "172.30.0.254" {
				t.Error(a, err)
			}
		})
	}
	all.Wait()
	if slices.Contains(f.requests, "POST /networks/popcan-devices/disconnect") {
		t.Error("it left the network of the phone")
	}
}
