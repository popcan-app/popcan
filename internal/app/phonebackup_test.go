package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/doctor"
	"github.com/popcan-app/popcan/internal/machines"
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
