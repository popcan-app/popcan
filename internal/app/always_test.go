package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/upkeep"
)

func copyEnv(t *testing.T) (*signInEnv, func(want upkeep.Outcome, copies int)) {
	t.Helper()
	e := newSignInEnv(t, withUpkeepPoll(time.Millisecond))
	e.until("the phone is ready", e.a.Fleet.Ready)
	return e, func(want upkeep.Outcome, copies int) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		out, err := e.a.upkeepPhoneCopy(ctx)
		if err != nil || out != want {
			t.Fatalf("%+v %v, want %+v", out, err, want)
		}
		l, err := e.a.Surfaces.Own.ListPhone(t.Context(), "", 50)
		if err != nil || len(l.Items) != copies {
			t.Fatalf("%+v %v", l.Items, err)
		}
		if e.a.Upkeep.Holding() {
			t.Fatal("automations are still held")
		}
	}
}

func TestTheWeeklyCopyStopsThePhoneAndBringsItBack(t *testing.T) {
	t.Parallel()
	e, run := copyEnv(t)
	run(upkeep.Outcome{}, 1)
	d, err := e.a.Fleet.Get(t.Context())
	if err != nil || d.State != devices.Running || d.Desired != "running" {
		t.Fatalf("%+v %v", d, err)
	}
	l, err := e.a.Surfaces.Own.ListPhone(t.Context(), "", 1)
	if err != nil || l.Items[0].Trigger != "weekly" || l.Items[0].Status != "done" {
		t.Fatalf("%+v %v", l.Items, err)
	}
	run(upkeep.Outcome{Status: upkeep.Nothing}, 1)
}

func TestTheWeeklyCopyLeavesAPhoneInUseAlone(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		set  func(e *signInEnv)
		want upkeep.Outcome
	}{
		"watched":           {func(e *signInEnv) { e.a.Fleet.Watch() }, upkeep.Outcome{Status: upkeep.Skipped, Code: codeBusy}},
		"used a moment ago": {func(e *signInEnv) { e.a.Fleet.Touch() }, upkeep.Outcome{Status: upkeep.Skipped, Code: codeBusy}},
		"an app is in a call": {func(e *signInEnv) {
			e.dev.Update(func(s *deviceapitest.State) {
				s.Notifications = append(s.Notifications, deviceapi.Notification{Key: "call", Package: "com.example.chat", Category: "call", Ongoing: true})
			})
		}, upkeep.Outcome{Status: upkeep.Skipped, Code: codeBusy}},
		"turned off": {func(e *signInEnv) {
			if err := e.a.Fleet.Stop(context.Background()); err != nil {
				t.Error(err)
			}
		}, upkeep.Outcome{Status: upkeep.Skipped, Code: codePhoneOff}},
		"no space": {func(e *signInEnv) { e.a.fakePhone.SetDataUsage(fleet.PhoneID, 1<<60) }, upkeep.Outcome{Status: upkeep.Skipped, Code: codeNoSpace}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, run := copyEnv(t)
			c.set(e)
			before, _ := e.a.Fleet.Get(t.Context())
			run(c.want, 0)
			l, err := e.a.Fleet.Snapshots(t.Context())
			if d, _ := e.a.Fleet.Get(t.Context()); d.State != before.State || err != nil || len(l) != 0 {
				t.Fatalf("%+v %v %v", d, l, err)
			}
		})
	}
}

func TestABackupOfTheServerNeverCopiesThePhone(t *testing.T) {
	t.Parallel()
	e, _ := copyEnv(t)
	ctx := t.Context()
	if err := e.a.Fleet.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if it, err := e.a.Surfaces.Own.CreateNow(ctx); err != nil || it.Status != "done" {
		t.Fatalf("%+v %v", it, err)
	}
	if list, err := e.a.Fleet.Snapshots(ctx); err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
}

