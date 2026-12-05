package app

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/blocklist"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/store"
)

func TestLocalGuardCoversTheEgressNetwork(t *testing.T) {
	addrs := func() ([]net.Addr, error) {
		return []net.Addr{
			&net.IPNet{IP: net.ParseIP("127.0.0.1"), Mask: net.CIDRMask(8, 32)},
			&net.IPNet{IP: net.ParseIP("192.0.2.7").To4(), Mask: net.CIDRMask(24, 32)},
			&net.IPNet{IP: net.ParseIP("172.30.0.1"), Mask: net.CIDRMask(112, 128)},
			&net.IPNet{IP: net.ParseIP("2001:db8::1"), Mask: net.CIDRMask(64, 128)},
		}, nil
	}
	egress := func(context.Context) (netip.Addr, error) { return netip.MustParseAddr("172.30.0.1"), nil }
	got := localGuard(addrs, egress)(context.Background())
	if len(got) != 1 || got[0] != netip.MustParsePrefix("172.30.0.0/16") {
		t.Fatal(got)
	}
	loop := func(context.Context) (netip.Addr, error) { return netip.MustParseAddr("127.0.0.1"), nil }
	if got := localGuard(addrs, loop)(context.Background()); len(got) != 0 {
		t.Fatal("loopback is guarded by the sidecar already", got)
	}
	none := func(context.Context) (netip.Addr, error) { return netip.Addr{}, errors.New("no address") }
	if got := localGuard(addrs, none)(context.Background()); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestNetApplyWiringSetsTheGuard(t *testing.T) {
	ctx := context.Background()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	o := a.netApplyOptions(a.Network, &Egress{Addr: fixedAddr(netip.MustParseAddr("192.0.2.1"))})
	if o.Guard == nil || o.Egress == nil || o.Blocklists == nil {
		t.Fatal("wiring without a guard source")
	}
}

func TestSavedListsCheckTheHash(t *testing.T) {
	dir := blocklist.Dir{Path: t.TempDir()}
	l, err := blocklist.Parse(strings.NewReader("0.0.0.0 ads.example.com\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := dir.Save("ads", l); err != nil {
		t.Fatal(err)
	}
	s := savedLists{dir: dir}
	r, err := s.Open(context.Background(), netplan.BlocklistRef{ID: "ads", SHA256: l.SHA256})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r)
	if string(b) != "ads.example.com\n" {
		t.Fatal(string(b))
	}
	if _, err := s.Open(context.Background(), netplan.BlocklistRef{ID: "ads", SHA256: strings.Repeat("0", 64)}); err == nil {
		t.Fatal("stale hash served")
	}
	if _, err := s.Open(context.Background(), netplan.BlocklistRef{ID: "adult", SHA256: l.SHA256}); err == nil {
		t.Fatal("missing list served")
	}
}
