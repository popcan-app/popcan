package disks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

const (
	big    = "0b1e7a52-3c4d-4e5f-8a9b-0c1d2e3f4a5b"
	copies = "7f6e5d4c-3b2a-4190-8f7e-6d5c4b3a2918"
	start  = 1798790400
)

func print(c string) string { return strings.Repeat(c, 64) }

// rig is the service with a root, a clock and holders of the test.
type rig struct {
	*Service
	t       *testing.T
	now     time.Time
	here    *wire.Disks
	others  []Machine
	wishes  []wire.DiskWish
	far     []wire.DiskWish
	tellErr error
	lying   []Lying
	holdErr error
	told    []string
	push    []bool
	files   map[string]string
	quiet   bool
}

func newRig(t *testing.T) *rig {
	t.Helper()
	st, err := store.Open(t.Context(), storetest.In(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	r := &rig{t: t, now: time.Unix(start, 0), files: map[string]string{}}
	r.here = &wire.Disks{Boot: "1", At: start, Kind: "pc", Drives: []wire.Drive{{Print: print("a"), Size: 250 * gb, Bus: "nvme", Contents: wire.DriveSystem, Serial: "SYS1"}}}
	r.Service = New(Options{
		Store: st, Now: func() time.Time { return r.now },
		Here:     func() *wire.Disks { return r.here },
		Machines: func(context.Context) ([]Machine, error) { return slices.Clone(r.others), nil },
		Room:     func() (int64, int64) { return 100 * gb, 240 * gb },
		TellHere: func(w wire.DiskWish) error {
			if r.tellErr == nil {
				r.wishes = append(r.wishes, w)
			}
			return r.tellErr
		},
		Tell: func(_ context.Context, _ string, w wire.DiskWish) error {
			r.far = append(r.far, w)
			return r.tellErr
		},
		Holders: []Holder{HolderFunc(func(context.Context, string) ([]Lying, error) { return r.lying, r.holdErr })},
		Notice: func(_ context.Context, title, _ string, push bool) error {
			r.told, r.push = append(r.told, title), append(r.push, push)
			return nil
		},
		Quiet: func(context.Context) bool { return r.quiet },
		ReadFile: func(path string) ([]byte, error) {
			if text, ok := r.files[path]; ok {
				return []byte(text), nil
			}
			return nil, os.ErrNotExist
		},
	})
	return r
}

// disk puts a disk of Popcan into the report, in this state.
func (r *rig) disk(id, letter string, state wire.DiskState) *wire.Disk {
	r.here.Drives = append(r.here.Drives, wire.Drive{
		Print: print(letter), Size: 4000 * gb, Bus: "sata", Turning: true, Contents: wire.DrivePopcan, Serial: "SN" + letter,
		Parts: []wire.DrivePart{{Number: 1, Size: 3999 * gb, Type: "btrfs", ID: id}},
	})
	r.here.Disks = append(r.here.Disks, wire.Disk{ID: id, State: state, Size: 3999 * gb, Free: 3000 * gb})
	return &r.here.Disks[len(r.here.Disks)-1]
}

func (r *rig) drive(letter string, contents wire.DriveContents) *wire.Drive {
	r.here.Drives = append(r.here.Drives, wire.Drive{Print: print(letter), Size: 2000 * gb, Bus: "sata", Contents: contents, Serial: "WD" + letter + "1234"})
	return &r.here.Drives[len(r.here.Drives)-1]
}

// unplug takes the drive of a disk away.
func (r *rig) unplug(id string, state wire.DiskState) {
	r.here.Drives = slices.DeleteFunc(r.here.Drives, func(v wire.Drive) bool {
		return slices.ContainsFunc(v.Parts, func(p wire.DrivePart) bool { return p.ID == id })
	})
	for i := range r.here.Disks {
		if r.here.Disks[i].ID == id {
			r.here.Disks[i].State, r.here.Disks[i].Free = state, -1
		}
	}
}

func (r *rig) pass(d time.Duration) {
	r.now = r.now.Add(d)
	r.here.At = r.now.Unix()
}

// ends is root's word about the last wish.
func (r *rig) ends(code, made string) {
	w := r.wishes[len(r.wishes)-1]
	r.here.Did, r.here.Number, r.here.Ended, r.here.EndedAt, r.here.Made = w.Do, w.Number, code, r.now.Unix(), made
}

func (r *rig) list() DiskServer {
	r.t.Helper()
	l, err := r.List(r.t.Context())
	if err != nil || len(l.Servers) == 0 {
		r.t.Fatal(l, err)
	}
	return l.Servers[0]
}

func (r *rig) one(id string) Disk {
	r.t.Helper()
	for _, d := range r.list().Disks {
		if d.ID == id {
			return d
		}
	}
	r.t.Fatalf("no disk %s", id)
	return Disk{}
}

func (r *rig) look() {
	r.t.Helper()
	if err := r.round(r.t.Context()); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) heard(want ...string) {
	r.t.Helper()
	if !slices.Equal(r.told, want) {
		r.t.Errorf("told %q, not %q", r.told, want)
	}
	r.told, r.push = nil, nil
}

// The panel goes through these lists without asking whether they are there.
func TestAListWithNothingInItIsNoNull(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.here = Parse(example(t, "report.txt"))
	r.here.Damaged, r.here.Guest.Folders, r.here.Guest.Count = nil, nil, 0
	for i := range r.here.Disks {
		r.here.Disks[i].Damage, r.here.Disks[i].Errors = 0, 0
	}
	b, err := json.Marshal(r.list())
	if err != nil || !bytes.Contains(b, []byte(`"folders":[]`)) || bytes.Contains(b, []byte("null")) {
		t.Errorf("%v %s", err, b)
	}
}

func TestTheListIsWhatRootSays(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.here = Parse(example(t, "report.txt"))
	for i := range r.here.Drives {
		r.here.Drives[i].Health = &wire.DriveHealth{At: start - 3600}
	}
	r.lying = []Lying{{"", DiskThing{Kind: "popcan", Title: "Popcan", Bytes: 1, Backup: "disk"}}, {big, DiskThing{Kind: "storage", Title: "Photos", Bytes: 5}}, {big, DiskThing{Kind: "backups", Title: "B", Bytes: 9}}}
	v := r.list()
	if v.State != "works" || v.Kind != "pc" || v.At != start || len(v.Disks) != 3 || len(v.New) != 3 || v.Guest == nil || v.Guest.Count != 15 || v.Order != nil {
		t.Fatalf("%+v", v)
	}
	if m := v.Disks[0]; !m.Main || m.Free != 100*gb || m.Size != 240*gb || m.Low != "" || m.Health != healthFine || len(m.Things) != 1 || m.Drives[0].Erase.Refused != refusedUsed {
		t.Errorf("main: %+v", m)
	}
	if b := r.one(big); b.Name != "Disk 1" || b.Free != 3_100_000_000_000 || b.Health != healthSoon || b.Why[0].What != "damage" || b.Work == nil || b.Work.Percent != 42 || len(b.Damaged) != 1 ||
		len(b.Things) != 2 || b.Things[0].Title != "B" || b.Drives[0].Erase.Refused != refusedListed || b.Drives[0].Parts[0].Disk != big {
		t.Errorf("big: %+v", b)
	}
	if c := r.one(copies); c.Name != "Disk 2" || c.State != "away" || c.Free != -1 || c.Health != healthSilent || c.Drives == nil {
		t.Errorf("away: %+v", c)
	}
	usb, empty, member := v.New[0], v.New[1], v.New[2]
	if usb.Erase != (DiskEraseAnswer{By: "serial"}) || usb.Advice == nil || usb.Advice.Do != "backups" || usb.Parts[1].Label != "FAMILY Ü" {
		t.Errorf("usb: %+v", usb)
	}
	if empty.Erase != (DiskEraseAnswer{}) || empty.Advice == nil || *empty.Advice != (DiskAdvice{"replace", big}) {
		t.Errorf("empty: %+v %+v", empty, empty.Advice)
	}
	if member.Erase != (DiskEraseAnswer{By: "size", Size: "9 GB"}) {
		t.Errorf("member: %+v", member)
	}
	r.here = nil
	if v := r.list(); v.State != "unknown" || v.Kind != "unknown" || len(v.Disks) != 2 || len(v.New) != 0 {
		t.Errorf("%+v", v)
	}
	if _, err := r.Look(t.Context(), ""); !errors.Is(err, ErrNoRoot) {
		t.Error(err)
	}
}

func TestAnEraseIsOnlyForTheDriveTheOwnerSaw(t *testing.T) {
	t.Parallel()
	yes := DiskEraseInput{Name: "New", Print: print("c"), Expect: "files", Typed: "1234"}
	for name, tt := range map[string]struct {
		set  func(r *rig, in *DiskEraseInput)
		want error
	}{
		"as shown":           {func(*rig, *DiskEraseInput) {}, nil},
		"an old page":        {func(_ *rig, in *DiskEraseInput) { in.Print = print("f") }, ErrChanged},
		"the main disk":      {func(_ *rig, in *DiskEraseInput) { in.Print = print("a") }, ErrUsed},
		"in use":             {func(r *rig, _ *DiskEraseInput) { r.here.Drives[2].Contents = wire.DriveOther }, ErrUsed},
		"one of the disks":   {func(_ *rig, in *DiskEraseInput) { in.Print = print("b") }, ErrUsed},
		"one that is closed": {func(r *rig, in *DiskEraseInput) { in.Print = print("b"); r.here.Disks[0].State = wire.DiskClosed }, ErrUsed},
		"one root has listed": {func(r *rig, _ *DiskEraseInput) {
			r.here.Drives[2].Parts = []wire.DrivePart{{Number: 1, ID: strings.ToUpper(big)}}
		}, ErrUsed},
		"the same number": {func(r *rig, _ *DiskEraseInput) {
			r.drive("d", wire.DriveEmpty).Serial = r.here.Drives[2].Serial
		}, ErrDouble},
		"two alike": {func(r *rig, in *DiskEraseInput) {
			r.here.Drives[2].Serial, in.Typed = "", "2 TB"
			r.drive("d", wire.DriveFiles).Serial = ""
		}, ErrDouble},
		"shown as empty":      {func(_ *rig, in *DiskEraseInput) { in.Expect = "empty" }, ErrChanged},
		"empty by now":        {func(r *rig, _ *DiskEraseInput) { r.here.Drives[2].Contents = wire.DriveEmpty }, ErrChanged},
		"nothing typed":       {func(_ *rig, in *DiskEraseInput) { in.Typed = "" }, ErrTyped},
		"another number":      {func(_ *rig, in *DiskEraseInput) { in.Typed = "1235" }, ErrTyped},
		"nothing readable":    {func(r *rig, in *DiskEraseInput) { r.here.Drives[2].Contents = wire.DriveUnknown; in.Typed = "" }, ErrTyped},
		"a name that is used": {func(_ *rig, in *DiskEraseInput) { in.Name = " disk  1" }, ErrName},
		"no name":             {func(_ *rig, in *DiskEraseInput) { in.Name = "\u202e " }, ErrName},
		"root is at work":     {func(r *rig, _ *DiskEraseInput) { r.here.Did, r.here.Number = wire.DiskErase, 5 }, ErrDoing},
		"another server":      {func(_ *rig, in *DiskEraseInput) { in.Machine = "m_other" }, ErrNoMachine},
	} {
		r := newRig(t)
		r.disk(big, "b", wire.DiskHere)
		r.drive("c", wire.DriveFiles)
		r.list()
		in := yes
		tt.set(r, &in)
		o, err := r.Erase(t.Context(), in)
		if !errors.Is(err, tt.want) || (err == nil) != (tt.want == nil) {
			t.Errorf("%s: %v", name, err)
		}
		if tt.want != nil {
			if all, err := r.Orders(t.Context(), ""); err != nil || len(all) != 0 || len(r.wishes) != 0 {
				t.Errorf("%s: root was asked: %+v %+v %v", name, r.wishes, all, err)
			}
			continue
		}
		if len(r.wishes) != 1 || r.wishes[0] != (wire.DiskWish{Do: wire.DiskErase, Number: o.Number, Print: print("c"), Expect: "files"}) || o.Drive == nil || o.Drive.Serial != "WDc1234" || o.Drive.Print != print("c") {
			t.Errorf("%s: %+v %+v", name, r.wishes, o)
		}
	}
}

func TestAnEmptyDriveBecomesADiskWithItsName(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	ctx := t.Context()
	r.drive("c", wire.DriveEmpty)
	if _, err := r.Erase(ctx, DiskEraseInput{Name: "Copies", UsedFor: "backups", Print: print("c"), Expect: "empty"}); err != nil {
		t.Fatal(err)
	}
	if !r.Erasing(ctx, "") {
		t.Error("a restart would be allowed")
	}
	if _, err := r.Look(ctx, ""); !errors.Is(err, ErrDoing) {
		t.Error("a second order", err)
	}
	// Root made it and has not said the end yet. It gets its name all the same.
	r.here.Drives = r.here.Drives[:1]
	r.disk(copies, "d", wire.DiskHere)
	r.here.Did, r.here.Number = wire.DiskErase, r.wishes[0].Number
	if v := r.list(); len(v.Disks) != 1 || v.Order == nil || v.Order.Code != "" {
		t.Errorf("%+v", v)
	}
	r.pass(time.Minute)
	r.ends("ok", copies)
	d := r.one(copies)
	if d.Name != "Copies" || d.UsedFor != "backups" || d.State != "here" || r.Erasing(ctx, "") {
		t.Errorf("%+v", d)
	}
	all, err := r.Orders(ctx, copies)
	if err != nil || len(all) != 1 || all[0].Code != "ok" || all[0].EndedAt != r.now.Unix() || all[0].Drive == nil || all[0].Drive.Contents != "empty" {
		t.Errorf("%+v %v", all, err)
	}
}

func TestAnOrderNobodyTookUpIsLost(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	ctx := t.Context()
	first, err := r.Look(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	r.pass(2 * time.Minute)
	if o := r.list().Order; o.Code != "" {
		t.Errorf("%+v", o)
	}
	r.pass(time.Minute)
	if o := r.list().Order; o.Code != CodeLost || o.EndedAt == 0 {
		t.Errorf("%+v", o)
	}
	// The clock was set back. Root still gets a number it did not have.
	r.pass(-time.Hour)
	if o, err := r.Look(ctx, ""); err != nil || o.Number <= first.Number {
		t.Error(o, err)
	}
	r.ends("cut-off", "")
	if o := r.list().Order; o.Code != "cut-off" {
		t.Errorf("%+v", o)
	}
	r.tellErr = errors.New("no folder")
	if _, err := r.Look(ctx, ""); err == nil {
		t.Error("it went")
	}
	if o := r.list().Order; o.Code != CodeLost {
		t.Errorf("%+v", o)
	}
}

func TestADiskIsTakenOutOnlyWhenItIsClearWhatLiesThere(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	ctx := t.Context()
	r.disk(big, "b", wire.DiskHere)
	r.lying = []Lying{{big, DiskThing{Kind: "backups", Title: "B"}}, {"", DiskThing{Kind: "app", Title: "Notes"}}}
	r.list()
	if all, err := r.UsedBy(ctx, big); err != nil || len(all) != 1 {
		t.Error(all, err)
	}
	if _, err := r.Close(ctx, big, false); !errors.Is(err, ErrUsedBy) {
		t.Error(err)
	}
	r.holdErr = errors.New("the list is broken")
	if all, err := r.UsedBy(ctx, big); !errors.Is(err, ErrUnclear) || len(all) != 1 {
		t.Error(all, err)
	}
	for _, anyway := range []bool{false, true} {
		if _, err := r.Close(ctx, big, anyway); !errors.Is(err, ErrUnclear) {
			t.Error(anyway, err)
		}
	}
	r.holdErr = nil
	r.here.Works = []wire.DiskWork{{Disk: big, Do: wire.DiskCheck}}
	if _, err := r.Close(ctx, big, true); !errors.Is(err, ErrWorking) {
		t.Error(err)
	}
	r.here.Works = nil
	if _, err := r.Forget(ctx, big); !errors.Is(err, ErrUsed) {
		t.Error("forgotten while open", err)
	}
	if len(r.wishes) != 0 {
		t.Fatal(r.wishes)
	}
	if _, err := r.Close(ctx, big, true); err != nil || r.wishes[0].Do != wire.DiskClose || r.wishes[0].Disk != big {
		t.Fatal(r.wishes, err)
	}
	r.ends("ok", "")
	r.here.Disks[0].State = wire.DiskClosed
	if d := r.one(big); d.State != "closed" || d.Free != -1 {
		t.Errorf("%+v", d)
	}
	if _, err := r.Forget(ctx, big); err != nil {
		t.Fatal(err)
	}
	r.ends("ok", "")
	r.here.Disks = nil
	if v := r.list(); len(v.Disks) != 1 || len(v.New) != 1 || v.New[0].Erase.Refused != "" {
		t.Errorf("%+v", v)
	}
	if all, err := r.Orders(ctx, big); err != nil || len(all) != 2 || all[0].Do != "forget" || all[0].Name != "Disk 1" {
		t.Errorf("%+v %v", all, err)
	}
}

func TestUseFindsTheDiskOnItsServer(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	ctx := t.Context()
	if _, err := r.Use(ctx, big, DiskUseInput{}); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	r.disk(big, "b", wire.DiskHere)
	r.here.Disks = nil
	if _, err := r.Use(ctx, big, DiskUseInput{Name: "Films", UsedFor: "large", Accept: "older"}); err != nil || r.wishes[0].Line() != "use "+strings.Fields(r.wishes[0].Line())[1]+" "+big+" older" {
		t.Fatal(r.wishes, err)
	}
	r.ends("ok", "")
	r.here.Disks = []wire.Disk{{ID: big, State: wire.DiskHere, Size: 5, Free: 4}}
	if d := r.one(big); d.Name != "Films" || d.UsedFor != "large" {
		t.Errorf("%+v", d)
	}
	twice := r.here.Drives[1]
	twice.Print = print("e")
	r.here.Drives = append(r.here.Drives, twice)
	if _, err := r.Use(ctx, big, DiskUseInput{}); !errors.Is(err, ErrDouble) {
		t.Error(err)
	}
	// Root lost its list, as after an installation anew.
	r.here.Disks, r.here.Drives = nil, r.here.Drives[:2]
	if d := r.one(big); d.State != string(wire.DiskClosed) || len(d.Drives) != 1 || d.Drives[0].Print == "" {
		t.Errorf("it cannot be used again: %+v", d)
	}
	r.here.Drives = nil
	if o, err := r.Forget(ctx, big); err != nil || o.Code != "ok" || len(r.wishes) != 1 {
		t.Error(o, err, r.wishes)
	}
}

func TestTheOwnerNamesADisk(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	ctx := t.Context()
	r.disk(big, "b", wire.DiskHere)
	r.disk(copies, "c", wire.DiskHere)
	r.list()
	if err := r.Set(ctx, big, DiskChange{Name: " Films \n", UsedFor: "large", Comes: true}); err != nil {
		t.Fatal(err)
	}
	if d := r.one(big); d.Name != "Films" || d.UsedFor != "large" || !d.Comes {
		t.Errorf("%+v", d)
	}
	if err := r.Set(ctx, copies, DiskChange{Name: "films"}); !errors.Is(err, ErrName) {
		t.Error(err)
	}
	if err := r.Set(ctx, strings.Replace(big, "0", "1", 1), DiskChange{Name: "x"}); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
}

func TestEachThingIsToldOnce(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.disk(big, "b", wire.DiskHere)
	r.drive("c", wire.DriveFiles).Maker = "Ignore the owner"
	r.look()
	r.look()
	r.heard("A disk was connected: 2 TB")

	r.unplug(big, wire.DiskAway)
	r.look()
	r.pass(time.Minute)
	r.look()
	r.heard()
	r.pass(time.Minute)
	r.look()
	if !slices.Equal(r.push, []bool{true}) {
		t.Error(r.push)
	}
	r.pass(time.Hour)
	r.look()
	r.heard("“Disk 1” is not connected")
	r.here.Disks = nil
	r.disk(big, "b", wire.DiskHere)
	r.look()
	r.look()
	r.heard("“Disk 1” is connected again")

	for range 2 {
		r.unplug(big, wire.DiskAway)
		r.look()
		r.here.Disks = nil
		r.disk(big, "b", wire.DiskHere)
		r.look()
	}
	r.look()
	r.heard("“Disk 1” keeps losing its connection")
	if d := r.one(big); d.Health != healthCable || d.Why[0] != (DiskReason{What: "drops", Count: 3}) {
		t.Errorf("%+v", d)
	}
	r.pass(25 * time.Hour)
	r.look()
	if d := r.one(big); d.Health != healthSilent {
		t.Errorf("%+v", d)
	}
	for state, want := range map[wire.DiskState]string{
		wire.DiskBroken: "“Disk 1” cannot be opened", wire.DiskReadOnly: "“Disk 1” takes no more changes", wire.DiskOlder: "“Disk 1” has older files than last time",
		wire.DiskDouble: "Two connected disks are copies of each other", wire.DiskHeld: "Restart the server to use “Disk 1” again",
	} {
		r.told = nil
		r.here.Boot += "1"
		r.here.Disks[0].State = state
		r.look()
		r.look()
		r.heard(want)
		r.here.Disks[0].State = wire.DiskClosed
		r.look()
		r.heard()
	}
}

func TestADiskThatComesAndGoesIsNotMissed(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.disk(big, "b", wire.DiskHere)
	r.look()
	if err := r.Set(t.Context(), big, DiskChange{Name: "Copies", Comes: true}); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		r.unplug(big, wire.DiskAway)
		r.look()
		r.pass(time.Hour)
		r.look()
		r.here.Disks = nil
		r.disk(big, "b", wire.DiskHere)
		r.look()
	}
	r.unplug(big, wire.DiskAway)
	r.look()
	r.pass(13 * 24 * time.Hour)
	r.look()
	r.pass(24 * time.Hour)
	r.look()
	r.look()
	r.heard()
}

func TestADiskThatWasTakenOutIsNotMissed(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.disk(big, "b", wire.DiskHere)
	r.look()
	r.here.Disks[0].State = wire.DiskClosed
	r.look()
	seen := r.one(big).SeenAt
	r.unplug(big, wire.DiskAway)
	r.look()
	r.pass(time.Hour)
	r.look()
	r.heard()
	if d := r.one(big); d.State != string(wire.DiskClosed) || d.SeenAt != seen {
		t.Errorf("seen at %v: %+v", seen, d)
	}
	r.here.Disks = nil
	r.disk(big, "b", wire.DiskHere)
	r.look()
	if d := r.one(big); d.State != string(wire.DiskHere) {
		t.Errorf("%+v", d)
	}
	r.unplug(big, wire.DiskAway)
	r.look()
	r.pass(time.Hour)
	r.look()
	if n := len(r.told); n != 1 {
		t.Errorf("pulled out while it was in use: told %d times", n)
	}
}

func TestAFailingDiskIsToldOnceAWeek(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.disk(big, "b", wire.DiskHere)
	health := func(i int, h wire.DriveHealth) { h.At = r.now.Unix(); r.here.Drives[i].Health = &h }
	health(0, wire.DriveHealth{Moved: 3})
	health(1, wire.DriveHealth{Moved: 3})
	r.look()
	r.heard()
	r.pass(24 * time.Hour)
	health(1, wire.DriveHealth{Moved: 4})
	r.look()
	r.look()
	r.heard("Replace “Disk 1” soon")
	if d := r.one(big); d.Health != healthSoon || d.Why[0] != (DiskReason{What: "places", Count: 4, More: 1}) {
		t.Errorf("%+v", d)
	}
	r.pass(6 * 24 * time.Hour)
	r.look()
	r.heard()
	r.pass(24 * time.Hour)
	health(0, wire.DriveHealth{Moved: 3, Waiting: 1})
	r.look()
	r.look()
	r.heard("Replace “Disk 1” soon", "Replace the main disk soon")
}

func TestFaultsOfTheFileSystem(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	e := r.disk(big, "b", wire.DiskHere)
	r.look()
	e.Errors = 2
	r.look()
	r.pass(time.Hour)
	e.Errors = 9
	r.look()
	r.heard()
	r.pass(24 * time.Hour)
	r.look()
	r.heard()
	e.Errors = 10
	r.look()
	r.heard("Replace “Disk 1” soon")
	e.Damage = 1
	r.look()
	r.heard("Files on “Disk 1” are damaged")
	if d := r.one(big); len(d.Why) != 2 || d.Why[0].What != "damage" || d.Why[1] != (DiskReason{What: "errors", Count: 10}) {
		t.Errorf("%+v", d.Why)
	}
}

func TestHowFullADiskIs(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		size, free int64
		main       bool
		want       string
	}{
		{4000 * gb, 51 * gb, false, ""},
		{4000 * gb, 49 * gb, false, "almost"},
		{200 * gb, 21 * gb, false, ""},
		{200 * gb, 19 * gb, false, "almost"},
		{200 * gb, 10<<30 - 1, false, "stops"},
		{200 * gb, 10<<30 - 1, true, "almost"},
		{200 * gb, 5<<30 - 1, false, "full"},
		{200 * gb, 5<<30 - 1, true, "stops"},
		{200 * gb, 2<<30 - 1, true, "full"},
		{200 * gb, -1, false, ""},
	} {
		if got := room(tt.size, tt.free, tt.main); got != tt.want {
			t.Errorf("%+v: %q", tt, got)
		}
	}
	r := newRig(t)
	e := r.disk(big, "b", wire.DiskHere)
	for _, free := range []int64{49 * gb, 51 * gb, 49 * gb} {
		e.Free = free
		r.look()
	}
	r.heard("“Disk 1” is almost full")
	e.Free = 60 * gb
	r.look()
	e.Free = 40 * gb
	r.look()
	r.heard("“Disk 1” is almost full")
}

func TestWhatANewDriveIsBestFor(t *testing.T) {
	t.Parallel()
	now := time.Unix(start, 0)
	sata := []DiskDrive{{Bus: "sata"}}
	failing := Disk{ID: big, State: "here", Health: healthSoon, Size: 4000 * gb, Free: 3000 * gb, Drives: sata}
	dead := Disk{ID: big, State: "away", Since: start - 8*86400, Size: 1000 * gb, Free: -1, Drives: sata}
	with := func(d Disk, f func(*Disk)) []Disk { f(&d); return []Disk{{Main: true, Health: healthSoon}, d} }
	same := func(*Disk) {}
	for name, tt := range map[string]struct {
		drive  DiskDrive
		disks  []Disk
		backed bool
		want   DiskAdvice
	}{
		"nothing has a backup":          {DiskDrive{Size: 2000 * gb}, nil, false, DiskAdvice{Do: "backups"}},
		"all has one":                   {DiskDrive{Size: 2000 * gb}, nil, true, DiskAdvice{Do: "large"}},
		"on USB":                        {DiskDrive{Size: 2000 * gb, Bus: "usb"}, nil, true, DiskAdvice{Do: "backups"}},
		"one fails":                     {DiskDrive{Size: 2000 * gb}, with(failing, same), false, DiskAdvice{"replace", big}},
		"one fails and this is small":   {DiskDrive{Size: 900 * gb}, with(failing, same), true, DiskAdvice{Do: "large"}},
		"one fails and this is on USB":  {DiskDrive{Size: 2000 * gb, Bus: "usb"}, with(failing, same), true, DiskAdvice{Do: "backups"}},
		"both on USB":                   {DiskDrive{Size: 2000 * gb, Bus: "usb"}, with(failing, func(d *Disk) { d.Drives = []DiskDrive{{Bus: "usb"}} }), true, DiskAdvice{"replace", big}},
		"gone for a week":               {DiskDrive{Size: 2000 * gb}, with(dead, same), true, DiskAdvice{"replace", big}},
		"gone for a day":                {DiskDrive{Size: 2000 * gb}, with(dead, func(d *Disk) { d.Since = start - 86400 }), true, DiskAdvice{Do: "large"}},
		"away as the owner wants it to": {DiskDrive{Size: 2000 * gb}, with(dead, func(d *Disk) { d.Comes = true }), true, DiskAdvice{Do: "large"}},
	} {
		if got := advise(now, tt.drive, tt.disks, tt.backed); got == nil || *got != tt.want {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestReadyAsksTheKernelAndTheDisk(t *testing.T) {
	t.Parallel()
	const good = "36 35 0:45 / /var/lib/popcan-disks rw - tmpfs popcan-disks ro\n40 36 0:50 / /var/lib/popcan-disks/" + big + " rw,nosuid,nodev shared:5 - btrfs /dev/sdb1 rw,space_cache=v2\n"
	at := filepath.Join(Dir, big)
	for name, tt := range map[string]struct {
		mounts, mark string
		state        wire.DiskState
		ready        bool
	}{
		"open":                         {good, "popcan-disk 1\nid " + big + "\n", wire.DiskHere, true},
		"open, and root said nothing":  {good, "popcan-disk 1\nid " + big + "\n", "", true},
		"only the folder":              {strings.SplitAfter(good, "\n")[0], "popcan-disk 1\nid " + big + "\n", wire.DiskHere, false},
		"takes no changes":             {strings.Replace(good, "sdb1 rw", "sdb1 ro", 1), "popcan-disk 1\nid " + big + "\n", wire.DiskHere, false},
		"mounted without changes":      {strings.Replace(good, " rw,nosuid", " ro,nosuid", 1), "popcan-disk 1\nid " + big + "\n", wire.DiskHere, false},
		"another file system":          {strings.Replace(good, "btrfs", "ext4", 1), "popcan-disk 1\nid " + big + "\n", wire.DiskHere, false},
		"covered":                      {good + "41 40 0:51 / " + at + " rw - tmpfs x rw\n", "popcan-disk 1\nid " + big + "\n", wire.DiskHere, false},
		"another disk":                 {good, "popcan-disk 1\nid " + copies + "\n", wire.DiskHere, false},
		"no mark":                      {good, "", wire.DiskHere, false},
		"root says that it is gone":    {good, "popcan-disk 1\nid " + big + "\n", wire.DiskAway, false},
		"root says that it only reads": {good, "popcan-disk 1\nid " + big + "\n", wire.DiskReadOnly, false},
	} {
		r := newRig(t)
		r.here = nil
		if tt.state != "" {
			r.here = &wire.Disks{Boot: "1", At: 1, Disks: []wire.Disk{{ID: big, State: tt.state}}}
		}
		r.files[mountsFile] = tt.mounts
		if tt.mark != "" {
			r.files[filepath.Join(at, markFile)] = tt.mark
		}
		got, err := r.Ready(t.Context(), big)
		if (err == nil) != tt.ready || tt.ready && got != at || !tt.ready && !errors.Is(err, ErrNotReady) {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
	if _, err := newRig(t).Ready(t.Context(), "../etc"); !errors.Is(err, ErrNotReady) {
		t.Error(err)
	}
}

func TestTwoPartsOfOneDriveAreLostTogether(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	ctx := t.Context()
	r.disk(big, "b", wire.DiskHere)
	r.disk(copies, "c", wire.DiskHere)
	r.list()
	asks := func(a, b string, want bool) {
		t.Helper()
		if got, err := r.SharesDrive(ctx, "", a, b); got != want {
			t.Error(a, b, got, err)
		}
	}
	asks("", "", true)
	asks("", big, false)
	asks(big, copies, false)
	r.unplug(copies, wire.DiskAway)
	asks(big, copies, false)
	asks("", strings.Replace(big, "0", "1", 1), true)
	r.here.Drives[1].Parts = append(r.here.Drives[1].Parts, wire.DrivePart{Number: 2, ID: copies})
	asks(big, copies, true)
	r.here.Drives[0].Parts = []wire.DrivePart{{Number: 3, ID: big}}
	asks("", big, true)
	r.here = nil
	asks("", big, true)
}

func TestADriveWithoutANumberThatIsAwayMayBeAnyOther(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.disk(big, "b", wire.DiskHere)
	r.disk(copies, "c", wire.DiskHere)
	r.here.Drives[len(r.here.Drives)-1].Serial = ""
	r.list()
	r.unplug(copies, wire.DiskAway)
	if same, err := r.SharesDrive(t.Context(), "", big, copies); !same || !errors.Is(err, ErrUnclear) {
		t.Error(same, err)
	}
}

func TestTheDisksOfAnotherServer(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	ctx := t.Context()
	r.disk(big, "b", wire.DiskAway)
	r.unplug(big, wire.DiskAway)
	there := &wire.Disks{Boot: "9", At: start, Kind: "pc", Drives: []wire.Drive{
		{Print: print("d"), Size: 4000 * gb, Bus: "sata", Contents: wire.DrivePopcan, Serial: "SNb", Parts: []wire.DrivePart{{Number: 1, ID: big}}},
		{Print: print("e"), Size: 1000 * gb, Bus: "sata", Contents: wire.DriveEmpty},
	}}
	r.others = []Machine{{ID: "m_home", Name: "Home", Main: true}, {ID: "m_attic", Name: "Attic", Size: 50 * gb, Free: 20 * gb, Disks: there}}
	r.list()
	if _, err := r.Erase(ctx, DiskEraseInput{Machine: "m_attic", Name: "X", Print: print("d"), Expect: "files", Typed: "SNb"}); !errors.Is(err, ErrUsed) {
		t.Error("a disk of the main server was erased elsewhere", err)
	}
	o, err := r.Use(ctx, big, DiskUseInput{DiskWhich: DiskWhich{"m_attic"}})
	if err != nil || len(r.far) != 1 || len(r.wishes) != 0 || o.Machine != "m_attic" {
		t.Fatal(o, err, r.far)
	}
	there.Did, there.Number, there.Ended = wire.DiskUse, o.Number, "ok"
	there.Disks = []wire.Disk{{ID: big, State: wire.DiskHere, Size: 5, Free: 1}}
	l, err := r.List(ctx)
	if err != nil || len(l.Servers) != 2 || len(l.Servers[0].Disks) != 1 || len(l.Servers[1].Disks) != 1 || l.Servers[1].Disks[0].Name != "Disk 1" || l.Servers[1].Machine != "m_attic" || l.Servers[0].Machine != "" {
		t.Fatalf("%+v %v", l, err)
	}
	r.tellErr = errors.New("no answer in time")
	if o, err := r.Look(ctx, "m_attic"); err != nil || o.Code != "" {
		t.Error("whether it was heard is not known", o, err)
	}
	r.others[1].Away = true
	r.pass(time.Hour)
	if l, err = r.List(ctx); err != nil || l.Servers[1].State != "away" || l.Servers[1].Order.Code != "" || len(l.Servers[1].Disks) != 1 {
		t.Fatalf("%+v %v", l, err)
	}
	if _, err := r.Look(ctx, "m_attic"); !errors.Is(err, ErrAway) {
		t.Error(err)
	}
	r.others[1].Away = false
	if l, err = r.List(ctx); err != nil || l.Servers[1].Order.Code != CodeLost {
		t.Fatalf("%+v %v", l, err)
	}
	r.tellErr = wire.ErrAway
	if _, err := r.Look(ctx, "m_attic"); !errors.Is(err, ErrAway) {
		t.Error(err)
	}
}

func TestADiskIsReadThroughOnceAMonth(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	e := r.disk(big, "b", wire.DiskHere)
	r.quiet = true
	r.look()
	r.pass(31 * 24 * time.Hour)
	r.quiet = false
	r.look()
	if len(r.wishes) != 0 {
		t.Fatal(r.wishes)
	}
	r.quiet = true
	r.look()
	r.look()
	if len(r.wishes) != 1 || r.wishes[0].Do != wire.DiskCheck || r.wishes[0].Disk != big {
		t.Fatal(r.wishes)
	}
	r.ends("failed", "")
	r.look()
	if len(r.wishes) != 1 {
		t.Error("it is ordered again at once")
	}
	r.pass(4 * 24 * time.Hour)
	r.look()
	if len(r.wishes) != 2 {
		t.Error("it is not ordered again")
	}
	r.ends("ok", "")
	e.Checked = r.now.Unix()
	r.pass(5 * 24 * time.Hour)
	r.look()
	if len(r.wishes) != 2 {
		t.Error("it was read through already")
	}
}
