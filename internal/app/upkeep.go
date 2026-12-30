package app

import (
	"cmp"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/upkeep"
)

const (
	relieveEvery   = time.Hour
	upkeepPoll     = 15 * time.Second
	imageRoom      = 20 * time.Minute
	dexoptLimit    = 30 * time.Minute
	dexoptSpare    = 5 * time.Minute
	dexoptShortest = time.Minute
	dexoptCancel   = 15 * time.Second
	dexoptCancels  = 3
	dexoptMisses   = 5
	codeOff        = "off"
	codePhoneOff   = "phone-off"
	codeNoSupport  = "unsupported"
	codeRolledBack = "rolled-back"
	codeSignature  = "signature"
	codeBusy       = "busy"
	codeDownloaded = "downloaded"
	codeAsked      = "asked"
)

var scheduledUpkeep = true

var errDexopt = errors.New("app compilation did not finish")

type wallClock struct{}

// Now leaves the monotonic reading out, which stands still while the machine sleeps.
func (wallClock) Now() time.Time                         { return time.Now().Round(0) }
func (wallClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

func (a *App) upkeepWindow(ctx context.Context) (upkeep.Window, *time.Location) {
	g := a.Settings.Get
	w, err := upkeep.Parse(g(ctx, "upkeep.every"), g(ctx, "upkeep.day"), g(ctx, "upkeep.start"), g(ctx, "upkeep.hours"))
	if err != nil {
		w = upkeep.Default()
	}
	return w, a.Settings.Location(ctx)
}

func (a *App) wireUpkeep() {
	if a.upkeepPoll == 0 {
		a.upkeepPoll = upkeepPoll
	}
	a.Upkeep = upkeep.New(upkeep.Options{Clock: wallClock{}, Window: a.upkeepWindow, File: filepath.Join(a.Config.DataDir, "upkeep.json"), Log: a.Log, Ready: a.phoneSettled, Idle: a.phoneIdle})
	upkeep.Register(a.API, a.Upkeep)
	a.Settings.Subscribe(func(key, _ string) {
		if strings.HasPrefix(key, "upkeep.") || key == "server.timeZone" {
			a.Upkeep.Changed()
		}
	})
}

// startUpkeep lists what service time does, in order: what keeps the phone working first, the restart last.
func (a *App) startUpkeep(ctx context.Context) {
	a.Surfaces.Inbox.OnResolved(imageAsker, inbox.CallbackFunc(a.phoneImageAnswered))
	a.Surfaces.Inbox.OnResolved(copyAsker, inbox.CallbackFunc(a.phoneCopyAnswered))
	u := a.Upkeep
	u.Add(upkeep.Job{Name: "apps", Run: a.upkeepApps, MakeUp: a.upkeepApps})
	u.Add(upkeep.Job{Name: "dexopt", Run: a.upkeepDexopt})
	u.Add(upkeep.Job{Name: "cleanup", Run: a.upkeepCleanup, MakeUp: a.upkeepCleanup})
	u.Add(upkeep.Job{Name: "blocklists", Run: a.upkeepBlocklists, MakeUp: a.upkeepBlocklists})
	u.Add(upkeep.Job{Name: "speech", Run: a.upkeepSpeech, MakeUp: a.upkeepSpeech})
	u.Add(upkeep.Job{Name: "phoneImage", Room: imageRoom, Run: a.upkeepPhoneImage, MakeUp: a.askPhoneImage})
	u.Add(upkeep.Job{Name: jobBackups, Room: backupRoom, Run: a.upkeepBackups})
	u.Add(upkeep.Job{Name: jobPhoneCopy, Room: copyRoom, Run: a.upkeepPhoneCopy, MakeUp: a.askPhoneCopy})
	u.Add(upkeep.Job{Name: jobMachines, Room: machineRoom, Run: a.upkeepMachines})
	if scheduledUpkeep {
		a.background(ctx, u.Run)
		a.background(ctx, a.keepImagesOnceUp)
	}
}

// phoneSettled says that a scheduled pass need not wait for the phone: it answers, or nobody wants it on.
func (a *App) phoneSettled(ctx context.Context) bool {
	if a.Fleet == nil || a.Fleet.Ready() {
		return true
	}
	d, err := a.Fleet.Get(ctx)
	return err != nil || d.Desired != "running"
}

// upkeepApps counts the updates found, before the automatic ones install.
func (a *App) upkeepApps(ctx context.Context) (upkeep.Outcome, error) {
	if a.appUpdates == nil || a.PlayUpdates == nil || a.Installs == nil {
		return upkeep.Outcome{Status: upkeep.Skipped, Code: codeNoSupport}, nil
	}
	if a.Fleet == nil || !a.Fleet.Running() {
		return upkeep.Outcome{Status: upkeep.Skipped, Code: codePhoneOff}, nil
	}
	errRepos := a.appUpdates.Check(ctx)
	errPlay := a.PlayUpdates.Check(ctx, upkeep.ByOwner(ctx))
	n := len(allUpdates{a.appUpdates, a.PlayUpdates}.Updates())
	a.Installs.Plan(ctx)
	if !a.until(ctx, func() bool { return !a.Installs.Pending(ctx) }) {
		return upkeep.Outcome{Count: int64(n)}, cmp.Or(ctx.Err(), context.DeadlineExceeded)
	}
	if err := errors.Join(errRepos, errPlay); err != nil {
		return upkeep.Outcome{Count: int64(n)}, err
	}
	if n == 0 {
		return upkeep.Outcome{Status: upkeep.Nothing}, nil
	}
	return upkeep.Outcome{Count: int64(n)}, nil
}

// until asks done every upkeepPoll and says whether it became true before the time of the job was over.
func (a *App) until(ctx context.Context, done func() bool) bool {
	for !done() {
		if upkeep.Over(ctx) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(a.upkeepPoll):
		}
	}
	return true
}

