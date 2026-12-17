package appinstall

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/apphistory"
	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/catalogue/play"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/fleet"
)

const shopApp = "com.example.shop"

var (
	shopCert = strings.Repeat("ab", 32)
	evilCert = strings.Repeat("cd", 32)
	agent    = By{Kind: apphistory.KindAgent, Actor: "chat", Label: "Popcan"}
)

func storeEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	e.phone(func(s *deviceapitest.State) {
		s.Features = append(s.Features, deviceapi.FeatureServices, deviceapi.FeatureStore, deviceapi.FeaturePackageUsers)
		s.Services.Store, s.Store.Mode = true, deviceapi.StoreAnonymous
		s.Profiles = []deviceapi.AndroidProfile{{User: 0}, {User: 10}}
		s.Store.Apps = []map[string]any{deviceapitest.StoreOffer(shopApp, "Shop", 7, shopCert)}
	})
	e.restart()
	e.sources["play"] = play.New(play.Options{Phone: e.m, Ready: func(context.Context) catalogue.Reason { return "" }, Now: time.Now, Poll: 5 * time.Millisecond})
	return e
}

func (e *env) phone(f func(*deviceapitest.State)) { e.p.Device(fleet.PhoneID).Update(f) }

func (e *env) state() deviceapitest.State {
	var out deviceapitest.State
	e.phone(func(s *deviceapitest.State) { out = *s; out.Store.Installs = slices.Clone(s.Store.Installs) })
	return out
}

// restart makes the server see the features the phone has now.
func (e *env) restart() {
	e.Helper()
	_ = e.m.Close()
	e.m = fleet.New(fleet.Options{Provider: e.p, Queries: e.st.Q})
	e.start()
	e.s = e.service()
}

func (e *env) order(by By, how How) AppJob {
	e.Helper()
	j, err := e.s.Install(e.Context(), "play", shopApp, shopApp, "Shop", catalogue.Version{Code: 7, Name: "7.0", Signers: []string{shopCert}}, by, how)
	if err != nil {
		e.Fatal(err)
	}
	return j
}

func (e *env) until(what string, ok func() bool) {
	e.Helper()
	for range 600 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.Fatal("never: " + what)
}

func (e *env) pkg(name string) *deviceapi.Package {
	s := e.state()
	if i := slices.IndexFunc(s.Packages, func(p deviceapi.Package) bool { return p.Package == name }); i >= 0 {
		return &s.Packages[i]
	}
	return nil
}

func (e *env) inBackground() chan struct{} {
	done := make(chan struct{})
	go func() { e.s.Pass(e.Context()); close(done) }()
	return done
}

func TestTheStoreOfThePhoneInstalls(t *testing.T) {
	e := storeEnv(t)
	j := e.order(owner, How{Permissions: map[string]string{"camera": "deny"}})
	e.s.Pass(t.Context())
	if j = e.job(j.ID); j.Status != Done || !slices.Equal(j.Users, []int{0}) {
		t.Fatalf("%+v", j)
	}
	if !slices.Contains(e.log, "permit "+shopApp+" camera deny") || !slices.Contains(e.log, "history owner installed "+shopApp+" 7.0") {
		t.Fatal(e.log)
	}
	if in := e.state().Store.Installs; len(in) != 1 || !*in[0].Grant || in[0].ID != j.ID {
		t.Fatalf("%+v", in)
	}
}

func TestAnAppForOneProfileOnly(t *testing.T) {
	e := storeEnv(t)
	j := e.order(owner, How{Users: []int{10}, Permissions: map[string]string{"camera": "deny"}})
	e.s.Pass(t.Context())
	if j = e.job(j.ID); j.Status != Done {
		t.Fatalf("%+v", j)
	}
	if p := e.pkg(shopApp); p.In(0) || !p.In(10) || slices.ContainsFunc(e.log, func(l string) bool { return strings.HasPrefix(l, "permit") }) {
		t.Fatalf("%+v %v", p, e.log)
	}
	j = e.order(owner, How{})
	e.s.Pass(t.Context())
	if j = e.job(j.ID); j.Status != Done || j.Reason != "" || !e.pkg(shopApp).In(0) {
		t.Fatalf("%+v", j)
	}
	j = e.order(owner, How{Users: []int{0, 10}})
	e.s.Pass(t.Context())
	if j = e.job(j.ID); j.Reason != "already" {
		t.Fatalf("%+v", j)
	}
	j = e.order(owner, How{Users: []int{12}})
	e.s.Pass(t.Context())
	if j = e.job(j.ID); j.Status != Failed {
		t.Fatalf("%+v", j)
	}
	e.sources["files"] = &shop{}
	if _, err := e.s.Install(t.Context(), "files", "x", notes, "", catalogue.Version{Code: 3}, owner, How{Users: []int{10}}); err == nil {
		t.Fatal("a file went into a profile")
	}
}

