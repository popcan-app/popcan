package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/upkeep"
)

func TestServiceTimeDexopt(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t, withUpkeepPoll(time.Millisecond))
	ctx := t.Context()
	out, err := e.a.upkeepDexopt(ctx)
	if err != nil || out.Status != upkeep.Skipped || out.Code != codeNoSupport || e.dev.State().Dexopts != 0 {
		t.Fatalf("an image without the method: %+v %v", out, err)
	}
	e.dev.Update(func(s *deviceapitest.State) { s.Features = append(s.Features, deviceapi.FeatureDexopt) })
	if err := e.a.Fleet.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if out, err := e.a.upkeepDexopt(ctx); err != nil || out.Code != codePhoneOff {
		t.Fatalf("phone off: %+v %v", out, err)
	}
	if err := errors.Join(e.a.Fleet.Start(ctx), e.a.Fleet.WaitReady(ctx, 0)); err != nil {
		t.Fatal(err)
	}
	dev := e.a.fakePhone.Device(fleet.PhoneID)
	type result struct {
		out upkeep.Outcome
		err error
	}
	run := func(ctx context.Context) chan result {
		n := dev.State().Dexopts
		done := make(chan result, 1)
		go func() {
			out, err := e.a.upkeepDexopt(ctx)
			done <- result{out, err}
		}()
		e.until("the compilation started", func() bool { return dev.State().Dexopts == n+1 })
		return done
	}
	end := func(st deviceapi.DexoptState) { dev.Update(func(s *deviceapitest.State) { s.Dexopt = st }) }

	done := run(ctx)
	select {
	case r := <-done:
		t.Fatalf("the job ended before the compilation: %+v", r)
	case <-time.After(20 * time.Millisecond):
	}
	end(deviceapi.DexoptState{Result: deviceapi.DexoptDone})
	if r := <-done; r.err != nil || r.out != (upkeep.Outcome{}) {
		t.Fatalf("done: %+v", r)
	}

	done = run(ctx)
	end(deviceapi.DexoptState{Result: deviceapi.DexoptFailed})
	if r := <-done; !errors.Is(r.err, errDexopt) {
		t.Fatalf("failed: %+v", r)
	}

	window, stop := upkeep.JobContext(ctx, 300*time.Millisecond, false)
	defer stop()
	done = run(window)
	if r := <-done; !errors.Is(r.err, context.DeadlineExceeded) {
		t.Fatalf("the window ended: %+v", r)
	}
	if st := dev.State().Dexopt; st.Running || st.Result != deviceapi.DexoptCancelled {
		t.Fatalf("the compilation runs on after the window: %+v", st)
	}
}

func TestServiceTimeCancelsACompilationWithAnUnknownEnd(t *testing.T) {
	t.Parallel()
	lost := func(h deviceapitest.Handler) deviceapitest.Handler {
		return func(c *deviceapitest.Call) (any, error) {
			if _, err := h(c); err != nil {
				return nil, err
			}
			return nil, &deviceapi.Error{Code: "timeout"}
		}
	}
	for name, c := range map[string]struct {
		fail func(dev *deviceapitest.Server)
	}{
		"the start's answer is lost": {fail: func(dev *deviceapitest.Server) {
			dev.Handle("packages.dexopt", lost(dev.Handler("packages.dexopt")))
		}},
		"the state can't be read": {fail: func(dev *deviceapitest.Server) {
			dev.Handle("packages.dexopt.state", lost(dev.Handler("packages.dexopt.state")))
		}},
		"the helper restarted": {fail: func(dev *deviceapitest.Server) {
			dev.Handle("packages.dexopt.state", func(*deviceapitest.Call) (any, error) { return deviceapi.DexoptState{}, nil })
		}},
		"the first cancels fail": {fail: func(dev *deviceapitest.Server) {
			dev.Handle("packages.dexopt", lost(dev.Handler("packages.dexopt")))
			stop, n := dev.Handler("packages.dexopt.cancel"), 0
			dev.Handle("packages.dexopt.cancel", func(c *deviceapitest.Call) (any, error) {
				switch n++; n {
				case 1:
					return nil, &deviceapi.Error{Code: "timeout"}
				case 2:
					return deviceapi.DexoptState{Running: true}, nil
				}
				return stop(c)
			})
		}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newSignInEnv(t, withUpkeepPoll(time.Millisecond))
			e.dev.Update(func(s *deviceapitest.State) { s.Features = append(s.Features, deviceapi.FeatureDexopt) })
			if err := e.a.Fleet.Stop(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := errors.Join(e.a.Fleet.Start(t.Context()), e.a.Fleet.WaitReady(t.Context(), 0)); err != nil {
				t.Fatal(err)
			}
			dev := e.a.fakePhone.Device(fleet.PhoneID)
			c.fail(dev)
			if out, err := e.a.upkeepDexopt(t.Context()); err == nil {
				t.Fatalf("an unknown end is no success: %+v", out)
			}
			if st := dev.State(); st.Dexopts != 1 || st.Dexopt.Running || st.Dexopt.Result != deviceapi.DexoptCancelled {
				t.Fatalf("the compilation runs on: %d, %+v", st.Dexopts, st.Dexopt)
			}
		})
	}
}

