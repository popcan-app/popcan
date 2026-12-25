package backup

import (
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
)

func listed(t *testing.T, svc *Service) map[string]BackupItem {
	t.Helper()
	l, err := svc.List(t.Context(), "", 50)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]BackupItem{}
	for _, it := range l.Items {
		out[it.ID] = it
	}
	return out
}

func TestAPhoneThatCouldNotBeAskedIsAskedAgain(t *testing.T) {
	t.Parallel()
	svc, _, _, c := setup(t)
	ctx := t.Context()
	c.t = time.Now().Add(time.Hour)
	by := ids.New(idPrefix)
	devs := &FakeDevices{CopiesErr: errors.New("the engine does not answer"), Loose: []PhoneCopy{{Ref: "s1", Backup: by, Created: c.t}}}
	svc.SetDevices(devs)
	if err := svc.AdoptCopies(ctx); !errors.Is(err, devs.CopiesErr) || len(listed(t, svc)) != 0 {
		t.Fatal(err, listed(t, svc))
	}
	devs.CopiesErr = nil
	if err := svc.AdoptCopies(ctx); err != nil {
		t.Fatal(err)
	}
	if got := listed(t, svc)[by]; got.Status != "done" || !got.PhoneOnly || len(got.Devices) != 1 {
		t.Fatalf("%+v", got)
	}
}
