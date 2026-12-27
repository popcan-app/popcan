package backup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/devices"
)

func (r *rig) saysFirst(want First) {
	r.t.Helper()
	if st, err := r.Status(r.t.Context()); err != nil || st.First != want {
		r.t.Fatalf("the first backup waits for %q, want %q: %v", st.First, want, err)
	}
}

func (r *rig) saved() {
	r.t.Helper()
	if err := r.KeySaved(r.t.Context(), r.keyNow().id()); err != nil {
		r.t.Fatal(err)
	}
}

func TestTheFirstBackupComesOnceTheKeyIsSavedAndThePhoneIsUp(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	up := false
	r.o.Settled = func(context.Context) bool { return up }
	ticks := func(want int) {
		t.Helper()
		r.tick(t.Context())
		r.tick(t.Context())
		if n := len(r.items()); n != want {
			t.Fatalf("%d backups, want %d", n, want)
		}
	}
	r.saysFirst(FirstKey)
	ticks(0)
	r.saved()
	r.saysFirst(FirstPhone)
	ticks(0)
	up = true
	r.saysFirst(FirstNow)
	ticks(1)
	r.saysFirst("")
	ticks(1)
	for _, it := range r.items() {
		if it.Trigger != triggerSchedule || it.Status != itemDone {
			t.Fatalf("%+v", it)
		}
	}
	if place := r.disk("usb"); r.state(slices.Collect(maps.Keys(r.items()))[0], place) != spotWaiting {
		t.Fatal("a new place waits for the next backup")
	}
}

func TestTheFirstBackupDoesNotWaitForeverForAPhone(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.o.Settled = func(context.Context) bool { return false }
	r.saved()
	r.saysFirst(FirstPhone)
	r.c.t = r.c.t.Add(settleWait)
	r.saysFirst(FirstNow)
}

func TestANewPlaceGetsTheFirstBackupWithoutASavedKey(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	place := r.disk("usb")
	r.tick(t.Context())
	r.tick(t.Context())
	all := r.items()
	if len(all) != 1 {
		t.Fatalf("%+v", all)
	}
	for id := range all {
		if r.state(id, place) != spotDone {
			t.Fatalf("%+v", all[id])
		}
	}
}

func TestAFirstBackupThatFailsRests(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.saved()
	r.svc.SetFree(func() (int64, error) { return 1, nil })
	for range 4 {
		r.tick(t.Context())
	}
	if n := len(r.items()); n != 1 {
		t.Fatalf("%d tries at once", n)
	}
	r.svc.SetFree(func() (int64, error) { return 1 << 40, nil })
	r.c.t = r.c.t.Add(restFirst)
	r.tick(t.Context())
	r.saysFirst("")
}

func TestNoFirstBackupWithoutAPlan(t *testing.T) {
	t.Parallel()
	r, _ := phoned(t)
	r.saved()
	off := BackupPlanChange{Preset: presetOff, Schedule: defaultCron, Places: []string{places.Here}}
	if _, err := r.SetPlan(t.Context(), off); err != nil {
		t.Fatal(err)
	}
	if _, err := r.SetPhonePlan(t.Context(), off); err != nil {
		t.Fatal(err)
	}
	r.tick(t.Context())
	r.tick(t.Context())
	r.saysFirst("")
	if len(r.items()) != 0 || r.PhoneFirst(t.Context()) {
		t.Fatal("a backup without a plan")
	}
}

func TestThePhoneAndEachAppGetAFirstBackup(t *testing.T) {
	t.Parallel()
	r, h := phoned(t)
	ctx := t.Context()
	r.pumped()
	came := r.c.t
	due := func(phone, app bool) {
		t.Helper()
		got, err := r.AppDue(ctx, "notes", came)
		if is := r.PhoneFirst(ctx); is != phone || is != r.PhoneStatus(ctx).First || got != app || err != nil {
			t.Fatalf("phone %v, app %v, want %v and %v: %v", is, got, phone, app, err)
		}
	}
	first := func(want First) {
		t.Helper()
		if st, err := r.AppCopies(ctx, "notes"); err != nil || st.First != want {
			t.Fatalf("the first copy waits for %q, want %q: %v", st.First, want, err)
		}
	}
	due(false, false)
	first(FirstKey)
	r.saved()
	due(true, false)
	first(FirstNow)
	r.c.t = r.c.t.Add(appSettles)
	due(true, true)
	if _, err := r.CreateWeekly(ctx); err != nil || h.stops != 1 {
		t.Fatal(err, h.stops)
	}
	due(false, true)
}

func TestADayWithoutAnyBackupIsTold(t *testing.T) {
	t.Parallel()
	r, _ := phoned(t)
	ctx := t.Context()
	r.pumped()
	wantPhone(t, r.st, "running")
	if _, err := r.st.DB.ExecContext(ctx, "UPDATE devices SET peer_uid = 1"); err != nil {
		t.Fatal(err)
	}
	apps := map[string]time.Time{"notes": r.c.t.Add(time.Hour)}
	is := func(want ...string) {
		t.Helper()
		if got := r.Missing(ctx, apps); !slices.Equal(got, want) {
			t.Fatalf("%v, want %v", got, want)
		}
	}
	is()
	r.c.t = r.c.t.Add(noneAfter)
	is(ThingPhone, ThingPopcan)
	r.c.t = r.c.t.Add(time.Hour)
	is("app:notes", ThingPhone, ThingPopcan)
	r.phoneMade(r.CreateWeekly)
	r.made()
	is("app:notes")
}