func TestWhatAnAgentInstallsGetsNoPermissionsByItself(t *testing.T) {
	e := storeEnv(t)
	e.order(agent, How{Held: true})
	e.s.Pass(t.Context())
	e.phone(func(s *deviceapitest.State) { s.Store.Apps[0]["versionCode"] = int64(8) })
	e.offerStore(8)
	if _, err := e.s.Update(t.Context(), shopApp, owner); err != nil {
		t.Fatal(err)
	}
	e.s.Pass(t.Context())
	if e.pkg(shopApp).VersionCode != 8 {
		t.Fatal("not updated")
	}
	e.phone(func(s *deviceapitest.State) { s.Store.Apps[0]["versionCode"] = int64(9) })
	if _, err := e.s.Install(t.Context(), "play", shopApp, shopApp, "Shop", catalogue.Version{Code: 9, Signers: []string{shopCert}}, owner, How{}); err != nil {
		t.Fatal(err)
	}
	e.s.Pass(t.Context())
	var grants []bool
	for _, x := range e.state().Store.Installs {
		grants = append(grants, *x.Grant)
	}
	if !slices.Equal(grants, []bool{false, false, true}) {
		t.Fatal(grants)
	}
}

func (e *env) offerStore(code int64) {
	e.u.all[shopApp] = appupdates.Update{Package: shopApp, InstalledCode: 7, Source: "play", Version: appupdates.Version{Package: shopApp, VersionCode: code, VersionName: "8.0", Signers: []string{shopCert}}}
}

func TestAnAppNeverChangesItsSourceByItself(t *testing.T) {
	e := storeEnv(t)
	e.order(owner, How{})
	e.s.Pass(t.Context())
	e.u.all[shopApp] = appupdates.Update{Package: shopApp, InstalledCode: 7, Source: "src", Version: appupdates.Version{Package: shopApp, VersionCode: 8, SHA256: sum("x"), Size: 1}}
	j, err := e.s.Update(t.Context(), shopApp, owner)
	if err != nil {
		t.Fatal(err)
	}
	e.s.Pass(t.Context())
	if j = e.job(j.ID); j.Reason != "other-source" {
		t.Fatalf("%+v", j)
	}
	e.u.all[notes] = appupdates.Update{Package: notes, InstalledCode: 2, Source: "play", Version: appupdates.Version{Package: notes, VersionCode: 8}}
	if j, err = e.s.Update(t.Context(), notes, owner); err != nil {
		t.Fatal(err)
	}
	e.s.Pass(t.Context())
	if j = e.job(j.ID); j.Reason != "other-source" || e.installed(notes) != 2 {
		t.Fatalf("%+v", j)
	}
}

func TestAnotherSignerIsRefused(t *testing.T) {
	e := storeEnv(t)
	e.phone(func(s *deviceapitest.State) { s.Store.Apps[0]["certSha256"] = []string{evilCert} })
	j := e.order(owner, How{})
	e.s.Pass(t.Context())
	if j = e.job(j.ID); j.Status != Failed || j.Reason != "signature" || e.pkg(shopApp) != nil {
		t.Fatalf("%+v", j)
	}
}

