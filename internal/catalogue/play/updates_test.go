package play_test

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/catalogue/play"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/store"
)

func (e *env) updates(t *testing.T, st *store.Store) *play.Updates {
	t.Helper()
	u, err := play.NewUpdates(t.Context(), play.UpdateOptions{
		Source: e.src, Queries: st.Q, Now: e.clock, Log: slog.New(slog.DiscardHandler), Pause: time.Millisecond,
		Installed: func(ctx context.Context) ([]deviceapi.Package, error) {
			var out []deviceapi.Package
			err := e.phone.Do(ctx, func(c *deviceapi.Client) error {
				var err error
				out, err = c.AllPackages(ctx, true)
				return err
			})
			return out, err
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func database(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func installed(pkg, installer, signer string, users ...int) deviceapi.Package {
	return deviceapi.Package{Package: pkg, VersionCode: 3, VersionName: "3.0", Installer: installer, Signers: []string{signer}, Enabled: true, Users: users}
}

func (e *env) lookups() int { return e.srv.State().Store.Lookups }

func TestOnlyAppsOfPlayAreAskedAbout(t *testing.T) {
	e := newEnv(t, func(st *deviceapitest.State) {
		st.Packages = append(st.Packages,
			installed("com.example.shop0", deviceapi.PackagePlayStandIn, cert), installed("com.example.shop1", "org.fdroid.fdroid", cert), installed("com.example.shop2", deviceapi.PackagePlayStandIn, other),
			installed("com.example.shop3", deviceapi.PackagePlayStandIn, cert, 10), installed("com.example.unknown", deviceapi.PackagePlayStandIn, cert))
	})
	st := database(t)
	u := e.updates(t, st)
	if err := u.Check(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, x := range u.Updates() {
		got = append(got, x.Package)
		if x.Source != play.ID || x.Version.VersionCode != 7 || !slices.Equal(x.Version.Signers, []string{cert}) {
			t.Errorf("%+v", x)
		}
	}
	if !slices.Equal(got, []string{"com.example.shop0", "com.example.shop2", "com.example.shop3"}) {
		t.Fatal(got)
	}
	if c, err := u.Checked(t.Context()); err != nil || c.Apps != 4 || c.Reason != "" || c.At != e.now.Unix() {
		t.Fatal(c, err)
	}
	if n := u.News("com.example.shop0", 7); len(n) != 1 || n[0].Text != "Fixes." {
		t.Fatal(n)
	}
	asked := e.lookups()
	again := e.updates(t, st)
	if len(again.Updates()) != 3 || len(again.News("com.example.shop3", 7)) != 1 {
		t.Fatal("the updates were lost in a restart")
	}
	for range 3 {
		if err := again.Check(t.Context(), false); err != nil {
			t.Fatal(err)
		}
		if err := again.Check(t.Context(), true); err != nil {
			t.Fatal(err)
		}
	}
	if e.lookups() != asked {
		t.Fatal("Google was asked again at once")
	}
	e.set(func() { e.now = e.now.Add(20 * time.Minute) })
	if err := again.Check(t.Context(), true); err != nil || e.lookups() != asked+1 {
		t.Fatal(err, e.lookups()-asked)
	}
	again.Done("com.example.shop0")
	if _, ok := again.Find("com.example.shop0"); ok {
		t.Fatal("still there")
	}
	e.set(func() { e.why = catalogue.ReasonOff })
	if _, ok := again.Find("com.example.shop3"); ok || len(again.Updates()) != 0 {
		t.Fatal("offered while the store is off")
	}
}

func TestUpdatesAreAskedInBatchesAndSeldomAfterARefusal(t *testing.T) {
	e := newEnv(t, func(st *deviceapitest.State) {
		st.Store.Apps = nil
		for i := range 120 {
			pkg := fmt.Sprintf("com.example.app%03d", i)
			st.Packages = append(st.Packages, installed(pkg, deviceapi.PackagePlayStandIn, cert))
			if i < 3 {
				st.Store.Apps = append(st.Store.Apps, deviceapitest.StoreOffer(pkg, "App", 7, cert))
			}
		}
	})
	u := e.updates(t, database(t))
	if err := u.Check(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if n := e.lookups(); n != 3+3 || len(u.Updates()) != 3 {
		t.Fatal(n, len(u.Updates()))
	}
	e.srv.Update(func(st *deviceapitest.State) { st.Store.Refuse = "rate_limited" })
	e.set(func() { e.now = e.now.Add(30 * time.Hour) })
	if err := u.Check(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if c, err := u.Checked(t.Context()); err != nil || c.Reason != catalogue.ReasonLimited || len(u.Updates()) != 3 {
		t.Fatal(c, err)
	}
	asked := e.lookups()
	for range 5 {
		e.set(func() { e.now = e.now.Add(2 * time.Minute) })
		if err := u.Check(t.Context(), true); err != nil || e.lookups() != asked {
			t.Fatal("the owner's presses went on to Google after it asked for a pause", err)
		}
	}
	e.set(func() { e.now = e.now.Add(5 * time.Hour) })
	if err := u.Check(t.Context(), false); err != nil || e.lookups() != asked {
		t.Fatal(err)
	}
	e.srv.Update(func(st *deviceapitest.State) { st.Store.Refuse = "" })
	e.set(func() { e.now = e.now.Add(2 * time.Hour) })
	if err := u.Check(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if c, err := u.Checked(t.Context()); err != nil || c.Reason != "" {
		t.Fatal(c, err)
	}
}

func TestALookByTheOwnerDoesNotPutOffTheNextWindow(t *testing.T) {
	e := newEnv(t, func(st *deviceapitest.State) {
		st.Packages = append(st.Packages, installed("com.example.shop0", deviceapi.PackagePlayStandIn, cert))
	})
	u := e.updates(t, database(t))
	if err := u.Check(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	e.set(func() { e.now = e.now.Add(11 * time.Hour) })
	asked := e.lookups()
	if err := u.Check(t.Context(), true); err != nil || e.lookups() == asked {
		t.Fatal("the owner's look did not ask", err)
	}
	e.set(func() { e.now = e.now.Add(13 * time.Hour) })
	asked = e.lookups()
	if err := u.Check(t.Context(), false); err != nil || e.lookups() == asked {
		t.Fatal("the next window skipped a day after a look by the owner", err)
	}
}

func TestADailyWindowNeverMissesADay(t *testing.T) {
	e := newEnv(t, func(st *deviceapitest.State) {
		st.Packages = append(st.Packages, installed("com.example.shop0", deviceapi.PackagePlayStandIn, cert))
	})
	u := e.updates(t, database(t))
	for range 20 {
		asked := e.lookups()
		if err := u.Check(t.Context(), false); err != nil || e.lookups() == asked {
			t.Fatal("a look a day after the last one did not ask", err)
		}
		e.set(func() { e.now = e.now.Add(17 * time.Hour) })
		asked = e.lookups()
		if err := u.Check(t.Context(), false); err != nil || e.lookups() != asked {
			t.Fatal("asked again within 17 hours", err)
		}
		e.set(func() { e.now = e.now.Add(7 * time.Hour) })
	}
}