func TestCompilationLeavesRoomForThePhoneImage(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		left  time.Duration
		image bool
		want  time.Duration
	}{
		{2 * time.Hour, true, dexoptLimit},
		{50 * time.Minute, true, 25 * time.Minute},
		{50 * time.Minute, false, dexoptLimit},
		{imageRoom, true, -dexoptSpare},
		{10 * time.Minute, true, 10 * time.Minute},
	} {
		if got := dexoptWait(c.left, c.image); got != c.want {
			t.Errorf("%v left, image %v: %v, want %v", c.left, c.image, got, c.want)
		}
	}
	e := newSignInEnv(t, withUpkeepPoll(time.Millisecond))
	window, stop := upkeep.JobContext(t.Context(), imageRoom+time.Minute, false)
	defer stop()
	if out, err := e.a.upkeepDexopt(window); err != nil || out.Status != upkeep.Late {
		t.Fatalf("no time for both: %+v %v", out, err)
	}
}

func TestServiceTimePhoneImage(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	out, err := e.a.upkeepPhoneImage(ctx)
	if err != nil || out.Status != upkeep.Nothing {
		t.Fatalf("no newer image: %+v %v", out, err)
	}
	if err := e.a.Settings.Set(ctx, "upkeep.phoneImage", "false"); err != nil {
		t.Fatal(err)
	}
	e.a.fakePhone.PublishImage(fake.DefaultImage, "sha256:fake0042", true)
	if out, err := e.a.upkeepPhoneImage(ctx); err != nil || out.Status != upkeep.Skipped || out.Code != codeOff {
		t.Fatalf("switched off: %+v %v", out, err)
	}
	if err := e.a.Settings.Set(ctx, "upkeep.phoneImage", "true"); err != nil {
		t.Fatal(err)
	}
	if err := e.a.Settings.Set(ctx, "backups.beforeUpdates", "true"); err != nil {
		t.Fatal(err)
	}
	if out, err := e.a.upkeepPhoneImage(ctx); err != nil || out.Status != "" {
		t.Fatalf("update: %+v %v", out, err)
	}
	if l, err := e.a.Surfaces.Own.ListPhone(ctx, "", 10); err != nil || len(l.Items) != 0 || e.a.Surfaces.Own.PhoneStatus(ctx).WayBack == nil {
		t.Fatalf("one update makes one way back and no copy: %+v %v", l.Items, err)
	}

	if d, _ := e.a.Fleet.Get(ctx); d.ImageID != "sha256:fake0042" {
		t.Fatalf("image %s", d.ImageID)
	}
	if e.a.Upkeep.Holding() {
		t.Fatal("automations are still held after the update")
	}
}

func TestServiceTimeWindowFollowsSettings(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	for k, v := range map[string]string{"upkeep.every": "weekly", "upkeep.day": "wed", "upkeep.start": "22:30", "upkeep.hours": "4", "server.timeZone": "Asia/Tokyo"} {
		if err := e.a.Settings.Set(ctx, k, v); err != nil {
			t.Fatal(k, err)
		}
	}
	w, loc := e.a.upkeepWindow(ctx)
	if w.Every != upkeep.Weekly || w.Day != 3 || w.Start != 22*60+30 || w.Length.Hours() != 4 || loc.String() != "Asia/Tokyo" {
		t.Fatalf("%+v %v", w, loc)
	}
	if err := e.a.Settings.Set(ctx, "upkeep.start", "25:00"); err == nil {
		t.Fatal("a start that is no time of day was taken")
	}
}