func TestABackupOfThePhoneByHandWaitsForItsTurn(t *testing.T) {
	t.Parallel()
	r, h := phoned(t)
	ctx := t.Context()
	r.made()
	if err := r.svc.turn(ctx); err != nil {
		t.Fatal(err)
	}
	r.doing(ctx, BackupWork{Kind: "backup"})
	it, err := r.StartPhone(ctx)
	if err != nil || it.Status != itemRunning || !r.PhoneStatus(ctx).Waiting || h.stops != 0 {
		t.Fatalf("%+v %v", it, err)
	}
	if again, err := r.StartPhone(ctx); err != nil || again.ID != it.ID {
		t.Fatalf("%+v %v", again, err)
	}
	r.end()
	r.svc.Wait()
	if got, err := r.GetPhone(ctx, it.ID); err != nil || got.Status != itemDone || h.stops != 1 || r.PhoneStatus(ctx).Waiting {
		t.Fatalf("%+v %v", got, err)
	}
	if err := r.svc.turn(ctx); err != nil {
		t.Fatal(err)
	}
	r.doing(ctx, BackupWork{Kind: "restore", Thing: ThingPhone})
	if _, err := r.StartPhone(ctx); !errors.Is(err, ErrBusy) {
		t.Fatal("a backup waits for a restore:", err)
	}
	r.end()
}

func TestAWaitingBackupOfThePhoneEndsWithTheServer(t *testing.T) {
	t.Parallel()
	r, h := phoned(t)
	if err := r.svc.turn(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.doing(t.Context(), BackupWork{Kind: "backup"})
	it, err := r.StartPhone(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Close(); err != nil {
		t.Fatal(err)
	}
	if got, err := r.GetPhone(t.Context(), it.ID); err != nil || got.Error != TroubleInterrupted || h.stops != 0 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestAnotherServerInAPlaceIsToldOnce(t *testing.T) {
	t.Parallel()
	r := withApps(t)
	ctx := t.Context()
	place := r.disk("usb")
	r.made()
	for _, app := range []string{"notes", "photos", "wiki"} {
		r.save(app, "x", AppOrder{})
	}
	r.pumped()
	r.told.take()
	other, err := places.Open(places.Options{Keys: t.TempDir(), Areas: t.TempDir(), Disks: r.disks})
	if err != nil {
		t.Fatal(err)
	}
	pl, err := r.book.Get(place)
	if err != nil {
		t.Fatal(err)
	}
	all, err := r.areas(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range all {
		if row.Place != place {
			continue
		}
		a, err := other.Area(ctx, pl, row.Name, engine.NewSecret(r.keyNow().Key), "")
		if err == nil {
			_, err = other.Take(ctx, r.fake, pl, a, places.OffAll)
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Popcan.with(ctx, &row, true, func(engine.Area) error { return nil }); !errors.Is(err, places.ErrTaken) {
			t.Fatal(err)
		}
	}
	if told := r.told.take(); len(told) != 1 || told[0].Why != TroubleTaken || told[0].Place != place {
		t.Fatalf("%+v", told)
	}
}

func TestABackupOfPopcanByHandWaitsForItsTurn(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	ctx := t.Context()
	r.made()
	if err := r.svc.turn(ctx); err != nil {
		t.Fatal(err)
	}
	r.doing(ctx, BackupWork{Kind: "backup", Thing: ThingPhone})
	it, err := r.Create(ctx)
	if err != nil || it.Status != itemRunning {
		t.Fatalf("%+v %v", it, err)
	}
	if again, err := r.Create(ctx); err != nil || again.ID != it.ID {
		t.Fatalf("%+v %v", again, err)
	}
	r.end()
	r.svc.Wait()
	if got, err := r.Get(ctx, it.ID); err != nil || got.Status != itemDone {
		t.Fatalf("%+v %v", got, err)
	}
	for _, kind := range []string{"restore", "move", "start-over"} {
		if err := r.svc.turn(ctx); err != nil {
			t.Fatal(err)
		}
		r.doing(ctx, BackupWork{Kind: kind})
		if _, err := r.Create(ctx); !errors.Is(err, ErrBusy) {
			t.Error(kind, err)
		}
		r.end()
	}
}

type gonePhone struct {
	*handset
	err error
}

func (h gonePhone) Volumes(context.Context) ([]PhoneVolume, error) { return nil, h.err }

func TestAPhoneThatIsNotThereYetLeavesNoCopiesBehind(t *testing.T) {
	t.Parallel()
	r, h := phoned(t)
	var log bytes.Buffer
	r.o.Log = slog.New(slog.NewTextHandler(&log, nil))
	r.SetPhone(gonePhone{h, fmt.Errorf("%w: it starts", devices.ErrUnavailable)})
	r.tick(t.Context())
	if strings.Contains(log.String(), "nothing needs") {
		t.Error(log.String())
	}
	r.SetPhone(gonePhone{h, errors.New("a broken disk")})
	r.tick(t.Context())
	if !strings.Contains(log.String(), "a broken disk") {
		t.Error("what goes wrong is not said:", log.String())
	}
}
