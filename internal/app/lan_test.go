package app

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/routing"
)

func nobody() []netip.Prefix { return nil }

func TestHostLANLeavesTheEgressNetworkOut(t *testing.T) {
	t.Parallel()
	ifaces := func() ([]routing.Iface, error) {
		return []routing.Iface{
			{Name: "eth0", Up: true, Prefixes: []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24"), netip.MustParsePrefix("172.30.0.0/16")}},
			{Name: "docker0", Up: true, Prefixes: []netip.Prefix{netip.MustParsePrefix("172.17.0.0/16")}},
		}, nil
	}
	guard := func(context.Context) []netip.Prefix { return []netip.Prefix{netip.MustParsePrefix("172.30.0.0/16")} }
	got := hostLAN(false, ifaces, guard, nobody)(context.Background())
	if !slices.Equal(got, []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}) {
		t.Fatal(got)
	}
	broken := func() ([]routing.Iface, error) { return nil, errors.New("no interfaces") }
	if got := hostLAN(false, broken, guard, nobody)(context.Background()); got == nil || len(got) != 0 {
		t.Fatal(got)
	}
}

func TestInAContainerEveryPrivateNetworkIsTheLAN(t *testing.T) {
	t.Parallel()
	ifaces := func() ([]routing.Iface, error) {
		return []routing.Iface{{Name: "eth0", Up: true, Prefixes: []netip.Prefix{netip.MustParsePrefix("10.88.0.0/16")}}}, nil
	}
	got := hostLAN(true, ifaces, func(context.Context) []netip.Prefix { return nil }, nobody)(context.Background())
	for _, a := range []string{"10.0.2.15", "10.88.0.1", "172.20.0.9", "192.168.5.2", "192.168.178.20", "100.101.102.103", "fd12:3456::7", "fc00::1"} {
		if !slices.ContainsFunc(got, func(p netip.Prefix) bool { return p.Contains(netip.MustParseAddr(a)) }) {
			t.Errorf("%s is open: %v", a, got)
		}
	}
	for _, a := range []string{"203.0.113.7", "172.32.0.1", "2001:db8::1"} {
		if slices.ContainsFunc(got, func(p netip.Prefix) bool { return p.Contains(netip.MustParseAddr(a)) }) {
			t.Errorf("%s is closed: %v", a, got)
		}
	}
}

func TestIPNets(t *testing.T) {
	t.Parallel()
	got := ipNets([]net.Addr{
		&net.IPNet{IP: net.ParseIP("192.168.1.20"), Mask: net.CIDRMask(120, 128)},
		&net.IPNet{IP: net.ParseIP("fd00::7"), Mask: net.CIDRMask(64, 128)},
		&net.IPAddr{IP: net.ParseIP("10.0.0.1")},
	})
	want := []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24"), netip.MustParsePrefix("fd00::/64")}
	if !slices.Equal(got, want) {
		t.Fatal(got)
	}
	if _, err := systemIfaces(); err != nil {
		t.Fatal(err)
	}
}

func TestInContainer(t *testing.T) {
	t.Parallel()
	seen := func(want string) func(string) (os.FileInfo, error) {
		return func(name string) (os.FileInfo, error) {
			if name == want {
				return nil, nil
			}
			return nil, os.ErrNotExist
		}
	}
	if !inContainer(seen("/.dockerenv")) || !inContainer(seen("/run/.containerenv")) || inContainer(seen("/etc/hosts")) {
		t.Fatal("container detection")
	}
}

func TestWatchLANKicksOnChange(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	current := []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}
	looks := make(chan struct{}, 3)
	lan := func(context.Context) []netip.Prefix {
		mu.Lock()
		defer mu.Unlock()
		select {
		case looks <- struct{}{}:
		default:
		}
		return slices.Clone(current)
	}
	kicks := make(chan struct{}, 4)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { watchLAN(lan, func() { kicks <- struct{}{} }, time.Millisecond)(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	for range cap(looks) {
		<-looks
	}
	select {
	case <-kicks:
		t.Fatal("kicked without a change")
	case <-time.After(30 * time.Millisecond):
	}
	mu.Lock()
	current = append(current, netip.MustParsePrefix("10.0.0.0/8"))
	mu.Unlock()
	select {
	case <-kicks:
	case <-time.After(time.Minute):
		t.Fatal("no kick after a change")
	}
}

func TestTheMachinesOwnPublicAddressesAreClosed(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "popcan.addresses")
	lan := hostLAN(true, nil, nil, ownAddresses(file))
	if got := lan(t.Context()); !slices.Equal(got, routing.PrivateLAN()) {
		t.Fatal("without a file", got)
	}
	if err := os.WriteFile(file, []byte("10.0.0.5\n203.0.113.7\nnonsense\n127.0.0.1\nfe80::1\nfd00::7\n2a01:4f8::1\n203.0.113.7\n100.64.0.9\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := append(routing.PrivateLAN(), netip.MustParsePrefix("203.0.113.7/32"), netip.MustParsePrefix("2a01:4f8::1/128"))
	if got := lan(t.Context()); !slices.Equal(got, want) {
		t.Fatal(got)
	}
}
