package backup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine/restic"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/backup/places"
)

func realRig(t *testing.T) *rig {
	t.Helper()
	r := rigged(t)
	r.real, r.c.t = restic.New(enginetest.Local{Program: enginetest.Program(t, restic.Version), Cache: t.TempDir()}), time.Now()
	r.wire()
	put(t, filepath.Join(r.data, nameKey), strings.Repeat("k", 32))
	put(t, filepath.Join(r.data, dirSkills, "shop", "SKILL.md"), "words")
	r.number("before")
	return r
}

func (r *rig) firstReal() OwnBackup {
	r.t.Helper()
	it, err := r.CreateNow(r.t.Context())
	if err != nil || it.Status != itemDone {
		r.t.Fatalf("%+v %v", it, err)
	}
	return it
}

func TestResticCopiesChecksAndChangesTheKey(t *testing.T) {
	t.Parallel()
	r := realRig(t)
	usb := r.disk("usb")
	first := r.firstReal()
	r.pumped()
	if r.state(first.ID, places.Here) != spotDone || r.state(first.ID, usb) != spotDone {
		t.Fatalf("%+v", r.items())
	}
	old := r.keyNow()
	if _, err := r.ChangeKey(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.pumped()
	if k := r.keyNow(); k.Key == old.Key || len(k.Old) != 0 {
		t.Fatal("the change of the key did not end")
	}
	r.c.t = r.c.t.Add(40 * 24 * time.Hour)
	if n, err := r.Upkeep(t.Context()); err != nil || n == 0 {
		t.Fatal(n, err)
	}
	if told := r.told.take(); len(told) != 0 {
		t.Fatalf("%+v", told)
	}
}

// TestResticRestoresHereAndOnAnotherServer moves with the two folders that takes.
func TestResticRestoresHereAndOnAnotherServer(t *testing.T) {
	t.Parallel()
	r := realRig(t)
	first := r.firstReal()
	put(t, filepath.Join(r.data, dirSkills, "shop", "SKILL.md"), "other words")
	r.number("after")
	if res, err := r.back(t.Context(), first.ID); err != nil || res.Copy == "" {
		t.Fatalf("%+v %v", res, err)
	}
	r.restart()
	r.pumped()
	if b, err := os.ReadFile(filepath.Join(r.data, dirSkills, "shop", "SKILL.md")); r.numbered() != "before" || string(b) != "words" || err != nil {
		t.Fatalf("%q %q %v", r.numbered(), b, err)
	}

	next := rigged(t)
	next.real, next.c.t = r.real, r.c.t
	for _, dir := range []string{dirBackups, dirKeys} {
		if err := os.RemoveAll(filepath.Join(next.data, dir)); err != nil {
			t.Fatal(err)
		}
		if err := os.CopyFS(filepath.Join(next.data, dir), os.DirFS(filepath.Join(r.data, dir))); err != nil {
			t.Fatal(err)
		}
	}
	next.wire()
	next.pumped()
	if got := next.items(); len(got) != len(r.items()) {
		t.Fatalf("%+v", got)
	}
	if res, err := next.back(t.Context(), first.ID); err != nil {
		t.Fatalf("%+v %v", res, err)
	}
	next.restart()
	if next.numbered() != "before" {
		t.Fatal(next.numbered())
	}
}

func TestResticKeysOfALostAreaStayOutOfTheNewOne(t *testing.T) {
	t.Parallel()
	r := realRig(t)
	r.firstReal()
	if err := os.RemoveAll(r.area(places.Here).Reach.Folder); err != nil {
		t.Fatal(err)
	}
	here, err := r.book.Get(places.Here)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := r.ask(t.Context(), here); err != nil || !got.Made {
		t.Fatalf("%+v %v", got, err)
	}
	r.restart()
	r.pumped()
	r.firstReal()
}