// phoneInUse says that restarting the phone now would cut off someone: a viewer, a lease, an install, a run or a chat.
func (a *App) phoneInUse() bool {
	if a.phoneUses() > 0 || a.Fleet.Viewers() > 0 {
		return true
	}
	if r := a.Agents.Runs; r != nil {
		if running, _ := r.Active(); len(running) > 0 {
			return true
		}
	}
	return a.Agents.Agent != nil && len(a.Agents.Agent.Live()) > 0
}

// dexoptWait is how long the compilation may take with left of the window. It leaves imageRoom to the phone image.
func dexoptWait(left time.Duration, image bool) time.Duration {
	if !image || left < imageRoom {
		return min(left, dexoptLimit)
	}
	return min(left-imageRoom-dexoptSpare, dexoptLimit)
}

func (a *App) upkeepDexopt(ctx context.Context) (upkeep.Outcome, error) {
	if a.Fleet == nil || !a.Fleet.Running() {
		return upkeep.Outcome{Status: upkeep.Skipped, Code: codePhoneOff}, nil
	}
	limit := dexoptLimit
	if end, ok := ctx.Deadline(); ok {
		left := time.Until(end)
		limit = dexoptWait(left, a.Settings.Bool(ctx, "upkeep.phoneImage"))
		if left >= imageRoom && limit < dexoptShortest {
			return upkeep.Outcome{Status: upkeep.Late}, nil
		}
	}
	wait, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	supported, asked := true, false
	err := a.Fleet.Do(wait, func(c *deviceapi.Client) error {
		if !c.Hello().Has(deviceapi.FeatureDexopt) {
			supported = false
			return nil
		}
		asked = true
		return c.Dexopt(wait)
	})
	if err != nil {
		if asked && deviceapi.Code(err) != "unknown_method" {
			a.cancelDexopt(ctx)
		}
		return upkeep.Outcome{}, err
	}
	if !supported {
		return upkeep.Outcome{Status: upkeep.Skipped, Code: codeNoSupport}, nil
	}
	return a.awaitDexopt(ctx, wait)
}

// awaitDexopt waits for the compilation and stops it unless the phone said how it ended, so it never runs outside service time.
func (a *App) awaitDexopt(ctx, wait context.Context) (upkeep.Outcome, error) {
	var st deviceapi.DexoptState
	var err error
	misses := 0
	ended := a.until(wait, func() bool {
		if !a.Fleet.Running() {
			return true
		}
		err = a.Fleet.Do(wait, func(c *deviceapi.Client) (err error) {
			st, err = c.DexoptState(wait)
			return err
		})
		if err != nil {
			misses++
			return misses >= dexoptMisses
		}
		misses = 0
		return !st.Running
	})
	switch {
	case !a.Fleet.Running():
		return upkeep.Outcome{Status: upkeep.Skipped, Code: codePhoneOff}, nil
	case !ended:
		a.cancelDexopt(ctx)
		return upkeep.Outcome{}, cmp.Or(wait.Err(), context.DeadlineExceeded)
	case err != nil:
		a.cancelDexopt(ctx)
		return upkeep.Outcome{}, err
	case st.Result == "":
		a.cancelDexopt(ctx)
		return upkeep.Outcome{}, errDexopt
	case st.Result != deviceapi.DexoptDone:
		return upkeep.Outcome{}, errDexopt
	}
	return upkeep.Outcome{}, nil
}

