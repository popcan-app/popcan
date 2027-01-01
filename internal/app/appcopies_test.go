package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/copies"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
)

type illCopies struct {
	*runtest.Fake
	err   error
	saved run.Saved
	vault run.Vault
}

func (i *illCopies) Save(_ context.Context, _ string, _ int64, v run.Vault, _ func(devices.Fetched)) (run.Saved, error) {
	i.vault = v
	return i.saved, i.err
}

func TestACopySaysWhichDiskIsMissing(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct{ err, want error }{
		"the disk of the app":      {run.ErrAway, run.ErrAway},
		"the files of the app":     {run.ErrGone, serverapps.ErrNoData},
		"the place of the backups": {engine.ErrPlaceGone, serverapps.ErrPlaceAway},
	} {
		if got := copyFault(t.Context(), x.err); !errors.Is(got, x.want) || errors.Is(got, serverapps.ErrCopy) {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestWhatAMachineSaysAboutACopy(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		err, want error
		trouble   backup.BackupTrouble
	}{
		"disk":      {run.ErrDisk, run.ErrDisk, backup.TroubleNoSpace},
		"away":      {run.ErrUnavailable, run.ErrUnavailable, backup.TroubleInterrupted},
		"placement": {run.ErrPlacement, run.ErrPlacement, backup.TroubleFailed},
		"database":  {run.ErrDatabase, serverapps.ErrCopy, backup.TroubleFailed},
		"damaged":   {engine.ErrDamaged, serverapps.ErrCopy, backup.TroubleDamaged},
	} {
		c := &illCopies{Fake: runtest.NewFake(time.Now), err: x.err}
		by, err := visitor(c, "notes", 1, "", false, 0)
		if err != nil {
			t.Fatal(err)
		}
		_, err = by.Save(t.Context(), engine.Visit{Run: "r", Password: engine.NewSecret("p")}, nil)
		if got := backup.TroubleOf(err); got != x.trouble {
			t.Errorf("%s: %s", name, got)
		}
		if got := copyFault(t.Context(), err); !errors.Is(got, x.want) {
			t.Errorf("%s: %v", name, got)
		}
		if by.Address != copies.Here || c.vault.Run != "r" || c.vault.Password != "p" {
			t.Errorf("%s: %+v", name, by)
		}
	}
	c := &illCopies{Fake: runtest.NewFake(time.Now), saved: run.Saved{Snapshot: "s", Unread: 1}}
	by, _ := visitor(c, "notes", 1, "", false, 0)
	if s, err := by.Save(t.Context(), engine.Visit{}, nil); !errors.Is(err, engine.ErrPartly) || s.ID != "s" || s.Unread != 1 {
		t.Error(s, err)
	}
}

func TestAnAppIsStoppedRightBeforeItIsRead(t *testing.T) {
	t.Parallel()
	c := &illCopies{Fake: runtest.NewFake(time.Now), saved: run.Saved{Snapshot: "s"}}
	by, err := visitor(c, "notes", 1, "", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	no := errors.New("no")
	for _, fails := range []error{no, nil} {
		s, err := begun(by, func(context.Context) error {
			if c.vault.Run != "" {
				t.Error("it was read before")
			}
			return fails
		}).Save(t.Context(), engine.Visit{Run: "r"}, nil)
		if !errors.Is(err, fails) || (s.ID == "s") != (fails == nil) || (c.vault.Run == "r") != (fails == nil) {
			t.Error(s, err, c.vault)
		}
	}
}

func TestAnUpdateTakesNoCopyWithAGap(t *testing.T) {
	t.Parallel()
	x := backup.AppCopy{ID: "bk_1", Unread: 1}
	if _, err := whole(serverapps.CopyOrder{Trigger: serverapps.CopyBeforeUpdate}, x); !errors.Is(err, serverapps.ErrCopy) {
		t.Error(err)
	}
	if _, err := whole(serverapps.CopyOrder{Trigger: serverapps.CopyByHand, Whole: true}, x); !errors.Is(err, serverapps.ErrCopy) {
		t.Error("an app is put away with files missing:", err)
	}
	if c, err := whole(serverapps.CopyOrder{Trigger: serverapps.CopyPlanned}, x); err != nil || c.ID != "bk_1" {
		t.Error(c, err)
	}
}

func TestATrialThatWasCutSaysNothing(t *testing.T) {
	t.Parallel()
	c := appCopies{tell: func(context.Context, string) { t.Error("the owner is told that a copy is bad") }}
	if err := c.Tried(t.Context(), "notes", "bk_x", copyFault(t.Context(), errors.Join(engine.ErrElsewhere, engine.ErrInterrupted))); err != nil {
		t.Error(err)
	}
}
