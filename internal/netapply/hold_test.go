package netapply_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/netip"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/netapply"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

var (
	tvApp    = deviceapi.NetUID{UID: 10100, Packages: []string{"com.example.tv"}}
	chatApp  = deviceapi.NetUID{UID: 10101, Packages: []string{"com.example.chat"}}
	notesApp = deviceapi.NetUID{UID: 10102, Packages: []string{"com.example.notes"}}
)

func refused(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "internal"} }

func TestReinstalledAppForgetsItsOldDirectChoice(t *testing.T) {
	protect := map[string]func(*testing.T, *env){
		"block": func(t *testing.T, e *env) { e.choose(t, "com.example.tv", routing.ExitBlock) },
		"vpn":   func(t *testing.T, e *env) { e.choose(t, "com.example.tv", e.exit(t)) },
		"default": func(t *testing.T, e *env) {
			e.choose(t, "com.example.notes", routing.ExitDirect)
			if _, err := e.n.SetRules(context.Background(), routing.Rules{Default: e.exit(t)}, 0); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, f := range protect {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, allFeatures, []deviceapi.NetUID{tvApp, chatApp, notesApp}, kernel)
			e.choose(t, "com.example.chat", routing.ExitBlock)
			e.apply(t)
			e.net().Remove(tvApp.UID)
			e.a.UIDs("d1", []byte(`{"added":[],"removed":[10100]}`))
			from := len(e.net().Steps())
			f(t, e)
			e.apply(t)
			neverDirect(t, e.net(), from-1, chatApp.UID)
			if r := e.net().Routes(); r[notesApp.UID] != deviceapitest.RouteDirect {
				t.Fatal("unprotected app not direct again", r)
			}
			e.net().Install(deviceapi.NetUID{UID: 10200, Packages: []string{"com.example.tv"}})
			neverDirect(t, e.net(), 0, 10200)
			before := len(e.srv().Calls())
			e.a.Force("d1")
			e.apply(t)
			if slices.Contains(e.srv().Calls()[before:], "net.apps.clear") {
				t.Fatal("choices cleared again without a reason")
			}
		})
	}
}

func TestOldDirectChoiceStaysWhileNothingProtectsTheApp(t *testing.T) {
	e := newEnv(t, allFeatures, []deviceapi.NetUID{tvApp, chatApp}, kernel)
	e.apply(t)
	e.net().Remove(tvApp.UID)
	e.a.UIDs("d1", []byte(`{"added":[],"removed":[10100]}`))
	e.choose(t, "com.example.chat", routing.ExitBlock)
	e.choose(t, "com.example.pending", routing.ExitBlock)
	e.apply(t)
	if slices.Contains(e.srv().Calls(), "net.apps.clear") {
		t.Fatal("choices cleared for an app nothing protects")
	}
}

func TestPackageJoiningASharedUIDIsRoutedOnItsEvent(t *testing.T) {
	shared := deviceapi.NetUID{UID: 10110, Packages: []string{"com.example.a"}, SharedUserID: "com.example.shared"}
	e := newEnv(t, allFeatures, []deviceapi.NetUID{shared, notesApp}, kernel)
	e.choose(t, "com.example.b", routing.ExitBlock)
	e.apply(t)
	if r := e.net().Routes(); r[shared.UID] != deviceapitest.RouteDirect || e.net().Default() != netplan.RouteID {
		t.Fatal(r)
	}
	joined := shared
	joined.Packages = []string{"com.example.a", "com.example.b"}
	e.net().Install(joined)
	e.a.UIDs("d1", []byte(`{"added":[{"uid":10110,"packages":["com.example.a","com.example.b"]}],"removed":[]}`))
	from := len(e.net().Steps())
	e.apply(t)
	neverDirect(t, e.net(), from, shared.UID)
	if r := e.net().Routes(); r[shared.UID] != netplan.RouteID || r[notesApp.UID] != deviceapitest.RouteDirect {
		t.Fatal(r)
	}
	if got := e.decides(t, shared.UID); got != routing.ExitBlock {
		t.Fatal(got)
	}
}

