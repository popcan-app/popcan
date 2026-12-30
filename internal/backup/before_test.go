package backup

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// restoredRig is a server just after a restore. With tight the disk has room for the restore, but not for a backup first.
func restoredRig(t *testing.T, tight bool, waits time.Duration) (r *rig, first, copied string) {
	t.Helper()
	r, one, _ := stopRig(t)
	put(t, filepath.Join(r.data, nameKey), "key of now")
	r.c.t = time.Now()
	if tight {
		r.svc.SetFree(func() (int64, error) { return one.Size + spare + 1, nil })
	}
	last, err := r.back(t.Context(), one.ID)
	if err != nil {
		t.Fatal(err)
	}
	r.svc.SetFree(nil)
	r.restart()
	r.c.t = time.Now()
	if waits > 0 {
		at := time.Now().Add(waits)
		if err := os.Chtimes(filepath.Join(r.data, dirPrevious), at, at); err != nil {
			t.Fatal(err)
		}
		r.c.t = at
	}
	if err := os.Remove(filepath.Join(r.data, keptApps)); err != nil {
		t.Fatal(err)
	}
	return r, one.ID, last.Copy
}

func (r *rig) readable() bool {
	return there(filepath.Join(r.data, dirPrevious, nameKey)) || there(filepath.Join(r.data, dirPrevious, nameDB))
}

func TestTheDatabaseAndKeyOfBeforeGoWhenABackupHasThem(t *testing.T) {
	t.Parallel()
	r, _, copied := restoredRig(t, false, 0)
	if copied == "" || !r.readable() {
		t.Fatalf("the rig is wrong: %q", copied)
	}
	put(t, filepath.Join(r.data, dirPrevious, dirCalls, "x.wav"), "sound")
	put(t, filepath.Join(r.data, keptApps), "")
	r.tick(t.Context())
	if !r.readable() {
		t.Fatal("they went while the server apps still have to be settled from them")
	}
	if err := os.Remove(filepath.Join(r.data, keptApps)); err != nil {
		t.Fatal(err)
	}
	r.c.t = time.Now()
	r.tick(t.Context())
	if r.readable() {
		t.Fatal("the old database and key can still be read")
	}
	if !there(filepath.Join(r.data, dirPrevious, dirCalls, "x.wav")) {
		t.Fatal("what no backup has went too")
	}
	if _, err := r.back(t.Context(), copied); err != nil {
		t.Fatal(err)
	}
	r.restart()
	if b, _ := os.ReadFile(filepath.Join(r.data, nameKey)); string(b) != "key of now" || r.numbered() != "after" {
		t.Fatalf("the way back does not lead to what was there: %q %q", b, r.numbered())
	}
}

func TestWithoutABackupTheDatabaseAndKeyOfBeforeStayADay(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		tight bool
		waits time.Duration
	}{"no room for a backup": {tight: true}, "changes after the backup": {waits: 2 * time.Hour}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, _, _ := restoredRig(t, x.tight, x.waits)
			r.tick(t.Context())
			st, err := r.Status(t.Context())
			if err != nil || !r.readable() || st.LastRestore == nil || st.LastRestore.Readable == 0 {
				t.Fatalf("the only way back went, or nobody says that it is readable: %+v %v", st.LastRestore, err)
			}
			r.c.t = time.Unix(st.LastRestore.Readable, 0).Add(time.Second)
			r.tick(t.Context())
			if st, err = r.Status(t.Context()); err != nil || r.readable() || st.LastRestore.Readable != 0 {
				t.Fatalf("still readable after a day: %+v %v", st.LastRestore, err)
			}
			if !there(filepath.Join(r.data, dirPrevious)) {
				t.Fatal("the rest went early")
			}
		})
	}
}