// cancelDexopt stops a compilation whose end is not known, also when the window of ctx is over.
func (a *App) cancelDexopt(ctx context.Context) {
	base := upkeep.Beyond(ctx)
	try := func() (deviceapi.DexoptState, error) {
		tctx, stop := context.WithTimeout(context.WithoutCancel(ctx), dexoptCancel)
		defer stop()
		var st deviceapi.DexoptState
		err := a.Fleet.Do(tctx, func(c *deviceapi.Client) (err error) {
			st, err = c.CancelDexopt(tctx)
			return err
		})
		return st, err
	}
	st, err := try()
	for n := 1; n < dexoptCancels && (err != nil || st.Running) && a.Fleet.Running(); n++ {
		select {
		case <-base.Done():
			return
		case <-time.After(a.upkeepPoll):
		}
		st, err = try()
	}
	if err != nil || st.Running {
		a.Log.Warn("app compilation may still run after service time cancelled it", "running", st.Running, "err", err)
	}
}

func (a *App) upkeepCleanup(ctx context.Context) (upkeep.Outcome, error) {
	freed, err := a.Housekeeping.Tick(ctx)
	if a.assets != nil {
		if _, serr := a.assets.Sweep(ctx); serr != nil {
			err = errors.Join(err, serr)
		}
	}
	err = errors.Join(err, a.keepImages(ctx))
	if err != nil {
		return upkeep.Outcome{Count: freed}, err
	}
	if freed == 0 {
		return upkeep.Outcome{Status: upkeep.Nothing}, nil
	}
	return upkeep.Outcome{Count: freed}, nil
}

func (a *App) upkeepBlocklists(ctx context.Context) (upkeep.Outcome, error) {
	if a.refreshBlocklists == nil {
		return upkeep.Outcome{Status: upkeep.Skipped, Code: codeNoSupport}, nil
	}
	n, err := a.refreshBlocklists(ctx)
	if err != nil {
		return upkeep.Outcome{Count: int64(n)}, err
	}
	if n == 0 {
		return upkeep.Outcome{Status: upkeep.Nothing}, nil
	}
	return upkeep.Outcome{Count: int64(n)}, nil
}

// fetchPhoneImage downloads the image while the phone goes on. Without a newer one the outcome says why.
func (a *App) fetchPhoneImage(ctx context.Context) (devices.ImageChange, upkeep.Outcome, error) {
	skipped := func(code string) (devices.ImageChange, upkeep.Outcome, error) {
		return devices.ImageChange{}, upkeep.Outcome{Status: upkeep.Skipped, Code: code}, nil
	}
	if !a.Settings.Bool(ctx, "upkeep.phoneImage") {
		return skipped(codeOff)
	}
	if a.Fleet == nil {
		return skipped(codeNoSupport)
	}
	image, err := a.Fleet.ImagePending(ctx)
	switch {
	case errors.Is(err, fleet.ErrUnsupported):
		return skipped(codeNoSupport)
	case errors.Is(err, devices.ErrState):
		return skipped(codeBusy)
	case errors.Is(err, devices.ErrUnsigned):
		return devices.ImageChange{}, upkeep.Outcome{Code: codeSignature}, err
	case err != nil:
		return devices.ImageChange{}, upkeep.Outcome{}, err
	}
	return image, upkeep.Outcome{Status: upkeep.Nothing}, nil
}

// upkeepPhoneImage downloads the image while the phone goes on, which the end of the window ends. It restarts the phone
// only when a newer image is there and nobody uses the phone, and holds automations and installs for that. Once the
// restart begins, the end of the window no longer cuts it off, and nothing is downloaded then.
func (a *App) upkeepPhoneImage(ctx context.Context) (upkeep.Outcome, error) {
	image, out, err := a.fetchPhoneImage(ctx)
	if err != nil || !image.Changed {
		return out, err
	}
	defer a.holdForPhone()()
	if !a.until(ctx, func() bool { return !a.phoneInUse() && (!a.Fleet.Ready() || !a.phoneCalling(ctx)) }) {
		return upkeep.Outcome{Status: upkeep.Skipped, Code: codeBusy}, nil
	}
	if upkeep.Over(ctx) {
		return upkeep.Outcome{Status: upkeep.Late}, nil
	}
	restart := upkeep.Beyond(ctx)
	if _, err := a.Fleet.InstallImage(restart, image.To, 0); err != nil {
		if errors.Is(err, fleet.ErrNoSpace) {
			return upkeep.Outcome{Status: upkeep.Skipped, Code: codeNoSpace}, nil
		}
		if errors.Is(err, devices.ErrState) {
			return upkeep.Outcome{Status: upkeep.Skipped, Code: codeBusy}, nil
		}
		if errors.Is(err, fleet.ErrUpdateFailed) {
			return upkeep.Outcome{Code: codeRolledBack}, err
		}
		return upkeep.Outcome{}, err
	}
	return upkeep.Outcome{}, nil
}