func TestTheEndOfTheWindowDoesNotRollBackAGoodUpdate(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx, cancel := upkeep.JobContext(t.Context(), time.Hour, false)
	defer cancel()
	e.a.fakePhone.PublishImage(fake.DefaultImage, "sha256:fake0042", true)
	e.a.fakePhone.OnUpdateImage(cancel)
	out, err := e.a.upkeepPhoneImage(ctx)
	if err != nil || out.Code == codeRolledBack {
		t.Fatalf("the window ended during the boot: %+v %v", out, err)
	}
	if d, _ := e.a.Fleet.Get(t.Context()); d.ImageID != "sha256:fake0042" {
		t.Fatalf("image %s", d.ImageID)
	}
}

func TestTheEndOfTheWindowDuringTheDownloadLeavesThePhoneAlone(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx, cancel := upkeep.JobContext(t.Context(), time.Hour, false)
	defer cancel()
	e.a.fakePhone.PublishImage(fake.DefaultImage, "sha256:fake0042", true)
	e.a.fakePhone.OnPullImage(func(ctx context.Context, said func(devices.Fetched)) error {
		said(devices.Fetched{Bytes: 5, Total: 20})
		if d, err := e.a.Fleet.Get(ctx); err != nil || d.State != devices.Running || d.Download == nil || !d.Download.Update || e.a.Upkeep.Holding() {
			t.Errorf("%+v %v", d, err)
		}
		if out, err := e.a.upkeepPhoneImage(ctx); err != nil || out.Code != codeBusy {
			t.Errorf("a second one beside it: %+v %v", out, err)
		}
		cancel()
		<-ctx.Done()
		return devices.ErrDownload
	})
	if out, err := e.a.upkeepPhoneImage(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("%+v %v", out, err)
	}
	if d, _ := e.a.Fleet.Get(t.Context()); d.State != devices.Running || d.ImageID == "sha256:fake0042" || d.Download != nil {
		t.Fatalf("%+v", d)
	}
}

func TestTheNightInstallsWhatItDownloadedWithoutAskingAgain(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t, withUpkeepPoll(time.Millisecond))
	e.a.fakePhone.PublishImage(fake.DefaultImage, "sha256:fake0042", true)
	downloads := 0
	e.a.fakePhone.OnPullImage(func(context.Context, func(devices.Fetched)) error {
		if downloads++; downloads > 1 {
			return devices.ErrDiskFull
		}
		return nil
	})
	if out, err := e.a.upkeepPhoneImage(t.Context()); err != nil || out.Status != "" || downloads != 1 {
		t.Fatalf("%+v %v, %d downloads", out, err, downloads)
	}
	if d, _ := e.a.Fleet.Get(t.Context()); d.ImageID != "sha256:fake0042" {
		t.Fatalf("image %s", d.ImageID)
	}
}

func TestAFalsePhoneImageIsNamedAndNotInstalled(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t, withUpkeepPoll(time.Millisecond))
	e.a.fakePhone.PublishImage(fake.DefaultImage, "sha256:fake0042", true)
	asked := 0
	e.a.fakePhone.OnPullImage(func(context.Context, func(devices.Fetched)) error {
		asked++
		return devices.ErrUnsigned
	})
	for _, run := range []func(context.Context) (upkeep.Outcome, error){e.a.upkeepPhoneImage, e.a.askPhoneImage} {
		if out, err := run(t.Context()); !errors.Is(err, devices.ErrUnsigned) || out.Code != codeSignature {
			t.Errorf("%+v %v", out, err)
		}
	}
	if d, err := e.a.Fleet.Get(t.Context()); err != nil || d.State != devices.Running || d.ImageID == "sha256:fake0042" || asked != 2 {
		t.Errorf("%+v %v, asked %d times", d, err, asked)
	}
}

func withUpkeepPoll(d time.Duration) Option { return func(a *App) { a.upkeepPoll = d } }

func TestThePhoneRestartsOnlyWhenNobodyUsesIt(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t, withUpkeepPoll(time.Millisecond))
	e.a.fakePhone.PublishImage(fake.DefaultImage, "sha256:fake0042", true)
	stop := e.a.Fleet.Watch()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	out, err := e.a.upkeepPhoneImage(ctx)
	cancel()
	if d, _ := e.a.Fleet.Get(t.Context()); err != nil || out.Status != upkeep.Skipped || out.Code != codeBusy || d.ImageID == "sha256:fake0042" {
		t.Fatalf("restarted under a viewer: %+v %v %s", out, err, d.ImageID)
	}
	if e.a.Upkeep.Holding() {
		t.Fatal("still holding after giving up")
	}
	stop()
	if out, err := e.a.upkeepPhoneImage(t.Context()); err != nil || out.Status != "" {
		t.Fatalf("%+v %v", out, err)
	}
	if d, _ := e.a.Fleet.Get(t.Context()); d.ImageID != "sha256:fake0042" {
		t.Fatalf("image %s", d.ImageID)
	}
}

