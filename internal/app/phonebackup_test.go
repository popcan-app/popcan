package app

import (
	"errors"
	"testing"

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
