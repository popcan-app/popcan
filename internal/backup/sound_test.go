package backup

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/ids"
)

func (r *rig) sound(on bool) {
	r.t.Helper()
	got, err := r.SetPlan(r.t.Context(), BackupPlanChange{Preset: "light", Schedule: "0 18 * * *", Places: []string{places.Here}, Sound: &on})
	if err != nil || got.Sound != on {
		r.t.Fatalf("%+v %v", got, err)
	}
}

func (r *rig) call(media string) string {
	r.t.Helper()
	id := ids.New("tc_")
	for _, q := range []string{
		"INSERT OR IGNORE INTO tel_accounts (id, provider, name, account, hook_id, created_at) VALUES ('ta_1', 'sip', 'Home', 'x', 'h', 1)",
		"INSERT OR IGNORE INTO tel_lines (id, account_id, number, label, accent, caps, created_at) VALUES ('tl_1', 'ta_1', '+15550101', 'Home', 'ok', '[]', 1)",
	} {
		if _, err := r.st.DB.ExecContext(r.t.Context(), q); err != nil {
			r.t.Fatal(err)
		}
	}
	if _, err := r.st.DB.ExecContext(r.t.Context(), "INSERT INTO tel_calls (id, line_id, peer, direction, status, at, media, media_bytes) VALUES (?, 'tl_1', '+15550142', 'in', 'answered', 1, ?, 5)", id, media); err != nil {
		r.t.Fatal(err)
	}
	put(r.t, r.recording(id), "sound of "+id)
	return id
}

func (r *rig) recording(id string) string { return filepath.Join(r.data, dirCalls, id+soundEnd) }

func (r *rig) heard(id string) bool {
	b, err := os.ReadFile(r.recording(id))
	return err == nil && string(b) == "sound of "+id
}

func TestRecordingsComeBackOnlyWithTheirSwitch(t *testing.T) {
	t.Parallel()
	for _, on := range []bool{true, false} {
		r := rigged(t)
		r.sound(on)
		kept, deleted, unfinished := r.call("recording"), r.call("recording"), r.call("")
		put(t, filepath.Join(r.data, dirCalls, "notes.txt"), "x")
		first := r.made()
		if slices.Contains(first.Parts, partSound) != on {
			t.Fatalf("on %v: %v", on, first.Parts)
		}
		if st, err := r.Status(t.Context()); err != nil || st.Sound != 10 {
			t.Fatalf("%d %v", st.Sound, err)
		}
		for _, id := range []string{deleted, unfinished} {
			if err := os.Remove(r.recording(id)); err != nil {
				t.Fatal(err)
			}
		}
		later := r.call("recording")
		if _, err := r.back(t.Context(), first.ID); err != nil {
			t.Fatal(err)
		}
		r.restart()
		if !r.heard(kept) || r.heard(deleted) != on || r.heard(unfinished) || r.heard(later) {
			t.Errorf("on %v: %v %v %v %v", on, r.heard(kept), r.heard(deleted), r.heard(unfinished), r.heard(later))
		}
		if !there(filepath.Join(r.data, dirPrevious, dirCalls, later+soundEnd)) {
			t.Error("a recording from after the backup is gone for good")
		}
	}
}

func TestRecordingsComeBackAfterAStopHalfWay(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.sound(true)
	all := []string{r.call("recording"), r.call("recording")}
	first := r.made()
	for _, id := range all {
		if err := os.Remove(r.recording(id)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.back(t.Context(), first.ID); err != nil {
		t.Fatal(err)
	}
	_ = r.st.Close()
	stop := func(string, string) error { return os.ErrPermission }
	if _, err := applyPending(r.data, stop); err == nil {
		t.Fatal("the restore did not stop")
	}
	if err := os.Rename(r.recording(all[1]), filepath.Join(r.svc.staging(), dirCalls, all[1]+soundEnd)); err != nil {
		t.Fatal(err)
	}
	r.restart()
	for _, id := range all {
		if !r.heard(id) {
			t.Errorf("%s is not back", id)
		}
	}
}

func TestATrialMissesRecordingsThatAreGone(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	if err := r.parts(t.Context(), t.TempDir(), Manifest{Parts: []string{partSound}}, nil); err == nil {
		t.Fatal("a backup without its recordings passes")
	}
}
