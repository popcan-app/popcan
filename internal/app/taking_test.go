package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

// oldStore has one place that nobody took over yet and one that does not answer.
type oldStore struct {
	copies   []backup.AppCopy
	accepted []string
}

func (o *oldStore) Places(context.Context) (backup.BackupPlaces, error) {
	return backup.BackupPlaces{Suggested: []backup.BackupPlace{{ID: "dead"}, {ID: "usb"}}}, nil
}

func (o *oldStore) AcceptPlace(_ context.Context, id string) (backup.BackupPlaceTest, error) {
	if id == "dead" {
		return backup.BackupPlaceTest{}, errors.New("no answer")
	}
	o.accepted = append(o.accepted, id)
	return backup.BackupPlaceTest{}, nil
}

func (o *oldStore) AppCopies(context.Context, string) (backup.AppState, error) {
	if len(o.accepted) == 0 {
		return backup.AppState{}, nil
	}
	return backup.AppState{Copies: o.copies}, nil
}

func (o *oldStore) ArrivingApps(context.Context) map[string]string { return nil }

func TestTheStoreOfTheLostServerIsTakenOver(t *testing.T) {
	t.Parallel()
	a := &App{Log: store.NopLogger()}
	o := &oldStore{copies: []backup.AppCopy{{ID: "b_half", Status: "running"}, {ID: "b_new", Status: "done"}}}
	a.takePlaces(t.Context(), o)
	if !slices.Equal(o.accepted, []string{"usb"}) {
		t.Errorf("%v", o.accepted)
	}
	o.accepted = nil
	if c, err := a.copyOfLost(t.Context(), o, "notes"); err != nil || c != "b_new" {
		t.Errorf("%q %v", c, err)
	}
	if _, err := a.copyOfLost(t.Context(), &oldStore{}, "notes"); !errors.Is(err, machines.ErrStore) {
		t.Error(err)
	}
}

func TestTheDateOfTheBackupThatWaits(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if got := RestoredFrom(dir); got != 0 {
		t.Error(got)
	}
	if err := os.Mkdir(filepath.Join(dir, "restore"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "restore", "manifest.json"), []byte(`{"created":1766700000123}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := RestoredFrom(dir); got != 1766700000 {
		t.Error(got)
	}
}

func TestAMoveEndsWithItsPart(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	q := serverIn(t, t.TempDir(), "").a
	if err := q.Store.Q.ServerJobCreate(ctx, db.ServerJobCreateParams{ID: "sjob_aaaaaaaaaaaaaaaa", Thing: machines.MainJobs, Kind: "main-move", Step: "warm", Data: `{"was":"m_aaaaaaaaaaaaaaaa"}`, Actor: "owner", StartedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if err := machines.MainBusy(ctx, q.Store.Q); !errors.Is(err, machines.ErrMainMoves) {
		t.Fatal(err)
	}
	if err := q.Settings.Set(ctx, machines.Setting, "false"); err != nil {
		t.Fatal(err)
	}
	if j, err := q.Store.Q.ServerJobLast(ctx, machines.MainJobs); err != nil || j.Stopping == 0 {
		t.Errorf("the move goes on: %+v %v", j, err)
	}
	if err := machines.MainBusy(ctx, q.Store.Q); err != nil {
		t.Error("the apps are held:", err)
	}
	if err := q.Store.Q.DeleteSetting(ctx, machines.Setting); err != nil {
		t.Fatal(err)
	}
	if err := machines.MainBusy(ctx, q.Store.Q); err != nil {
		t.Error("the apps are held by a part that went back to its default:", err)
	}
}

func TestTheAnswerForThePhoneStartsIt(t *testing.T) {
	t.Parallel()
	ctx, dir := t.Context(), t.TempDir()
	a := serverIn(t, dir, "").a
	wants := func(why, want string) {
		t.Helper()
		var got string
		if err := a.Store.DB.QueryRowContext(ctx, "SELECT state FROM devices WHERE id = ?", fleet.PhoneID).Scan(&got); err != nil || got != want {
			t.Errorf("%s: %q %v", why, got, err)
		}
	}
	if _, err := a.Store.DB.ExecContext(ctx, "UPDATE devices SET state = 'stopped'"); err != nil {
		t.Fatal(err)
	}
	if err := a.bringMissing(ctx, "phone", fleet.PhoneID, true); err != nil {
		t.Fatal(err)
	}
	wants("nothing arrives", "stopped")
	if err := errors.Join(os.MkdirAll(filepath.Join(dir, "backups"), 0o700), os.WriteFile(filepath.Join(dir, "backups", "arriving.json"), []byte(`{"id":"`+ids.New("bk_")+`"}`), 0o600)); err != nil {
		t.Fatal(err)
	}
	if err := a.bringMissing(ctx, "phone", fleet.PhoneID, true); err != nil {
		t.Fatal(err)
	}
	wants("the owner's word", "running")
}

func TestTheSignInsOfAgentsDoNotGoAlong(t *testing.T) {
	t.Parallel()
	a := serverIn(t, t.TempDir(), "").a
	again := func() bool {
		return slices.Contains(a.mainChanges(t.Context()), machines.MainChange{Thing: machines.ThingAgents, Fate: "again"})
	}
	if again() {
		t.Error("nobody is signed in")
	}
	if _, err := a.Store.DB.ExecContext(t.Context(), "INSERT INTO agent_connections (id, name, provider, model, kind, created_at, updated_at) VALUES ('c_1', 'Claude', 'claude', '', 'external', 1, 1)"); err != nil {
		t.Fatal(err)
	}
	if !again() {
		t.Error("the page does not say that an agent has to sign in again")
	}
}
