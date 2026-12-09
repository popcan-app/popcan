package netapply_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/netapply"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

var internetAddr = netip.MustParseAddr("203.0.113.5")

var decryptNotes = traffic.AppPolicy{Device: "d1", Package: "com.example.notes", Mode: traffic.Always, Consent: true}

func (e *env) decides(t *testing.T, uid int) string {
	t.Helper()
	if e.sc.count() == 0 {
		t.Fatal("the sidecar never got a config")
	}
	last := e.sc.last()
	return netplan.NewIndex(&last).Decide(netplan.Conn{UID: uid, Addr: internetAddr, Time: e.now}).Exit
}

type refusingCA struct{ *fakeSidecar }

func (s refusingCA) PutNet(ctx context.Context, c netplan.Sidecar) (netplan.Applied, error) {
	if len(c.Mitm.KeyPEM) > 0 {
		return netplan.Applied{}, errors.New("bad_config")
	}
	return s.fakeSidecar.PutNet(ctx, c)
}

func TestNewChoiceReachesTheSidecarWhenThePlanCannotBeBuilt(t *testing.T) {
	failures := map[string]func(*env, *netapply.Options){
		"egress": func(_ *env, o *netapply.Options) {
			o.Egress = func(context.Context) (netip.Addr, error) { return netip.Addr{}, errors.New("down") }
		},
		"server guard": func(_ *env, o *netapply.Options) {
			o.Guard = func(context.Context) []netip.Prefix { return nil }
		},
		"no guard": func(_ *env, o *netapply.Options) { o.Guard = nil },
		"subnets":  func(e *env, _ *netapply.Options) { e.srv().Handle("net.isolation.state", refused) },
		"uids":     func(e *env, _ *netapply.Options) { e.srv().Handle("net.uids", refused) },
		"ca":       func(e *env, _ *netapply.Options) { e.srv().Handle("ca.list", refused) },
		"put": func(e *env, o *netapply.Options) {
			o.Sidecar = func(context.Context, string) (netplan.Client, error) { return refusingCA{e.sc}, nil }
		},
	}
	for name, fail := range failures {
		for _, choice := range []string{routing.ExitBlock, "vpn"} {
			t.Run(name+"/"+choice, func(t *testing.T) {
				e := newEnv(t, allFeatures, []deviceapi.NetUID{tvApp, notesApp}, kernel)
				ex := e.exit(t)
				ctx := context.Background()
				e.apply(t)
				if got := e.decides(t, tvApp.UID); got != routing.ExitDirect {
					t.Fatal(got)
				}
				want := choice
				if choice == "vpn" {
					want = ex
				}
				e.choose(t, "com.example.tv", want)
				if err := e.n.SetPolicy(ctx, decryptNotes); err != nil {
					t.Fatal(err)
				}
				o := e.o
				fail(e, &o)
				a := netapply.New(o)
				for range 3 {
					_ = a.Apply(ctx, "d1")
				}
				if got := e.decides(t, tvApp.UID); got != want && got != routing.ExitBlock {
					t.Fatalf("sidecar sends the newly %s app %s", choice, got)
				}
				if r := e.net().Routes(); name != "uids" && r[tvApp.UID] != netplan.RouteID {
					t.Fatal("app direct on the device", r)
				}
			})
		}
	}
}

func TestDegradedConfigKeepsTheLastGuardAndEgress(t *testing.T) {
	e := newEnv(t, allFeatures, []deviceapi.NetUID{tvApp, notesApp}, kernel)
	e.net().SetSubnets("172.31.0.0/16")
	ex := e.exit(t)
	e.apply(t)
	full := e.sc.last()
	e.choose(t, "com.example.tv", ex)
	o := e.o
	o.Egress = func(context.Context) (netip.Addr, error) { return netip.Addr{}, errors.New("down") }
	o.Guard = func(context.Context) []netip.Prefix { return nil }
	e.srv().Handle("net.isolation.state", refused)
	a := netapply.New(o)
	if err := a.Apply(context.Background(), "d1"); err == nil {
		t.Fatal("no error")
	}
	got := e.sc.last()
	if got.Generation == full.Generation {
		t.Fatal("nothing pushed")
	}
	if got.Egress != full.Egress {
		t.Fatal("egress lost", got.Egress.Addr)
	}
	for _, p := range full.Guard {
		if !got.Guarded(p.Addr()) {
			t.Fatal("guard shrank", got.Guard, full.Guard)
		}
	}
	if d := e.decides(t, tvApp.UID); d != ex {
		t.Fatal(d)
	}
	if d := e.decides(t, notesApp.UID); d != routing.ExitDirect {
		t.Fatal("an unrelated app is cut", d)
	}
}