func TestADownloadOfTheStoreWaitsForTheOwner(t *testing.T) {
	e := storeEnv(t)
	e.phone(func(s *deviceapitest.State) {
		s.Packages = append(s.Packages, deviceapi.Package{Package: shopApp, VersionCode: 5, Installer: deviceapi.PackagePlayStandIn, Signers: []string{shopCert}, Enabled: true})
		s.Store.Hold = deviceapi.StageDownloading
	})
	j := e.order(owner, How{})
	done := e.inBackground()
	e.until("downloading", func() bool {
		a, _, _ := e.s.Jobs(t.Context())
		return len(a) == 1 && a[0].Received == 400 && a[0].Size == 1000
	})
	if !e.s.Installing(shopApp) {
		t.Fatal("agents may go in")
	}
	by := Owner
	e.user.Store(&by)
	<-done
	if j = e.job(j.ID); j.Status != Waiting || j.Reason != Owner || e.pkg(shopApp).VersionCode != 5 {
		t.Fatalf("%+v", j)
	}
}

func TestCancellingAnInstallOfTheStore(t *testing.T) {
	e := storeEnv(t)
	e.phone(func(s *deviceapitest.State) { s.Store.Hold = deviceapi.StageDownloading })
	j := e.order(owner, How{})
	done := e.inBackground()
	e.until("downloading", func() bool { return len(e.state().Store.Installs) == 1 })
	e.until("shown", func() bool { return e.job(j.ID).Status == Downloading })
	if err := e.s.Cancel(t.Context(), j.ID); err != nil {
		t.Fatal(err)
	}
	<-done
	if j = e.job(j.ID); j.Status != Cancelled || e.state().Store.Installs[0].Code != "cancelled" || len(e.log) != 0 {
		t.Fatalf("%+v %v", j, e.log)
	}
	e.phone(func(s *deviceapitest.State) { s.Store.Hold = deviceapi.StageCommitting })
	j = e.order(owner, How{})
	done = e.inBackground()
	e.until("installing", func() bool { return e.job(j.ID).Status == Installing })
	if err := e.s.Cancel(t.Context(), j.ID); err == nil {
		t.Fatal("cancelled what Android has")
	}
	e.p.Device(fleet.PhoneID).StoreFinish(j.ID)
	<-done
	if j = e.job(j.ID); j.Status != Done {
		t.Fatalf("%+v", j)
	}
}

