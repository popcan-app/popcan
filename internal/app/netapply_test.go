package app

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/blocklist"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/network"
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
	if o.Guard == nil || o.Egress == nil || o.Blocklists == nil || o.Sidecar == nil {
		t.Fatal("wiring without a guard source or a sidecar")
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

func TestBuiltServerAppliesThePlan(t *testing.T) {
	ctx := context.Background()
	cfg := config.Config{DataDir: t.TempDir(), Listen: ":0"}
	db := filepath.Join(cfg.DataDir, "popcan.db")
	a, err := Build(ctx, cfg, db, store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	err = a.Settings.Set(ctx, "devices.provider", "fake")
	a.Close()
	if err != nil {
		t.Fatal(err)
	}
	if a, err = Build(ctx, cfg, db, store.NopLogger()); err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	d, err := a.Fleet.Create(ctx, fleet.CreateInput{Name: "Phone", Kind: devices.Phone})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Fleet.Start(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	var rec network.NetRecord
	for deadline := time.Now().Add(40 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if rec, err = a.Network.PeekRecord(ctx, d.ID); err == nil && rec.Applied > 0 && rec.Error == "" {
			c, err := a.Fleet.NetClient(ctx, d.ID)
			if err != nil {
				t.Fatal(err)
			}
			if st, err := c.NetState(ctx); err != nil || st.Generation < rec.Applied {
				t.Fatal(st.Generation, rec.Applied, err)
			}
			return
		}
	}
	t.Fatal("the plan never reached the sidecar", rec.Applied, rec.Error, err)
}

func TestAppliedPlanStaysQuiet(t *testing.T) {
	ctx := context.Background()
	cfg := config.Config{DataDir: t.TempDir(), Listen: ":0"}
	db := filepath.Join(cfg.DataDir, "popcan.db")
	a, err := Build(ctx, cfg, db, store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	err = a.Settings.Set(ctx, "devices.provider", "fake")
	a.Close()
	if err != nil {
		t.Fatal(err)
	}
	if a, err = Build(ctx, cfg, db, store.NopLogger()); err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	d, err := a.Fleet.Create(ctx, fleet.CreateInput{Name: "Phone", Kind: devices.Phone})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Fleet.Start(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	var rec network.NetRecord
	for deadline := time.Now().Add(40 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if rec, err = a.Network.PeekRecord(ctx, d.ID); err == nil && rec.Applied > 0 && rec.Error == "" {
			c, err := a.Fleet.NetClient(ctx, d.ID)
			if err != nil {
				t.Fatal(err)
			}
			if st, err := c.NetState(ctx); err != nil || st.Generation < rec.Applied {
				t.Fatal(st.Generation, rec.Applied, err)
			}
			first := rec.Generation
			time.Sleep(3 * time.Second)
			rec, _ = a.Network.PeekRecord(ctx, d.ID)
			if rec.Generation > first+3 {
				t.Fatalf("the plan is applied again and again: generation %d, then %d", first, rec.Generation)
			}
			return
		}
	}
	t.Fatal("the plan never reached the sidecar", rec.Applied, rec.Error, err)
}

func TestBuiltServerCapturesEveryAppByDefault(t *testing.T) {
	ctx := context.Background()
	cfg := config.Config{DataDir: t.TempDir(), Listen: ":0"}
	db := filepath.Join(cfg.DataDir, "popcan.db")
	a, err := Build(ctx, cfg, db, store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	err = a.Settings.Set(ctx, "devices.provider", "fake")
	a.Close()
	if err != nil {
		t.Fatal(err)
	}
	if a, err = Build(ctx, cfg, db, store.NopLogger()); err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	d, err := a.Fleet.Create(ctx, fleet.CreateInput{Name: "Phone", Kind: devices.Phone})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Fleet.Start(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	captured := func() (int, bool) {
		var st deviceapi.NetState
		if err := a.Fleet.Do(ctx, d.ID, func(c *deviceapi.Client) error {
			var err error
			st, err = c.NetState(ctx)
			return err
		}); err != nil || len(st.Apps) == 0 {
			return 0, false
		}
		for _, app := range st.Apps {
			if !app.Mitm || app.Decrypt != "always" {
				return len(st.Apps), false
			}
		}
		return len(st.Apps), true
	}
	for deadline := time.Now().Add(40 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if n, ok := captured(); ok && a.Network.Capture(ctx, d.ID, "lt.example.app").State == network.CaptureOn {
			if err := a.Settings.Set(ctx, "network.mitm", "false"); err != nil {
				t.Fatal(err)
			}
			for deadline := time.Now().Add(40 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
				if _, on := captured(); !on && a.Network.Capture(ctx, d.ID, "lt.example.app").State == network.CaptureGlobal {
					if a.deviceCA(ctx, d.ID) != nil {
						t.Fatal("devices are made to trust the CA while capture is off")
					}
					return
				}
			}
			t.Fatalf("the switch did not stop capturing %d apps", n)
		}
	}
	n, _ := captured()
	t.Fatal("the fake device never captured every app", n, a.Network.Capture(ctx, d.ID, "lt.example.app"))
}