func TestAScheduledPassWaitsForAPhoneThatIsStarting(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	e.until("the phone is ready", e.a.Fleet.Ready)
	if !e.a.phoneSettled(ctx) {
		t.Fatal("a running phone is not settled")
	}
	e.dev.Update(func(s *deviceapitest.State) { s.Ready = new(false) })
	if err := e.a.Fleet.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if !e.a.phoneSettled(ctx) {
		t.Fatal("a phone the owner stopped is waited for")
	}
	if err := e.a.Fleet.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if e.a.Fleet.Ready() || e.a.phoneSettled(ctx) {
		t.Fatal("a phone that is starting is settled")
	}
}

func TestAutomaticInstallsFollowServiceTime(t *testing.T) {
	t.Parallel()
	e := storeEnv(t, withUpkeepPoll(time.Millisecond))
	ctx := t.Context()
	s := e.mcp(e.fullToken("*"))
	if res, j := e.call(s, "store_install", map[string]any{"source": "play", "id": newsApp}); res.IsError {
		t.Fatalf("%v", j)
	}
	e.until("the install", func() bool { return !e.a.Installs.Pending(ctx) })
	e.dev.Update(func(s *deviceapitest.State) { s.Store.Apps[0]["versionCode"] = int64(9) })
	if err := e.a.PlayUpdates.Check(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := e.a.Settings.Set(ctx, "apps.updates", autoUpdates); err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(e.a.Settings.Location(ctx))
	for k, v := range map[string]string{"upkeep.start": now.Add(4 * time.Hour).Format("15:00"), "upkeep.hours": "1"} {
		if err := e.a.Settings.Set(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	e.a.Installs.Plan(ctx)
	if e.a.Installs.Pending(ctx) {
		t.Fatal("an automatic update started outside service time")
	}
	if err := e.a.Settings.Set(ctx, "upkeep.start", now.Format("15:00")); err != nil {
		t.Fatal(err)
	}
	release := e.a.Upkeep.Hold()
	e.a.Installs.Plan(ctx)
	if e.a.Installs.Pending(ctx) {
		t.Fatal("an automatic update started while the phone was held")
	}
	release()
	out, err := e.a.upkeepApps(ctx)
	if err != nil || out.Status != "" || out.Count != 1 {
		t.Fatalf("the log does not say what was found: %+v %v", out, err)
	}
	if e.a.Installs.Pending(ctx) || len(allUpdates{e.a.appUpdates, e.a.PlayUpdates}.Updates()) != 0 {
		t.Fatal("the update was not installed in service time")
	}
}

func TestTheAppsJobIsSkippedWhileThePhoneIsOff(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t, withUpkeepPoll(time.Millisecond))
	ctx := t.Context()
	if err := e.a.Fleet.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if out, err := e.a.upkeepApps(ctx); err != nil || out != (upkeep.Outcome{Status: upkeep.Skipped, Code: codePhoneOff}) {
		t.Fatalf("phone off: %+v %v", out, err)
	}
}

func TestAppUpdatesAreReadOnceThePhoneIsUp(t *testing.T) {
	t.Parallel()
	var ready bool
	checks, waits := 0, 0
	tick := make(chan time.Time)
	close(tick)
	checkWhenUp(t.Context(), func() bool { return ready }, func(context.Context) error {
		checks++
		if checks == 1 {
			return errors.New("not running")
		}
		return nil
	}, func(d time.Duration) <-chan time.Time {
		if d != phoneUpPoll {
			t.Fatalf("waits %v", d)
		}
		waits++
		ready = waits >= 2
		return tick
	})
	if checks != 2 || waits != 3 {
		t.Fatalf("checks %d waits %d", checks, waits)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	checkWhenUp(ctx, func() bool { return false }, func(context.Context) error { return nil }, func(time.Duration) <-chan time.Time { return nil })
}

func TestServiceTimeCleansUp(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	p := filepath.Join(e.dir, "tmp", "old.bin")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-400 * 24 * time.Hour)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	out, err := e.a.upkeepCleanup(ctx)
	if err != nil || out.Status != "" || out.Count < 4096 {
		t.Fatalf("%+v %v", out, err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("the old file is still there", err)
	}
	if out, err := e.a.upkeepCleanup(ctx); err != nil || out.Status != upkeep.Nothing {
		t.Fatalf("again: %+v %v", out, err)
	}
}
