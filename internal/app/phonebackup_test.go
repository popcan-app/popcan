package app

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/doctor"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestTheDoctorWarnsOfAPhoneThatIsOnlyHere(t *testing.T) {
	t.Parallel()
	if r := onlyOneCopy(true, nil); r.Status != doctor.Warn || r.ID != "phone-backup" || r.Detail == "" {
		t.Errorf("%+v", r)
	}
	if r := onlyOneCopy(false, nil); r.Detail != "" {
		t.Errorf("%+v", r)
	}
	if r := onlyOneCopy(true, errors.New("no rows")); r.Detail != "" {
		t.Errorf("%+v", r)
	}
	a := mailApp(t)
	if err := a.Settings.Set(t.Context(), machines.Setting, "true"); err != nil {
		t.Fatal(err)
	}
	if r := a.phoneBackupCheck(t.Context()); r.Detail != "" {
		t.Errorf("without a backup of the phone: %+v", r)
	}
}

func TestTheDoctorNamesWhatWasNeverBackedUp(t *testing.T) {
	t.Parallel()
	if r := neverBackedUp(nil); r.Detail != "" {
		t.Fatalf("%+v", r)
	}
	r := neverBackedUp([]string{"app:notes", backup.ThingPhone, backup.ThingPopcan})
	if r.ID != "no-backup" || r.Status != doctor.Warn || !strings.Contains(r.Detail, "of notes, the phone, Popcan;") {
		t.Fatalf("%+v", r)
	}
}

func TestTheDoctorDoesNotAskForBackupsOfRemovedApps(t *testing.T) {
	t.Parallel()
	got := keptApps([]db.ServerApp{{ID: "notes", Plan: "x", State: string(serverapps.Running)}, {ID: "old", Plan: "x", State: string(serverapps.Removed)}, {ID: "draft"}})
	if _, ok := got["notes"]; !ok || len(got) != 1 {
		t.Errorf("%v", got)
	}
}

func TestTheDoctorOfTheCommandLineNamesWhatWasNeverBackedUp(t *testing.T) {
	t.Parallel()
	ctx, dir := t.Context(), t.TempDir()
	cfg := config.Config{DataDir: dir}
	if r, err := DoctorBackups(ctx, cfg, time.Now); err != nil || r.Detail != "" {
		t.Fatalf("before the first start: %+v %v", r, err)
	}
	if _, err := os.Stat(cfg.DatabasePath()); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("it made a database")
	}
	a := serverIn(t, dir, "").a
	if err := a.Surfaces.Own.EnsureKey(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Surfaces.Own.SetPlan(ctx, backup.BackupPlanChange{Preset: "light", Schedule: "0 4 * * *", Places: []string{"here"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Store.DB.ExecContext(ctx, "INSERT INTO server_apps (id, title, plan, placement, state, since, created_at) VALUES ('notes', 'Notes', 'h', 1, 'stopped', 1, 1)"); err != nil {
		t.Fatal(err)
	}
	if r, err := DoctorBackups(ctx, cfg, time.Now); err != nil || r.Detail != "" {
		t.Fatalf("on the first day: %+v %v", r, err)
	}
	later := func() time.Time { return time.Now().Add(48 * time.Hour) }
	r, err := DoctorBackups(ctx, cfg, later)
	if err != nil || r.Status != doctor.Warn || !strings.Contains(r.Detail, "of notes, Popcan;") {
		t.Fatalf("%+v %v", r, err)
	}
	var out strings.Builder
	if _ = doctor.Run(ctx, doctor.Host(), &out, r); !strings.Contains(out.String(), "no-backup") {
		t.Error(out.String())
	}
}
