package app

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/upkeep"
)

func (e *signInEnv) imageCards() []inbox.InboxItem {
	e.t.Helper()
	l, _, err := e.a.Surfaces.Inbox.List(e.t.Context(), inbox.FilterAll, "", 50)
	if err != nil {
		e.t.Fatal(err)
	}
	var out []inbox.InboxItem
	for _, it := range l {
		if it.Title == "Update the phone's system now?" {
			out = append(out, it)
		}
	}
	return out
}

// serviceTime begins so many hours from now, so that no test meets it by the hour it runs at.
func (e *signInEnv) serviceTime(from time.Duration) {
	e.t.Helper()
	ctx := e.t.Context()
	at := time.Now().Add(from).In(e.a.Settings.Location(ctx))
	for k, v := range map[string]string{"upkeep.start": at.Format("15:00"), "upkeep.hours": "1"} {
		if err := e.a.Settings.Set(ctx, k, v); err != nil {
			e.t.Fatal(err)
		}
	}
}

func (e *signInEnv) image() string {
	d, _ := e.a.Fleet.Get(e.t.Context())
	return d.ImageID
}

func TestAMissedUpdateOfThePhoneIsAskedForOnce(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t, withUpkeepPoll(time.Millisecond))
	ctx := t.Context()
	ask := func() {
		t.Helper()
		if out, err := e.a.askPhoneImage(ctx); err != nil || out.Status != upkeep.Skipped || out.Code != codeDownloaded {
			t.Fatalf("%+v %v", out, err)
		}
	}
	if out, err := e.a.askPhoneImage(ctx); err != nil || out.Status != upkeep.Nothing {
		t.Fatalf("%+v %v", out, err)
	}
	if n := len(e.imageCards()); n != 0 {
		t.Fatalf("%d questions without an update", n)
	}
	e.a.fakePhone.PublishImage(fake.DefaultImage, "sha256:fake0042", true)
	ask()
	ask()
	cards := e.imageCards()
	if len(cards) != 1 || cards[0].Status != inbox.StatusPending || e.image() == "sha256:fake0042" {
		t.Fatalf("%+v, image %s", cards, e.image())
	}
	if err := e.a.Surfaces.Inbox.Answer(ctx, cards[0].ID, cards[0].Nonce, answerNotNow); err != nil {
		t.Fatal(err)
	}
	ask()
	e.a.fakePhone.PublishImage(fake.DefaultImage, "sha256:fake0043", true)
	ask()
	cards = e.imageCards()
	if len(cards) != 2 {
		t.Fatalf("%+v", cards)
	}
	if out, err := e.a.upkeepPhoneImage(ctx); err != nil || out.Status != "" || e.image() != "sha256:fake0043" {
		t.Fatalf("%+v %v", out, err)
	}
	for _, it := range e.imageCards() {
		if it.Status == inbox.StatusPending {
			t.Fatal("the question outlived the update")
		}
	}
}

func TestAYesInstallsTheUpdateByItself(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t, withUpkeepPoll(time.Millisecond))
	ctx := t.Context()
	e.serviceTime(12 * time.Hour)
	e.a.background(ctx, e.a.Upkeep.Run)
	e.a.fakePhone.PublishImage(fake.DefaultImage, "sha256:fake0042", true)
	if _, err := e.a.askPhoneImage(ctx); err != nil {
		t.Fatal(err)
	}
	it := e.imageCards()[0]
	if err := e.a.Surfaces.Inbox.Answer(ctx, it.ID, it.Nonce, answerInstall); err != nil {
		t.Fatal(err)
	}
	e.until("the update", func() bool { return e.image() == "sha256:fake0042" })
}

func TestAnUpdateWhoseWindowPassedInSleepIsNotInstalledByDay(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t, withUpkeepPoll(time.Millisecond))
	e.a.fakePhone.PublishImage(fake.DefaultImage, "sha256:fake0042", true)
	past, stop := upkeep.JobContext(t.Context(), -time.Hour, false)
	defer stop()
	ctx := upkeep.Beyond(past)
	if out, err := e.a.upkeepPhoneImage(ctx); err != nil || out.Status != upkeep.Late || e.image() == "sha256:fake0042" {
		t.Fatalf("%+v %v %s", out, err, e.image())
	}
}

