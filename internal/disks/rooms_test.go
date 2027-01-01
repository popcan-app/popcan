package disks

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/disks/rooms"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

func TestADiskThatWasFilledSinceTheLastReport(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.disk(big, "b", wire.DiskHere)
	r.here.Disks[0].Free = 3000 * gb
	r.look()
	left, asked := int64(8*gb), ""
	r.o.Left = func(folder string) int64 { asked = folder; return left }
	for _, c := range []struct {
		left, free int64
		why        string
	}{{8 * gb, 8 * gb, rooms.WhyFull}, {3500 * gb, 3000 * gb, ""}, {-1, 3000 * gb, ""}} {
		left = c.left
		all, err := r.Rooms(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := rooms.Find(all, "", big); got.Free != c.free || got.Why != c.why {
			t.Errorf("%d are free: %+v", c.left, got)
		}
	}
	if filepath.Base(asked) != big || r.here.Disks[0].Free != 3000*gb {
		t.Error(asked, r.here.Disks[0].Free)
	}
}

func TestWhereSomethingNewCanGo(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	choices := func() []rooms.DiskRoom {
		t.Helper()
		all, err := r.Rooms(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return all
	}
	if all := choices(); len(all) != 1 || all[0].Disk != "" || all[0].Free != 100*gb || all[0].Why != "" || rooms.Offer(all, rooms.App) != nil {
		t.Fatalf("%+v", all)
	}
	r.disk(big, "b", wire.DiskHere)
	r.look()
	if err := r.Set(t.Context(), big, DiskChange{Name: "Big"}); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		state wire.DiskState
		free  int64
		why   string
		low   bool
	}{
		"here":        {wire.DiskHere, 3000 * gb, "", false},
		"almost full": {wire.DiskHere, 40 * gb, "", true},
		"full":        {wire.DiskHere, 8 * gb, rooms.WhyFull, true},
		"away":        {wire.DiskAway, -1, rooms.WhyAway, false},
		"held":        {wire.DiskHeld, -1, rooms.WhyAway, false},
		"read-only":   {wire.DiskReadOnly, 3000 * gb, rooms.WhyReadOnly, false},
		"broken":      {wire.DiskBroken, -1, rooms.WhyTrouble, false},
		"a new word":  {wire.DiskUnknown, -1, rooms.WhyTrouble, false},
	} {
		r.here.Disks[0].State, r.here.Disks[0].Free = c.state, c.free
		got, ok := rooms.Find(choices(), "", big)
		if !ok || got.Why != c.why || got.Low != c.low || got.Name != "Big" || got.Free != c.free {
			t.Errorf("%s: %+v", name, got)
		}
	}
	r.here.Disks[0].State = wire.DiskClosed
	if _, ok := rooms.Find(choices(), "", big); ok {
		t.Error("a disk that was taken out is offered")
	}
	r.here.Disks[0].State, r.here.Disks[0].Free = wire.DiskHere, 3000*gb
	if err := r.Set(t.Context(), big, DiskChange{Name: "Big", Comes: true}); err != nil {
		t.Fatal(err)
	}
	if _, ok := rooms.Find(choices(), "", big); ok {
		t.Error("a disk that comes and goes is offered")
	}
	r.others = []Machine{{ID: "m_main", Main: true, Disks: r.here}, {ID: "m_attic", Name: "Attic", Away: true}}
	if got, ok := rooms.Find(choices(), "m_attic", ""); !ok || got.Why != rooms.WhyServer || got.Server != "Attic" {
		t.Errorf("%+v", got)
	}
}

func TestTheDisksTheKernelHasAreSeen(t *testing.T) {
	t.Parallel()
	at := filepath.Join(Dir, big)
	files := map[string]string{
		mountsFile:                  "40 36 0:50 / " + at + " rw,nosuid,nodev shared:5 - btrfs /dev/sdb1 rw\n41 36 0:51 / " + Dir + "/guest rw - btrfs /dev/sdc1 rw\n",
		filepath.Join(at, markFile): "popcan-disk 1\nid " + big + "\n",
	}
	eyes := Eyes{ReadFile: func(path string) ([]byte, error) { return []byte(files[path]), nil }}
	if got := eyes.See(); !slices.Equal(got, []Seen{{ID: big, Ready: true, Folder: at, Device: "0:50", Free: -1}}) {
		t.Errorf("%+v", got)
	}
	eyes.Here = func() *wire.Disks {
		return &wire.Disks{Disks: []wire.Disk{{ID: copies, State: wire.DiskAway, Free: -1}, {ID: big, State: wire.DiskHere, Free: 7, Size: 9}}}
	}
	if got := eyes.See(); !slices.Equal(got, []Seen{{ID: big, Ready: true, Folder: at, Device: "0:50", Free: 7, Size: 9}, {ID: copies, Free: -1}}) {
		t.Errorf("%+v", got)
	}
}
