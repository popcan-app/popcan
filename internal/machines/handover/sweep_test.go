package handover

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines/role"
)

const shed = "m_shedshedshedshed"

func there(b *box, name string) bool {
	_, err := os.Lstat(filepath.Join(b.data, name))
	return err == nil
}

func TestTheServerBeforeTheLastOneForgets(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.start()
	arrives(t, w)
	if got := w.moves(shed); got != "done " {
		t.Fatal(got, w.says())
	}
	time.Sleep(20 * sweepRests * quickly.look)
	if !there(w.boxes[home], database) || !there(w.boxes[attic], database) {
		t.Fatal("old data went before the new server had a backup")
	}
	w.mu.Lock()
	w.saved = time.Now().Add(time.Hour)
	w.mu.Unlock()
	w.until("the first server without its data", func() bool {
		return !there(w.boxes[home], database) && !there(w.boxes[home], "machine/main.key")
	})
	if !there(w.boxes[home], "backups/area") {
		t.Error("the backups went as well")
	}
	time.Sleep(5 * sweepRests * quickly.look)
	if !there(w.boxes[attic], database) || !there(w.boxes[attic], "machine/main.key") {
		t.Error("the server before went before its time")
	}
}

func TestACopyOfAMoveThatWasUndoneGoesLater(t *testing.T) {
	t.Parallel()
	for known, name := range map[bool]string{true: "of a job that ended here", false: "of a job nobody knows here"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.start()
			w.mu.Lock()
			w.hidden = true
			w.mu.Unlock()
			if got := w.moves(attic); got != "back address" {
				t.Fatal(got)
			}
			job := "sjob_aaaaaaaaaaaaaaaa"
			if known {
				job = w.job().ID
			}
			b := w.boxes[shed]
			must(t, os.MkdirAll(filepath.Join(b.data, Coming), 0o700))
			must(t, os.WriteFile(filepath.Join(b.data, Coming, "vault.key"), []byte("key"), 0o600))
			must(t, role.Change(b.machine(), role.Role{State: role.Waits, Job: job}, false, time.Now()))
			if known {
				w.until("the end of the copy", func() bool {
					r, err := role.Read(b.machine())
					return err == nil && r.Code == codeDropped && !there(b, Coming)
				})
				return
			}
			time.Sleep(20 * sweepRests * quickly.look)
			if !there(b, Coming) {
				t.Error("what may be the only copy was deleted")
			}
		})
	}
}
