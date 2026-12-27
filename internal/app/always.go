package app

import (
	"context"
	"errors"
	"math"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/home/host"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/notify"
	"github.com/popcan-app/popcan/internal/upkeep"
)

const (
	offEvery = 15 * time.Minute
	// firstAfter are the minutes a phone is up before its first backup stops it.
	firstAfter = 5
	copyRoom   = 15 * time.Minute
	usedSince  = 5 * time.Minute

	codeNoSpace  = "no-space"
	jobPhoneCopy = "phoneCopy"

	codeSlow = "slow-start"
)

func (a *App) diskFree() (int64, error) {
	_, free, err := host.OS{}.Statfs(a.Config.DataDir)
	return int64(min(free, math.MaxInt64)), err
}

func (a *App) weeklyTry(ctx context.Context) *backup.BackupWeeklyTry {
	if a.Upkeep == nil {
		return nil
	}
	for _, j := range a.Upkeep.Status(ctx).Jobs {
		if j.Job == jobPhoneCopy && j.Last != nil {
			return &backup.BackupWeeklyTry{At: j.Last.Ended, Status: j.Last.Status, Code: j.Last.Code}
		}
	}
	return nil
}

func (a *App) phoneGaveUp() {
	if a.Notify == nil {
		return
	}
	if err := a.Notify.Failed(context.Background(), notify.Failure{Sender: "Phone", Title: "The phone keeps stopping", Body: "It stopped by itself again and again within an hour, so Popcan no longer starts it. Open the phone's page to start it or to bring back a copy."}); err != nil {
		a.Log.Warn("the owner was not told that the phone is left off", "err", err)
	}
}

func (a *App) remindOff(ctx context.Context) {
	err := a.Fleet.RemindOff(ctx, func(since time.Time) error {
		_, err := a.Surfaces.Inbox.Post(ctx, inbox.Message{
			Kind: inbox.KindInfo, Source: "system", Sender: "Phone", SenderKey: "system:phone", Title: "The phone is still off",
			Body: "You turned it off on " + since.In(a.Settings.Location(ctx)).Format("2 January 2006, 15:04") + ". Until you turn it on, there are no notifications, codes or calls from its apps, and agents and tasks that need it fail.",
		})
		return err
	})
	if err != nil && ctx.Err() == nil {
		a.Log.Warn("no reminder that the phone is off", "err", err)
	}
}

func (a *App) watchOff(ctx context.Context) {
	t := time.NewTicker(offEvery)
	defer t.Stop()
	for {
		a.remindOff(ctx)
		a.notePhoneVersion(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// watchCopies backs the phone up outside service time when it has no whole backup. A phone that just came up is left alone
// for some minutes.
func (a *App) watchCopies(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for up := 0; ; up++ {
		if a.Fleet == nil || !a.Fleet.Ready() {
			up = 0
		}
		a.renewPhoneCopies(ctx, up >= firstAfter)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// phoneCalling says that an app on the phone rings or is in a call. A phone that does not answer counts as in one.
func (a *App) phoneCalling(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, dexoptCancel)
	defer cancel()
	var list []deviceapi.Notification
	err := a.Fleet.Do(ctx, func(c *deviceapi.Client) (err error) {
		list, err = c.Notifications(ctx)
		return err
	})
	return err != nil || slices.ContainsFunc(list, func(n deviceapi.Notification) bool { return n.Category == "call" })
}

// phoneFree says that nobody would notice if the phone were off for a moment.
func (a *App) phoneFree(ctx context.Context) bool {
	return !a.phoneInUse() && !a.Fleet.Used(usedSince) && !a.phoneCalling(ctx)
}

// renewPhoneCopies backs the phone up outside service time when its backups here are damaged for good, so that there is
// a whole one again, and with first when it has none yet.
func (a *App) renewPhoneCopies(ctx context.Context, first bool) {
	if a.Fleet == nil || a.Surfaces.Own == nil || a.Upkeep == nil || !a.Surfaces.Own.PhoneAnew(ctx) && (!first || !a.Surfaces.Own.PhoneFirst(ctx)) {
		return
	}
	if a.Fleet.Off(ctx) || !a.Fleet.Ready() || a.Surfaces.Own.PhoneRoom(ctx) != nil || !a.phoneFree(ctx) {
		return
	}
	defer a.holdForPhone()()
	if !a.phoneFree(ctx) {
		return
	}
	if _, err := a.Surfaces.Own.CreateWeekly(ctx); err != nil && ctx.Err() == nil {
		a.Log.Warn("the phone was not backed up anew", "err", err)
	}
}

// upkeepPhoneCopy makes the weekly copy of a phone that works. A phone that is off or does not come up is left out, so
// that the last good copy stays.
func (a *App) upkeepPhoneCopy(ctx context.Context) (upkeep.Outcome, error) {
	if a.Fleet == nil || a.Surfaces.Own == nil {
		return upkeep.Outcome{Status: upkeep.Skipped, Code: codeNoSupport}, nil
	}
	due, err := a.Surfaces.Own.WeeklyDue(ctx)
	if err != nil {
		return upkeep.Outcome{}, err
	}
	if !due {
		return upkeep.Outcome{Status: upkeep.Nothing}, nil
	}
	if a.Fleet.Off(ctx) || !a.Fleet.Ready() {
		return upkeep.Outcome{Status: upkeep.Skipped, Code: codePhoneOff}, nil
	}
	if err := a.Surfaces.Own.PhoneRoom(ctx); errors.Is(err, fleet.ErrNoSpace) {
		return upkeep.Outcome{Status: upkeep.Skipped, Code: codeNoSpace}, nil
	} else if err != nil {
		return upkeep.Outcome{}, err
	}
	defer a.holdForPhone()()
	if !a.until(ctx, func() bool { return a.phoneFree(ctx) }) {
		return upkeep.Outcome{Status: upkeep.Skipped, Code: codeBusy}, nil
	}
	if upkeep.Over(ctx) {
		return upkeep.Outcome{Status: upkeep.Late}, nil
	}
	it, err := a.Surfaces.Own.CreateWeekly(upkeep.Beyond(ctx))
	if it.Status == "done" {
		a.Surfaces.Inbox.TakeBackAll(context.WithoutCancel(ctx), copyAsker, "", "The phone is backed up.")
	}
	switch {
	case it.Status == "done" && errors.Is(err, fleet.ErrNotRunning):
		return upkeep.Outcome{Code: codeSlow}, nil
	case errors.Is(err, fleet.ErrNoSpace):
		return upkeep.Outcome{Status: upkeep.Skipped, Code: codeNoSpace}, nil
	case errors.Is(err, backup.ErrBusy):
		return upkeep.Outcome{Status: upkeep.Skipped, Code: codeBusy}, nil
	}
	return upkeep.Outcome{}, err
}

// holdForPhone keeps automations and installs back until the returned function is called.
func (a *App) holdForPhone() func() {
	release := a.Upkeep.Hold()
	return func() {
		release()
		if a.Installs != nil {
			a.Installs.Wake()
		}
	}
}