func TestEveryFailureBeforeSteeringStillProtects(t *testing.T) {
	down := errors.New("down")
	cases := map[string]struct {
		code  string
		setup func(*env, *netapply.Options)
	}{
		"sidecar": {"sidecar", func(_ *env, o *netapply.Options) {
			o.Sidecar = func(context.Context, string) (netplan.Client, error) { return nil, down }
		}},
		"push": {"sidecar", func(e *env, _ *netapply.Options) { e.sc.fail = true }},
		"egress": {"egress", func(_ *env, o *netapply.Options) {
			o.Egress = func(context.Context) (netip.Addr, error) { return netip.Addr{}, down }
		}},
		"guard":     {"guard", func(_ *env, o *netapply.Options) { o.Guard = nil }},
		"subnets":   {"net.uids:internal", func(e *env, _ *netapply.Options) { e.srv().Handle("net.isolation.state", refused) }},
		"isolation": {"net.isolation.set:internal", func(e *env, _ *netapply.Options) { e.srv().Handle("net.isolation.set", refused) }},
		"ca":        {"ca.list:internal", func(e *env, _ *netapply.Options) { e.srv().Handle("ca.list", refused) }},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, allFeatures, []deviceapi.NetUID{tvApp, chatApp, notesApp}, kernel)
			ctx := context.Background()
			e.choose(t, "com.example.chat", routing.ExitBlock)
			e.apply(t)
			e.choose(t, "com.example.chat", routing.ExitDirect)
			e.choose(t, "com.example.tv", routing.ExitBlock)
			e.choose(t, "com.example.pending", routing.ExitBlock)
			if err := e.n.SetPolicy(ctx, traffic.AppPolicy{Device: "d1", Package: "com.example.notes", Mode: traffic.Always, Consent: true}); err != nil {
				t.Fatal(err)
			}
			o := e.o
			c.setup(e, &o)
			a := netapply.New(o)
			if err := a.Apply(ctx, "d1"); err == nil {
				t.Fatal("no error")
			}
			if st, _ := a.Status(ctx, "d1"); st.Error != c.code {
				t.Fatal(st.Error)
			}
			r := e.net().Routes()
			if r[tvApp.UID] != netplan.RouteID || e.net().Default() != netplan.RouteID {
				t.Fatal("newly protected app is direct", r)
			}
			if r[chatApp.UID] != netplan.RouteID {
				t.Fatal("an app was loosened though the apply failed", r)
			}
			if r[notesApp.UID] != deviceapitest.RouteDirect {
				t.Fatal("an app nothing protects was steered", r)
			}
			before := len(e.srv().Calls())
			_ = a.Apply(ctx, "d1")
			for _, m := range e.srv().Calls()[before:] {
				if m == "net.default.set" || m == "net.apps.set" || m == "net.apps.clear" {
					t.Fatal("a retry sent what the device already has", m)
				}
			}
		})
	}
}

func TestFailedApplyOnAFreshDeviceKeepsOthersDirect(t *testing.T) {
	e := newEnv(t, allFeatures, []deviceapi.NetUID{tvApp, notesApp}, kernel)
	e.choose(t, "com.example.tv", routing.ExitBlock)
	e.choose(t, "com.example.pending", routing.ExitBlock)
	e.sc.fail = true
	if err := e.a.Apply(context.Background(), "d1"); err == nil {
		t.Fatal("no error")
	}
	if r := e.net().Routes(); r[tvApp.UID] != netplan.RouteID || r[notesApp.UID] != deviceapitest.RouteDirect || e.net().Default() != netplan.RouteID {
		t.Fatal(r, e.net().Default())
	}
}

func TestClearDuringAFailureKeepsEveryOtherChoice(t *testing.T) {
	e := newEnv(t, allFeatures, []deviceapi.NetUID{tvApp, chatApp, notesApp}, kernel)
	ctx := context.Background()
	e.choose(t, "com.example.chat", routing.ExitBlock)
	if err := e.n.SetPolicy(ctx, traffic.AppPolicy{Device: "d1", Package: "com.example.notes", Mode: traffic.Task, Consent: true}); err != nil {
		t.Fatal(err)
	}
	e.apply(t)
	e.net().Remove(tvApp.UID)
	e.a.UIDs("d1", []byte(`{"added":[],"removed":[10100]}`))
	e.choose(t, "com.example.tv", routing.ExitBlock)
	e.choose(t, "com.example.chat", routing.ExitDirect)
	e.sc.fail = true
	from := len(e.net().Steps())
	if err := e.a.Apply(ctx, "d1"); err == nil {
		t.Fatal("no error")
	}
	neverDirect(t, e.net(), from, chatApp.UID)
	c := e.srv().State().NetChoices["com.example.notes"]
	if c.Mitm == nil || !*c.Mitm || c.Decrypt == nil || *c.Decrypt != "window" || c.Route == nil || *c.Route != deviceapitest.RouteDirect {
		t.Fatal("decryption choice lost", c)
	}
	e.net().Install(deviceapi.NetUID{UID: 10200, Packages: []string{"com.example.tv"}})
	neverDirect(t, e.net(), from, 10200)
}

type slowSidecar struct {
	*fakeSidecar
	entered chan struct{}
	release chan struct{}
}

func (s slowSidecar) NetState(ctx context.Context) (netplan.State, error) {
	s.entered <- struct{}{}
	<-s.release
	return s.fakeSidecar.NetState(ctx)
}