func TestTheWeeklyCopyWaitsForAnotherBackup(t *testing.T) {
	t.Parallel()
	e, run := copyEnv(t)
	release := e.engine.Hold(backup.ThingPopcan + "-" + places.Here)
	if _, err := e.a.Surfaces.Own.Create(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.until("the other backup runs", e.engine.Waiting)
	run(upkeep.Outcome{Status: upkeep.Skipped, Code: codeBusy}, 0)
	release()
	e.a.Surfaces.Backups.Wait()
	run(upkeep.Outcome{}, 1)
}

func TestTheInboxTellsAboutAPhoneThatIsLeftOff(t *testing.T) {
	t.Parallel()
	e, _ := copyEnv(t)
	ctx := t.Context()
	titles := func() string {
		t.Helper()
		items, _, err := e.a.Surfaces.Inbox.List(ctx, inbox.FilterAll, "", 50)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, it := range items {
			if it.Sender == "Phone" {
				out = append(out, it.Title)
			}
		}
		return strings.Join(out, ",")
	}
	if err := e.a.Fleet.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	e.a.remindOff(ctx)
	if got := titles(); got != "" {
		t.Fatal("at once:", got)
	}
	if _, err := e.a.Store.DB.ExecContext(ctx, "UPDATE devices SET off_at = off_at - 90000"); err != nil {
		t.Fatal(err)
	}
	e.a.remindOff(ctx)
	e.a.remindOff(ctx)
	if got := titles(); got != "The phone is still off" {
		t.Fatal(got)
	}
	e.a.phoneGaveUp()
	if got := titles(); !strings.Contains(got, "The phone keeps stopping") {
		t.Fatal(got)
	}
}

func TestAnUpdateWithoutSpaceForItsCopyStopsNothing(t *testing.T) {
	t.Parallel()
	e, _ := copyEnv(t)
	e.a.fakePhone.SetDataUsage(fleet.PhoneID, 1<<60)
	if _, err := e.a.Surfaces.Own.CreatePhone(t.Context(), "image"); !errors.Is(err, fleet.ErrNoSpace) {
		t.Fatal(err)
	}
	if d, _ := e.a.Fleet.Get(t.Context()); d.State != devices.Running {
		t.Fatal(d.State)
	}
}

func TestTheFirstBackupOfThePhoneIsMadeOnceItIsUpAndFree(t *testing.T) {
	t.Parallel()
	e, _ := copyEnv(t)
	ctx := t.Context()
	own := e.a.Surfaces.Own
	if _, err := own.CreateNow(ctx); err != nil {
		t.Fatal(err)
	}
	k, err := own.Key(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := own.KeySaved(ctx, k.ID); err != nil {
		t.Fatal(err)
	}
	running, stop := context.WithCancel(ctx)
	defer stop()
	go own.Run(running, 20*time.Millisecond)
	waitUntil(t, "the first backup of the phone is due", func() bool { return own.PhoneFirst(ctx) })
	copies := func(first bool, want int) {
		t.Helper()
		e.a.renewPhoneCopies(ctx, first)
		if l, err := own.ListPhone(ctx, "", 50); err != nil || len(l.Items) != want {
			t.Fatalf("%+v %v", l.Items, err)
		}
	}
	copies(false, 0)
	copies(true, 1)
	copies(true, 1)
}

func TestDamagedBackupsOfThePhoneAreReplacedOnceItIsFree(t *testing.T) {
	t.Parallel()
	e, _ := copyEnv(t)
	ctx := t.Context()
	copies := func(want int) {
		t.Helper()
		e.a.renewPhoneCopies(ctx, false)
		l, err := e.a.Surfaces.Own.ListPhone(ctx, "", 50)
		if err != nil || len(l.Items) != want {
			t.Fatalf("%+v %v", l.Items, err)
		}
		if d, err := e.a.Fleet.Get(ctx); err != nil || d.State != devices.Running || e.a.Upkeep.Holding() {
			t.Fatalf("%+v %v", d, err)
		}
	}
	copies(0)
	if _, err := e.a.Surfaces.Own.CreateWeekly(ctx); err != nil {
		t.Fatal(err)
	}
	copies(1)
	damaged := func() {
		t.Helper()
		if _, err := e.a.Store.DB.ExecContext(ctx, "UPDATE backup_areas SET old = 1 WHERE thing = ?", backup.ThingPhone); err != nil {
			t.Fatal(err)
		}
	}
	damaged()
	copies(2)
	copies(2)
	damaged()
	defer e.a.Fleet.Watch()()
	copies(2)
}
