//go:build it && linux

package podman

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/disks"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// itDisk is the second disk scripts/it-apps.sh makes: a file system in a file, seen as the server sees one.
type itDisk struct {
	t          *testing.T
	id, device string

	mu sync.Mutex
	in bool
}

func secondDisk(t *testing.T) *itDisk {
	t.Helper()
	id, device, _ := strings.Cut(os.Getenv("POPCAN_IT_APPS_DISK"), " ")
	if device == "" {
		t.Skip("the kernel has no second disk for this")
	}
	d := &itDisk{t: t, id: id, device: device, in: true}
	t.Cleanup(func() { d.plug(true) })
	return d
}

func (d *itDisk) folder() string { return filepath.Join(disks.Dir, d.id) }

func (d *itDisk) see() []Disk {
	d.mu.Lock()
	state := wire.DiskAway
	if d.in {
		state = wire.DiskHere
	}
	d.mu.Unlock()
	out := []Disk{}
	for _, x := range (disks.Eyes{Here: func() *wire.Disks { return &wire.Disks{Disks: []wire.Disk{{ID: d.id, State: state, Free: -1}}} }}).See() {
		out = append(out, Disk(x))
	}
	return out
}

// plug does what root does: it says that the disk is gone, and lets go of it once the apps have ended.
func (d *itDisk) plug(in bool) {
	d.mu.Lock()
	was := d.in
	if !in {
		d.in = false
	}
	d.mu.Unlock()
	if was == in {
		return
	}
	top := func(word string, args ...string) {
		d.must("mount", "-o", "remount,rw", disks.Dir)
		d.must(word, args...)
		d.must("mount", "-o", "remount,ro", disks.Dir)
	}
	if !in {
		var err error
		for range 60 {
			if err = exec.Command("umount", d.folder()).Run(); err == nil {
				top("rmdir", d.folder())
				return
			}
			time.Sleep(500 * time.Millisecond)
		}
		d.t.Errorf("something still holds the disk: %v", err)
		return
	}
	if _, err := os.Stat(d.folder()); err != nil {
		top("mkdir", d.folder())
		d.must("mount", "-t", "btrfs", "-o", "nosuid,nodev,noatime", d.device, d.folder())
	}
	d.mu.Lock()
	d.in = true
	d.mu.Unlock()
}

func (d *itDisk) must(word string, args ...string) {
	if out, err := exec.Command(word, args...).CombinedOutput(); err != nil {
		d.t.Errorf("%s %v: %v %s", word, args, err, out)
	}
}

func (d *itDisk) config(c *Config) { c.Disks = d.see }

func TestITServerAppsLieOnAnotherDisk(t *testing.T) {
	d := secondDisk(t)
	b := itRuntime(t, d.config)
	s := b.shell("one", "echo kept >>/data/x; echo end; sleep 1000", nil)
	s.Seat = d.id
	if err := b.start(t, s); err != nil {
		t.Fatal(err)
	}
	b.saying(t, "one", "end\n")
	at := filepath.Join(d.folder(), "apps/data/one/data/x")
	if text, err := os.ReadFile(at); err != nil || string(text) != "kept\n" {
		t.Fatalf("%q %v", text, err)
	}
	if _, err := os.Stat(filepath.Join(b.c.Folders, "data/one")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the main disk has a folder of the app too", err)
	}
	if text, err := os.ReadFile(filepath.Join(d.folder(), cardName("one"))); err != nil || !strings.Contains(string(text), `"placement":1`) {
		t.Fatalf("%s %v", text, err)
	}
	if _, err := b.StartCarry(t.Context(), "one", 1, run.Carry{Job: "sjob_a", Side: run.Give}); err != nil {
		t.Fatal(err)
	}
	if err := b.EndCarry(t.Context(), "one", 1, run.Carry{Job: "sjob_a", Side: run.Give}); err != nil {
		t.Fatal(err)
	}
	b.measure(t.Context())
	if all, err := b.State(t.Context()); err != nil || len(all) != 1 || all[0].Disk <= 0 {
		t.Fatalf("%+v %v", all, err)
	}
	if err := errors.Join(b.Stop(t.Context(), "one", 1), b.Remove(t.Context(), "one", 1, true)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"apps/data/one", cardName("one")} {
		if _, err := os.Stat(filepath.Join(d.folder(), name)); !errors.Is(err, os.ErrNotExist) {
			t.Error(name, err)
		}
	}
}

func TestITServerAppsLookAtTheDiskAndNotAtItsFolder(t *testing.T) {
	d := secondDisk(t)
	lie := false
	b := itRuntime(t, func(c *Config) {
		c.Disks = func() []Disk {
			all := d.see()
			if lie && len(all) == 1 {
				all[0].Device = "0:1"
			}
			return all
		}
	})
	b.halt()
	s := b.shell("one", "echo kept >>/data/x; echo end; sleep 1000", nil)
	s.Seat = d.id
	if err := errors.Join(b.Pull(t.Context(), []spec.Image{busybox}, nil), b.Prepare(t.Context(), s)); err != nil {
		t.Fatal(err)
	}
	lie = true
	if err := b.Start(t.Context(), "one", 1, 0); !errors.Is(err, run.ErrAway) {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(d.folder(), "apps/data/one/data/x")); !errors.Is(err, os.ErrNotExist) {
		t.Error("it ran", err)
	}
	lie = false
	if err := b.Start(t.Context(), "one", 1, 0); err != nil {
		t.Fatal(err)
	}
}

func TestITServerAppsThatAreGoneFromTheirDiskDoNotBeginEmpty(t *testing.T) {
	d := secondDisk(t)
	b := itRuntime(t, d.config)
	s := b.shell("one", "echo kept >>/data/x; echo end; sleep 1000", nil)
	s.Seat = d.id
	if err := b.start(t, s); err != nil {
		t.Fatal(err)
	}
	b.saying(t, "one", "end\n")
	if err := errors.Join(b.Stop(t.Context(), "one", 1), os.RemoveAll(filepath.Join(d.folder(), "apps/data/one"))); err != nil {
		t.Fatal(err)
	}
	for what, err := range map[string]error{"a start": b.Start(t.Context(), "one", 1, 0), "a change": b.Prepare(t.Context(), s)} {
		if !errors.Is(err, run.ErrGone) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if got := stateOf(t, b.Runtime, "one"); got.Why != run.WhyGone {
		t.Errorf("%+v", got)
	}
	s.Placement = 2
	// A cut after the new number was written down, with the plan of the old one still there.
	if err := b.put("one", func(x *record) { x.Placement = 2 }); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(b.Prepare(t.Context(), s), b.Start(t.Context(), "one", 2, 0)); err != nil {
		t.Fatal("under a new number it is a new app:", err)
	}
}