func TestAJobThatWaitsStopsWhenItsWindowPassedInSleep(t *testing.T) {
	t.Parallel()
	a := &App{upkeepPoll: time.Millisecond}
	past, stop := upkeep.JobContext(t.Context(), -time.Hour, false)
	defer stop()
	ctx, cancel := context.WithTimeout(upkeep.Beyond(past), time.Minute)
	defer cancel()
	if a.until(ctx, func() bool { return false }) || ctx.Err() != nil {
		t.Fatal("it goes on by day")
	}
}

func TestAnUpdateWaitsForTheEndOfACall(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t, withUpkeepPoll(time.Millisecond))
	e.until("the phone is ready", e.a.Fleet.Ready)
	e.a.fakePhone.PublishImage(fake.DefaultImage, "sha256:fake0042", true)
	e.a.fakePhone.Device("phone").Update(func(s *deviceapitest.State) {
		s.Notifications = append(s.Notifications, deviceapi.Notification{Key: "call", Package: "com.example.chat", Category: "call", Ongoing: true})
	})
	ctx, stop := upkeep.JobContext(t.Context(), time.Hour, true)
	defer stop()
	var asked atomic.Int32
	phone := e.a.fakePhone.Device("phone")
	phone.Handle("notifications.list", func(*deviceapitest.Call) (any, error) {
		if asked.Add(1) == 3 {
			stop()
		}
		return map[string]any{"notifications": phone.State().Notifications}, nil
	})
	if out, err := e.a.upkeepPhoneImage(ctx); err != nil || out.Code != codeBusy || e.image() == "sha256:fake0042" {
		t.Fatalf("%+v %v %s", out, err, e.image())
	}
}

func TestAPhoneInUseIsNotIdle(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	e.until("the phone is ready", e.a.Fleet.Ready)
	stop := e.a.Fleet.Watch()
	if e.a.phoneIdle(t.Context()) {
		t.Fatal("somebody watches it")
	}
	stop()
}

func TestAWeeklyBackupOfThePhoneThatWasMissedIsAskedForOnce(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t, withUpkeepPoll(time.Millisecond))
	ctx := t.Context()
	e.serviceTime(12 * time.Hour)
	e.a.background(ctx, e.a.Upkeep.Run)
	e.until("the phone is ready", e.a.Fleet.Ready)
	cards := func() []inbox.InboxItem {
		t.Helper()
		l, _, err := e.a.Surfaces.Inbox.List(ctx, inbox.FilterAll, "", 50)
		if err != nil {
			t.Fatal(err)
		}
		return slices.DeleteFunc(l, func(it inbox.InboxItem) bool { return it.Title != "Back up the phone now?" })
	}
	for range 2 {
		if out, err := e.a.askPhoneCopy(ctx); err != nil || out.Status != upkeep.Skipped || out.Code != codeAsked {
			t.Fatalf("%+v %v", out, err)
		}
	}
	asked := cards()
	if len(asked) != 1 {
		t.Fatalf("%+v", asked)
	}
	if err := e.a.Surfaces.Inbox.Answer(ctx, asked[0].ID, asked[0].Nonce, answerCopy); err != nil {
		t.Fatal(err)
	}
	e.until("the copy", func() bool {
		l, err := e.a.Surfaces.Own.ListPhone(ctx, "", 10)
		return err == nil && len(l.Items) == 1 && l.Items[0].Status == "done"
	})
	if out, err := e.a.askPhoneCopy(ctx); err != nil || out.Status != upkeep.Nothing || len(cards()) != 1 {
		t.Fatalf("%+v %v", out, err)
	}
}

func TestALateBackupOfThePhoneIsAskedForOnceAWeek(t *testing.T) {
	t.Parallel()
	due := time.Unix(1_700_000_000, 0)
	first := copyRef(due.Unix(), due)
	if copyRef(due.Unix(), due.Add(6*24*time.Hour)) != first || copyRef(due.Unix(), due.Add(7*24*time.Hour)) == first {
		t.Fatal(first)
	}
}