func TestAnAppThatCameInSpiteOfACancelIsInTheHistory(t *testing.T) {
	e := storeEnv(t)
	j := e.order(agent, How{Held: true})
	r, err := e.st.Q.AppJobGet(t.Context(), j.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.s.Cancel(t.Context(), j.ID); err != nil {
		t.Fatal(err)
	}
	e.s.finish(t.Context(), r, true, nil)
	if j = e.job(j.ID); j.Status != Done || !slices.Contains(e.log, "history agent installed "+shopApp+" 7.0") {
		t.Fatalf("%+v %v", j, e.log)
	}
}

func TestAnInstallOfTheStoreSurvivesARestartOfTheServer(t *testing.T) {
	for _, ended := range []bool{false, true} {
		e := storeEnv(t)
		e.phone(func(s *deviceapitest.State) { s.Store.Hold = deviceapi.StageDownloading })
		j := e.order(owner, How{Permissions: map[string]string{"camera": "deny"}})
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { e.s.Run(ctx); close(done) }()
		e.until("downloading", func() bool { return e.job(j.ID).Status == Downloading && len(e.state().Store.Installs) == 1 })
		stop()
		<-done
		phone := e.p.Device(fleet.PhoneID)
		if ended {
			phone.StoreFinish(j.ID)
		}
		e.restart()
		if err := e.st.Q.AppJobResume(t.Context()); err != nil {
			t.Fatal(err)
		}
		finished := e.inBackground()
		if !ended {
			e.until("downloading again", func() bool { return e.job(j.ID).Status == Downloading })
			phone.StoreFinish(j.ID)
		}
		<-finished
		if j = e.job(j.ID); j.Status != Done || j.Reason != "" || len(e.state().Store.Installs) != 1 || !slices.Contains(e.log, "permit "+shopApp+" camera deny") || !slices.Contains(e.log, "history owner installed "+shopApp+" 7.0") {
			t.Fatalf("%v: %+v %v", ended, j, e.log)
		}
	}
}

func TestAPhoneThatForgotAnInstallGetsItAgain(t *testing.T) {
	e := storeEnv(t)
	e.phone(func(s *deviceapitest.State) { s.Store.Hold = deviceapi.StageDownloading })
	j := e.order(owner, How{})
	done := e.inBackground()
	e.until("downloading", func() bool { return len(e.state().Store.Installs) == 1 })
	e.phone(func(s *deviceapitest.State) { s.Store.Installs, s.Store.Hold = nil, "" })
	<-done
	if got := e.job(j.ID); got.Status != Waiting && got.Status != Done {
		t.Fatalf("%+v", got)
	}
	e.s.Pass(t.Context())
	if j = e.job(j.ID); j.Status != Done {
		t.Fatalf("%+v", j)
	}
}

func TestAnAppThatCameWithAFailureIsTold(t *testing.T) {
	e := storeEnv(t)
	e.phone(func(s *deviceapitest.State) { s.Store.Late = map[string]string{shopApp: "storage"} })
	var told []AppJob
	e.s.o.Brought = func(_ context.Context, j AppJob) { told = append(told, j) }
	j := e.order(agent, How{Held: true})
	e.s.Pass(t.Context())
	if j = e.job(j.ID); j.Status != Failed || j.Reason != "storage" || e.pkg(shopApp) == nil {
		t.Fatalf("%+v", j)
	}
	if n, err := e.st.Q.AppHeldCount(t.Context(), shopApp); err != nil || n != 1 || len(told) != 1 {
		t.Fatal("the owner did not hear of an app that is on the phone, or its update gets permissions", n, err, told)
	}

	e = storeEnv(t)
	e.phone(func(s *deviceapitest.State) { s.Store.Late = map[string]string{shopApp: "storage"} })
	e.order(owner, How{Permissions: map[string]string{"camera": "deny"}})
	e.s.Pass(t.Context())
	if !slices.Contains(e.log, "permit "+shopApp+" camera deny") {
		t.Fatal("the owner's choice was lost", e.log)
	}
}

func TestNightsLeaveAStoreThatCannotInstallAlone(t *testing.T) {
	e := storeEnv(t)
	e.order(owner, How{})
	e.s.Pass(t.Context())
	e.offerStore(8)
	e.auto, e.quiet = true, true
	e.phone(func(s *deviceapitest.State) { s.Store.Mode = "" })
	e.sources["play"] = play.New(play.Options{Phone: e.m, Ready: func(context.Context) catalogue.Reason { return "" }, Now: time.Now, Poll: 5 * time.Millisecond})
	e.s.Pass(t.Context())
	if _, last, _ := e.s.Jobs(t.Context()); len(last) != 1 {
		t.Fatalf("%+v", last)
	}
	e.phone(func(s *deviceapitest.State) {
		s.Store.Mode, s.Store.Apps[0]["versionCode"], s.Store.Apps[0]["certSha256"] = deviceapi.StoreAnonymous, int64(8), []string{evilCert}
	})
	e.sources["play"] = play.New(play.Options{Phone: e.m, Ready: func(context.Context) catalogue.Reason { return "" }, Now: time.Now, Poll: 5 * time.Millisecond})
	for range 3 {
		e.now = e.now.Add(25 * time.Hour)
		e.s.Pass(t.Context())
	}
	if _, last, _ := e.s.Jobs(t.Context()); len(last) != 2 || last[0].Reason != "signature" {
		t.Fatalf("a version of another signer is downloaded every night: %+v", last)
	}
}

func TestTheDailyLimitHoldsAtOnce(t *testing.T) {
	e := storeEnv(t)
	var wait sync.WaitGroup
	var in atomic.Int32
	for i := range 3 * NewADay {
		wait.Go(func() {
			pkg := fmt.Sprintf("com.example.many%d", i)
			_, err := e.s.Install(t.Context(), "play", pkg, pkg, "", catalogue.Version{Code: 1}, agent, How{Held: true, New: true})
			switch {
			case err == nil:
				in.Add(1)
			case !errors.Is(err, ErrDaily):
				t.Error(err)
			}
		})
	}
	wait.Wait()
	if in.Load() != NewADay {
		t.Fatal(in.Load())
	}
	if _, err := e.s.Install(t.Context(), "play", shopApp, shopApp, "", catalogue.Version{Code: 1}, owner, How{New: true}); err != nil {
		t.Fatal(err)
	}
}
