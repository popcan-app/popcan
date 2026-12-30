package app

import (
	"errors"
	"net"
	"net/netip"
	"testing"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/store"
)

func TestAgentsReachThePublicInternetOnly(t *testing.T) {
	t.Parallel()
	ifaces := func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("203.0.113.7"), Mask: net.CIDRMask(28, 32)}}, nil
	}
	lan := func() ([]netip.Prefix, error) { return []netip.Prefix{netip.MustParsePrefix("198.18.4.0/24")}, nil }
	ok := publicOnly(ifaces, lan)
	for addr, want := range map[string]bool{
		"1.1.1.1": true, "2606:4700::1111": true, "203.0.113.2": false, "198.18.4.9": false,
		"10.1.2.3": false, "192.168.1.1": false, "127.0.0.1": false, "169.254.169.254": false, "100.64.0.1": false, "::1": false, "fd00::1": false, "::ffff:192.168.1.1": false,
		"2606:4700::5efe:101:101": true, "2606:4700::5efe:cb00:7102": false, "2002:101:101::1": false,
	} {
		if got := ok(netip.MustParseAddr(addr)); got != want {
			t.Errorf("%s: %v", addr, got)
		}
	}
	if ok(netip.Addr{}) {
		t.Error("an invalid address")
	}
	broken := func() ([]netip.Prefix, error) { return nil, errors.New("x") }
	if publicOnly(ifaces, broken)(netip.MustParseAddr("1.1.1.1")) {
		t.Error("it opens when the LAN is unknown")
	}
}

func TestExternalAgentsAreOffByDefault(t *testing.T) {
	t.Parallel()
	a, err := Build(t.Context(), config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	seen := map[string]bool{}
	for _, x := range externalRegistry() {
		if id := x.Info().ID; seen[id] {
			t.Errorf("%s twice", id)
		} else {
			seen[id] = true
		}
	}
	l, err := a.Agents.Agent.ExternalAgents(t.Context())
	if err != nil || len(l) != len(seen) {
		t.Fatal(l, err)
	}
	for _, x := range l {
		if x.Connected {
			t.Errorf("%s is on", x.ID)
		}
	}
	if on := a.Agents.Agent.ExternalEnabled(t.Context()); len(on) != 0 {
		t.Fatal(on)
	}
}