func TestUnchangedPolicyLeavesTheSidecarAlone(t *testing.T) {
	e := newEnv(t, allFeatures, []deviceapi.NetUID{tvApp, notesApp}, kernel)
	e.choose(t, "com.example.tv", routing.ExitBlock)
	e.apply(t)
	before := e.sc.count()
	o := e.o
	o.Guard = nil
	e.srv().Handle("net.uids", refused)
	a := netapply.New(o)
	_ = a.Apply(context.Background(), "d1")
	if e.sc.count() != before {
		t.Fatal("a sidecar that holds the current policy got another config", e.decides(t, notesApp.UID))
	}
}

type hangingLists struct {
	*fakeSidecar
	entered chan struct{}
}

func (s hangingLists) PutBlocklist(ctx context.Context, _ netplan.BlocklistRef, _ io.Reader) error {
	s.entered <- struct{}{}
	<-ctx.Done()
	return ctx.Err()
}

func blockAds(t *testing.T, e *env) {
	t.Helper()
	ctx := context.Background()
	body := []byte("ads.example.com\n")
	h := sha256.Sum256(body)
	if err := e.n.RecordBlocklist(ctx, "ads", hex.EncodeToString(h[:]), 1); err != nil {
		t.Fatal(err)
	}
	dns := routing.DefaultDNS()
	dns.Blocks.Ads = true
	if _, err := e.n.SetDNSSettings(ctx, dns, false, nil); err != nil {
		t.Fatal(err)
	}
	e.o.Blocklists = lists{"ads": body}
}

func TestRulesGoBeforeBlockLists(t *testing.T) {
	e := newEnv(t, allFeatures, []deviceapi.NetUID{tvApp, notesApp}, kernel)
	blockAds(t, e)
	sc := hangingLists{e.sc, make(chan struct{})}
	e.o.Sidecar = func(context.Context, string) (netplan.Client, error) { return sc, nil }
	a := netapply.New(e.o)
	e.choose(t, "com.example.tv", routing.ExitBlock)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.Apply(ctx, "d1") }()
	<-sc.entered
	got := ""
	if e.sc.count() > 0 {
		got = e.decides(t, tvApp.UID)
	}
	cancel()
	<-done
	if got != routing.ExitBlock {
		t.Fatal("a block waits for a block list upload", got)
	}
}

func TestNewChangeEndsAHangingUpload(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, allFeatures, []deviceapi.NetUID{tvApp, notesApp}, kernel)
		blockAds(t, e)
		sc := hangingLists{e.sc, make(chan struct{}, 64)}
		e.o.Sidecar = func(context.Context, string) (netplan.Client, error) { return sc, nil }
		e.o.Now = nil
		a := netapply.New(e.o)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { a.Run(ctx); close(done) }()
		defer func() { cancel(); <-done; synctest.Wait() }()
		<-sc.entered
		synctest.Wait()
		e.choose(t, "com.example.notes", routing.ExitBlock)
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if got := e.decides(t, notesApp.UID); got != routing.ExitBlock {
			t.Fatal("a new block waits for a hanging upload", got)
		}
		if r := e.net().Routes(); r[notesApp.UID] != netplan.RouteID {
			t.Fatal(r)
		}
	})
}

func TestNewChangeDoesNotWaitForOtherDevicesLists(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, allFeatures, []deviceapi.NetUID{tvApp, notesApp}, kernel)
		blockAds(t, e)
		e.o.Now = nil
		a := netapply.New(e.o)
		release := netapply.HoldListSlots(a, netapply.MaxParallel)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { a.Run(ctx); close(done) }()
		defer func() { cancel(); <-done; synctest.Wait() }()
		time.Sleep(6 * time.Second)
		synctest.Wait()
		if e.sc.count() == 0 {
			t.Fatal("no first push")
		}
		e.choose(t, "com.example.notes", routing.ExitBlock)
		time.Sleep(10 * time.Second)
		synctest.Wait()
		got := e.decides(t, notesApp.UID)
		route := e.net().Routes()[notesApp.UID]
		release()
		time.Sleep(3 * time.Second)
		synctest.Wait()
		if got != routing.ExitBlock || route != netplan.RouteID {
			t.Errorf("a new block waited for other devices' uploads: sidecar %s, device route %s", got, route)
		}
	})
}