func TestAppIsProtectedWhileTheSidecarIsSlow(t *testing.T) {
	e := newEnv(t, allFeatures, []deviceapi.NetUID{tvApp}, kernel)
	sc := slowSidecar{e.sc, make(chan struct{}), make(chan struct{})}
	e.o.Sidecar = func(context.Context, string) (netplan.Client, error) { return sc, nil }
	a := netapply.New(e.o)
	e.choose(t, "com.example.tv", routing.ExitBlock)
	done := make(chan error, 1)
	go func() { done <- a.Apply(context.Background(), "d1") }()
	<-sc.entered
	r := e.net().Routes()
	close(sc.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if r[tvApp.UID] != netplan.RouteID {
		t.Fatal("direct until the sidecar answers", r)
	}
}

type refusingLists struct{ *fakeSidecar }

func (refusingLists) PutBlocklist(context.Context, netplan.BlocklistRef, io.Reader) error {
	return errors.New("upload")
}

func TestFailedBlocklistUploadStillSteers(t *testing.T) {
	e := newEnv(t, allFeatures, []deviceapi.NetUID{tvApp, chatApp}, kernel)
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
	old := netplan.BlocklistRef{ID: "ads", SHA256: hex.EncodeToString(make([]byte, 32))}
	e.sc.state.Blocklists = []netplan.BlocklistRef{old}
	e.choose(t, "com.example.tv", routing.ExitBlock)
	e.o.Blocklists = lists{"ads": body}
	e.o.Sidecar = func(context.Context, string) (netplan.Client, error) { return refusingLists{e.sc}, nil }
	a := netapply.New(e.o)
	if err := a.Apply(ctx, "d1"); err == nil {
		t.Fatal("no error")
	}
	if r := e.net().Routes(); r[tvApp.UID] != netplan.RouteID || r[chatApp.UID] != deviceapitest.RouteDirect || e.sc.count() != 1 {
		t.Fatal(r, e.sc.count())
	}
	if !slices.Equal(e.sc.last().DNS.Blocklists, []netplan.BlocklistRef{old}) {
		t.Fatal("the list the sidecar still has was dropped", e.sc.last().DNS.Blocklists)
	}
	if st, _ := a.Status(ctx, "d1"); st.Error != "blocklist" || st.Applied != st.Generation || !slices.Contains(st.Warnings, netapply.WarnBlocklist) {
		t.Fatal(st)
	}
}

type bootingFleet struct {
	*fakeFleet
	answers time.Time
	slow    time.Duration
}

func (f bootingFleet) List(ctx context.Context) ([]fleet.Device, error) {
	list, err := f.fakeFleet.List(ctx)
	for i := range list {
		list[i].State = devices.Running
		if time.Now().Before(f.answers.Add(f.slow)) {
			list[i].Connected, list[i].Features = false, []string{}
		}
	}
	return list, err
}

func (f bootingFleet) Do(ctx context.Context, id string, fn func(*deviceapi.Client) error) error {
	if time.Now().Before(f.answers) {
		return errors.New("booting")
	}
	return f.fakeFleet.Do(ctx, id, fn)
}

func (f bootingFleet) Subscribe(ctx context.Context, id string) (<-chan deviceapi.Event, func(), error) {
	select {
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	case <-time.After(20 * time.Second):
		return nil, nil, errors.New("unavailable")
	case <-time.After(time.Until(f.answers.Add(f.slow))):
		return f.fakeFleet.Subscribe(ctx, id)
	}
}

func TestNewDeviceIsAppliedAsSoonAsItAnswers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, allFeatures, []deviceapi.NetUID{tvApp}, kernel)
		if _, err := e.n.SetRules(context.Background(), routing.Rules{Default: e.exit(t)}, 0); err != nil {
			t.Fatal(err)
		}
		f := bootingFleet{fakeFleet: e.fleet, answers: time.Now().Add(41 * time.Second), slow: 25 * time.Second}
		e.o.Fleet, e.o.Now = f, nil
		a := netapply.New(e.o)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { a.Run(ctx); close(done) }()
		defer func() { cancel(); <-done; synctest.Wait() }()
		time.Sleep(time.Until(f.answers))
		time.Sleep(1100 * time.Millisecond)
		synctest.Wait()
		if r := e.net().Routes(); r[tvApp.UID] != netplan.RouteID || e.net().Default() != netplan.RouteID || e.sc.count() == 0 {
			t.Fatal("device answers and is still direct", r)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		before := e.sc.count()
		e.choose(t, "com.example.chat", routing.ExitBlock)
		time.Sleep(time.Second)
		synctest.Wait()
		if e.sc.count() != before+1 {
			t.Fatal("changes are not followed after the boot", before, e.sc.count())
		}
	})
}
