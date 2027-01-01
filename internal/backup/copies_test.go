package backup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/store/db"
)

// handset is a phone whose data is one file. It outlives the server, as the volumes do.
type handset struct {
	r       *rig
	dir     string
	volumes []PhoneVolume
	made    int
	off     bool
	stops   int
	// halts counts every time the phone went off, stops those it was read.
	halts int
	// open is what the phone does while a backup is brought.
	open  func()
	arch  string
	peers map[string]*uint32
	// fail is what goes wrong when a copy is put back, late what comes after a backup.
	fail, late error
	unmade     error
	ordered    []string
	wanted     bool
	size       int64
}

func (h *handset) at(name string) string { return filepath.Join(h.dir, name) }

func (h *handset) says() string {
	b, _ := os.ReadFile(filepath.Join(h.at("data"), "x"))
	return string(b)
}

func (h *handset) write(text string) {
	h.r.t.Helper()
	put(h.r.t, filepath.Join(h.at("data"), "x"), text)
}

func (h *handset) Size(context.Context) (int64, error) { return h.size, nil }

func (h *handset) Make(context.Context) error { return h.unmade }

func (h *handset) Want(context.Context) error {
	h.wanted = true
	return nil
}

func (h *handset) Read(_ context.Context, f func(PhoneData) error) error {
	h.halts++
	return errors.Join(h.give(f), h.late)
}

func (h *handset) give(f func(PhoneData) error) error {
	h.stops++
	h.off = true
	defer func() { h.off = false }()
	return f(PhoneData{Volume: "data", Peer: new(uint32(10042)), Image: "sha256:one", Arch: h.arch})
}

func (h *handset) Empty(_ context.Context, _ string, peer *uint32) (string, string, error) {
	h.made++
	ref := fmt.Sprintf("s-%d", h.made)
	if h.open != nil {
		h.open()
	}
	h.volumes = append(h.volumes, PhoneVolume{Ref: ref, Created: h.r.c.now()})
	h.peers[ref] = peer
	return ref, ref, os.MkdirAll(h.at(ref), 0o700)
}

func (h *handset) Restore(_ context.Context, ref string, first func(PhoneData) error) error {
	h.halts++
	if first != nil {
		if err := h.give(first); err != nil {
			return err
		}
	}
	if h.fail != nil {
		return h.fail
	}
	b, err := os.ReadFile(filepath.Join(h.at(ref), "x"))
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(h.at("data"), "x"), b, 0o600)
}

func (h *handset) OrderRestore(_ context.Context, ref string) error {
	h.ordered = append(h.ordered, ref)
	return nil
}

func (h *handset) Drop(_ context.Context, ref string) error {
	h.volumes = slices.DeleteFunc(h.volumes, func(v PhoneVolume) bool { return v.Ref == ref })
	return os.RemoveAll(h.at(ref))
}

func (h *handset) Volumes(context.Context) ([]PhoneVolume, error) {
	return slices.Clone(h.volumes), nil
}

func phoned(t *testing.T) (*rig, *handset) {
	t.Helper()
	r := rigged(t)
	h := &handset{r: r, dir: t.TempDir(), peers: map[string]*uint32{}, size: 1000}
	r.fake.Volumes = h.dir
	h.write("before")
	r.SetPhone(h)
	return r, h
}

func (r *rig) again(h *handset) {
	r.t.Helper()
	r.restart()
	r.SetPhone(h)
}

func (r *rig) phoneMade(make func(context.Context) (BackupItem, error)) BackupItem {
	r.t.Helper()
	r.c.t = r.c.t.Add(time.Hour)
	it, err := make(r.t.Context())
	if err != nil || it.Status != itemDone {
		r.t.Fatalf("%+v %v", it, err)
	}
	return it
}

func (r *rig) beforeUpdate(ctx context.Context) (BackupItem, error) {
	return r.CreatePhone(ctx, "image")
}

func (r *rig) phones() map[string]BackupItem {
	r.t.Helper()
	l, err := r.ListPhone(r.t.Context(), "", 100)
	if err != nil {
		r.t.Fatal(err)
	}
	out := map[string]BackupItem{}
	for _, it := range l.Items {
		out[it.ID] = it
	}
	return out
}

func (r *rig) phoneBack(id string) *BackupRestore {
	r.t.Helper()
	if _, err := r.RestorePhone(r.t.Context(), id, ""); err != nil {
		r.t.Fatal(err)
	}
	r.svc.Wait()
	return r.PhoneStatus(r.t.Context()).LastRestore
}

func TestThePhoneIsReadOnceAndCopiedFromHere(t *testing.T) {
	t.Parallel()
	r, h := phoned(t)
	disk := r.disk("usb")
	if _, err := r.SetPhonePlan(t.Context(), BackupPlanChange{Preset: presetFull, Places: []string{places.Here, disk}}); err != nil {
		t.Fatal(err)
	}
	it := r.phoneMade(r.beforeUpdate)
	if it.Label != "image" || it.Trigger != triggerUpdate || h.stops != 1 || h.off {
		t.Fatalf("%+v %+v", it, h)
	}
	r.pumped()
	if h.stops != 1 || r.state(it.ID, places.Here) != spotDone || r.state(it.ID, disk) != spotDone {
		t.Fatalf("%d %+v", h.stops, r.phones()[it.ID])
	}
	if own, err := r.List(t.Context(), "", 10); err != nil || len(own.Items) != 0 {
		t.Fatalf("a backup of the phone is among Popcan's: %+v %v", own, err)
	}
	if _, err := r.SetPhonePlan(t.Context(), BackupPlanChange{Preset: presetLight, Places: []string{disk}}); !errors.Is(err, ErrInvalid) {
		t.Fatal("a phone stays off for a place elsewhere:", err)
	}
}

func TestAPlaceOnADiskIsNamedByTheDisk(t *testing.T) {
	t.Parallel()
	r := rigged(t)
	r.disk("usb")
	r.disks.OnMain("slice")
	all, err := r.Places(t.Context())
	if err != nil || all.Items[1].Disk != enginetest.DiskID("usb") || all.Items[1].Folder != "" || all.Items[1].SameDisk {
		t.Fatalf("%+v %v", all.Items, err)
	}
	r.disk("slice")
	if all, err = r.Places(t.Context()); err != nil || !all.Items[2].SameDisk {
		t.Fatalf("nobody is warned of a copy on the same drive: %+v %v", all.Items, err)
	}
	if st, err := r.Status(t.Context()); err != nil || st.OneDisk {
		t.Fatalf("%+v %v", st, err)
	}
	if err := r.RemovePlace(t.Context(), all.Items[1].ID); err != nil {
		t.Fatal(err)
	}
	if st, err := r.Status(t.Context()); err != nil || !st.OneDisk {
		t.Fatalf("both copies are lost with one drive, and it is not said: %+v %v", st, err)
	}
	if x, err := r.SavePlace(t.Context(), "", onDisk("away")); err != nil || x.Place != nil || x.Step != string(places.StepReach) || x.Error != TroubleAway {
		t.Fatalf("%+v %v", x, err)
	}
}

func TestANewPlaceGetsThePhoneWhenTheOwnerSaysSo(t *testing.T) {
	t.Parallel()
	r, _ := phoned(t)
	only := func(want bool) {
		t.Helper()
		if got, err := r.PhoneOnlyHere(t.Context()); err != nil || got != want {
			t.Fatalf("only here: %t %v", got, err)
		}
	}
	if all, err := r.Places(t.Context()); err != nil || all.Phone != nil {
		t.Fatalf("asked while nobody wants that: %+v %v", all.Phone, err)
	}
	r.o.Phone = func(context.Context) bool { return true }
	if all, err := r.Places(t.Context()); err != nil || all.Phone != nil {
		t.Fatalf("asked without a phone: %+v %v", all.Phone, err)
	}
	it := r.phoneMade(r.beforeUpdate)
	if all, err := r.Places(t.Context()); err != nil || all.Phone == nil || all.Phone.Bytes != it.Size || it.Size == 0 {
		t.Fatalf("the size: %+v %v, not %d", all.Phone, err, it.Size)
	}
	only(false)
	r.disk("without")
	r.pumped()
	only(true)
	r.plug("with")
	x, err := r.SavePlace(t.Context(), "", BackupPlaceInput{Kind: "disk", Name: "with", Disk: enginetest.DiskID("with"), Phone: true})
	if err != nil || x.Place == nil {
		t.Fatalf("%+v %v", x, err)
	}
	plan, err := r.PhonePlan(t.Context())
	if err != nil || !slices.Equal(plan.Places, []string{places.Here, x.Place.ID}) {
		t.Fatal(plan.Places, err)
	}
	r.pumped()
	if r.state(it.ID, x.Place.ID) != spotDone {
		t.Fatalf("%+v", r.phones()[it.ID])
	}
	only(false)
}

type farHandset struct {
	*handset
	full error
	free int64
}

func (h farHandset) RoomThere(context.Context, int64) (bool, error) { return true, nil }

func (h farHandset) FreeThere(context.Context) (int64, bool, error) { return h.free, true, nil }

func (h farHandset) Read(ctx context.Context, f func(PhoneData) error) error {
	if h.full != nil {
		return h.full
	}
	return h.handset.Read(ctx, f)
}

// mute is a phone whose machine says nothing.
type mute struct {
	farHandset
	silent *bool
}

func (h mute) Volumes(ctx context.Context) ([]PhoneVolume, error) {
	if *h.silent {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return h.farHandset.Volumes(ctx)
}

func TestThePageOfTheCopiesDoesNotWaitForASilentMachine(t *testing.T) {
	t.Parallel()
	r, h := phoned(t)
	h.volumes = []PhoneVolume{{Ref: "upd", Created: r.c.now(), Update: true}}
	silent := false
	r.SetPhone(mute{farHandset{handset: h}, &silent})
	r.glance = 20 * time.Millisecond
	for _, silent = range []bool{false, true} {
		ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
		st := r.PhoneStatus(ctx)
		if st.WayBack == nil || st.WayBack.ID != "upd" || ctx.Err() != nil {
			t.Errorf("silent %v: %+v %v", silent, st.WayBack, ctx.Err())
		}
		stop()
	}
}

func TestAMachineThatWentAwayInterrupts(t *testing.T) {
	t.Parallel()
	r, h := phoned(t)
	for _, away := range []error{wire.ErrAway, fmt.Errorf("the copy: %w", wire.ErrUnknown)} {
		r.SetPhone(farHandset{handset: h, full: away})
		if _, err := r.beforeUpdate(t.Context()); TroubleOf(err) != TroubleInterrupted {
			t.Error(err)
		}
	}
}

// late is a phone whose machine is back after a few questions.
type late struct {
	farHandset
	left *atomic.Int32
}

func (h late) here() error {
	if h.left.Add(-1) >= 0 {
		return wire.ErrAway
	}
	return nil
}

func (h late) FreeThere(context.Context) (int64, bool, error) { return 1 << 40, true, h.here() }

func (h late) RoomThere(context.Context, int64) (bool, error) { return true, h.here() }

func (h late) Volumes(ctx context.Context) ([]PhoneVolume, error) {
	if err := h.here(); err != nil {
		return nil, err
	}
	return h.farHandset.Volumes(ctx)
}

func TestARestoreWaitsAShortTimeForThePhonesMachine(t *testing.T) {
	t.Parallel()
	r, h := phoned(t)
	it := r.phoneMade(r.beforeUpdate)
	h.write("after")
	h.volumes = []PhoneVolume{{Ref: "upd", Created: r.c.now(), Update: true}}
	left := &atomic.Int32{}
	r.SetPhone(late{farHandset{handset: h}, left})
	stops := h.stops

	left.Store(1 << 20)
	r.reachWait = 20 * time.Millisecond
	if res := r.phoneBack(it.ID); res.Error != TroublePhoneAway || res.Half || h.stops != stops || h.says() != "after" {
		t.Fatalf("%+v, stopped %d times, %s", res, h.stops-stops, h.says())
	}
	if _, err := r.RestorePhone(t.Context(), "upd", ""); !errors.Is(err, fleet.ErrAway) {
		t.Fatal("the way back:", err)
	}

	left.Store(1)
	r.reachWait = 20 * time.Second
	if res := r.phoneBack(it.ID); res.Error != "" || h.says() != "before" {
		t.Fatalf("%+v %s", res, h.says())
	}
}

// unmade is a phone that was placed and never started.
type unmade struct{ farHandset }

func (unmade) Size(context.Context) (int64, error) { return 0, devices.ErrNotFound }

func (unmade) Read(context.Context, func(PhoneData) error) error { return devices.ErrNotFound }

func TestThereIsNothingToCopyOfAPhoneThatWasNotMade(t *testing.T) {
	t.Parallel()
	r, h := phoned(t)
	it := r.phoneMade(r.beforeUpdate)
	r.SetPhone(unmade{farHandset{handset: h}})
	if res := r.phoneBack(it.ID); res.Error != "" || res.Copy != "" || res.CopySkipped != "" {
		t.Fatalf("%+v", res)
	}
}

func TestAFullDiskOfAnotherServerIsNoTroubleOfThisOne(t *testing.T) {
	t.Parallel()
	r, h := phoned(t)
	r.phoneMade(r.beforeUpdate)
	r.SetPhone(farHandset{handset: h, full: fleet.ErrNoSpace})
	if _, err := r.beforeUpdate(t.Context()); TroubleOf(err) != TroubleNoSpace {
		t.Fatal(err)
	}
	row, err := r.areaIn(t.Context(), ThingPhone, places.Here)
	if err != nil || row.Error != "" {
		t.Fatalf("this server is marked: %q %v", row.Error, err)
	}
}

func TestDamageAnotherServerTellsOfIsLookedForHere(t *testing.T) {
	t.Parallel()
	r, _ := phoned(t)
	r.phoneMade(r.beforeUpdate)
	row, err := r.areaIn(t.Context(), ThingPhone, places.Here)
	if err != nil {
		t.Fatal(err)
	}
	err = r.with(t.Context(), &row, true, func(engine.Area) error { return errors.Join(engine.ErrElsewhere, engine.ErrDamaged) })
	if !errors.Is(err, engine.ErrDamaged) || row.Error != "" || !r.marked(r.suspect, row.ID) {
		t.Fatalf("%v, %q", err, row.Error)
	}
	r.pumped()
	if r.marked(r.suspect, row.ID) {
		t.Error("nobody looked")
	}
}

func TestThePhoneComesBackAsItWas(t *testing.T) {
	t.Parallel()
	r, h := phoned(t)
	it := r.phoneMade(r.beforeUpdate)
	h.write("after")
	r.c.t = r.c.t.Add(time.Hour)
	res := r.phoneBack(it.ID)
	if res == nil || res.Error != "" || res.Copy == "" || h.says() != "before" || *h.peers["s-1"] != 10042 {
		t.Fatalf("%+v %q %v", res, h.says(), h.peers)
	}
	r.tick(t.Context())
	if len(h.volumes) != 0 {
		t.Fatal("the volume stays after the restore", h.volumes)
	}
	if back := r.phoneBack(res.Copy); back.Error != "" || h.says() != "after" {
		t.Fatalf("%+v %q", back, h.says())
	}
}

func TestWhatThePlanKeepsOfThePhone(t *testing.T) {
	t.Parallel()
	r, _ := phoned(t)
	ctx := t.Context()
	first := r.phoneMade(r.CreateWeekly)
	if due, err := r.WeeklyDue(ctx); err != nil || due {
		t.Fatal(due, err)
	}
	pinned, passing := r.phoneMade(r.beforeUpdate), r.phoneMade(r.beforeUpdate)
	if _, err := r.PinPhone(ctx, pinned.ID, true); err != nil {
		t.Fatal(err)
	}
	r.c.t = r.c.t.AddDate(0, 0, 6)
	if due, err := r.WeeklyDue(ctx); err != nil || !due {
		t.Fatal(due, err)
	}
	second := r.phoneMade(r.CreateWeekly)
	r.pumped()
	if left := r.phones(); len(left) != 3 || left[first.ID].ID != "" || left[passing.ID].ID == "" {
		t.Fatalf("%+v", left)
	}
	r.c.t = r.c.t.AddDate(0, 0, 2)
	r.tick(ctx)
	if left := r.phones(); len(left) != 2 || left[second.ID].ID == "" || left[pinned.ID].ID == "" {
		t.Fatalf("%+v", left)
	}
	if _, err := r.SetPhonePlan(ctx, BackupPlanChange{Preset: presetOff, Places: []string{places.Here}}); err != nil {
		t.Fatal(err)
	}
	r.c.t = r.c.t.AddDate(0, 1, 0)
	if due, err := r.WeeklyDue(ctx); err != nil || due {
		t.Fatal("a weekly backup is made although it is off", err)
	}
}

func TestTheWayBackOfAnUpdateStaysAWeek(t *testing.T) {
	t.Parallel()
	r, h := phoned(t)
	ctx := t.Context()
	put(t, filepath.Join(h.at("upd"), "x"), "older system")
	h.volumes = []PhoneVolume{{Ref: "upd", Created: r.c.now(), Update: true}, {Ref: "left", Created: r.c.now()}}
	r.tick(ctx)
	if len(h.volumes) != 1 || h.volumes[0].Ref != "upd" {
		t.Fatal(h.volumes)
	}
	if st := r.PhoneStatus(ctx); st.WayBack == nil || st.WayBack.ID != "upd" {
		t.Fatalf("%+v", st)
	}
	if res := r.phoneBack("upd"); res.Error != "" || h.says() != "older system" || len(h.volumes) != 1 {
		t.Fatalf("%+v %q", res, h.says())
	}
	r.c.t = r.c.t.AddDate(0, 0, 7)
	r.tick(ctx)
	if len(h.volumes) != 0 || r.PhoneStatus(ctx).WayBack != nil {
		t.Fatal(h.volumes)
	}
	if _, err := r.RestorePhone(ctx, "upd", ""); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestRoomIsAskedBeforeThePhoneStops(t *testing.T) {
	t.Parallel()
	r, h := phoned(t)
	ctx := t.Context()
	free := fleet.CopyNeeds(h.size) - 1
	r.svc.SetFree(func() (int64, error) { return free, nil })
	if _, err := r.beforeUpdate(ctx); !errors.Is(err, fleet.ErrNoSpace) || h.stops != 0 {
		t.Fatal(err, h.stops)
	}
	for _, it := range r.phones() {
		if it.Status != itemFailed || it.Error != TroubleNoSpace {
			t.Fatalf("%+v", it)
		}
	}
	free++
	it := r.phoneMade(r.beforeUpdate)
	h.write("after")
	h.size = 0
	free = spare
	if res := r.phoneBack(it.ID); res.Error != TroubleNoSpace || h.says() != "after" || h.made != 0 {
		t.Fatalf("%+v %d", res, h.made)
	}
	free = 1 << 29
	if res := r.phoneBack(it.ID); res.Error != "" || res.CopySkipped != TroubleNoSpace || h.says() != "before" {
		t.Fatalf("%+v", res)
	}
}

func TestAPhoneThatIsSlowToComeBackHasItsBackup(t *testing.T) {
	t.Parallel()
	r, h := phoned(t)
	h.late = fleet.ErrNotRunning
	it, err := r.CreateWeekly(t.Context())
	if !errors.Is(err, fleet.ErrNotRunning) || it.Status != itemDone {
		t.Fatalf("%+v %v", it, err)
	}
}

func TestABackupThatFailsBringsThePhoneBack(t *testing.T) {
	t.Parallel()
	r, h := phoned(t)
	r.fake.Fail("", enginetest.Backup, engine.ErrNoSpace)
	if _, err := r.beforeUpdate(t.Context()); !errors.Is(err, engine.ErrNoSpace) || h.off {
		t.Fatal(err)
	}
}

// Each row is a moment at which the server ends while the phone is put back.
func TestAServerThatEndsWhileThePhoneIsPutBack(t *testing.T) {
	t.Parallel()
	for at, c := range map[string]struct {
		// ordered says that the next server gives the restore to the phone, else the phone was not touched and nothing stays.
		ordered bool
	}{
		"volume made":        {},
		"volume filled":      {},
		"volume whole":       {},
		"phone copied first": {},
		"restore ordered":    {ordered: true},
	} {
		t.Run(at, func(t *testing.T) {
			t.Parallel()
			r, h := phoned(t)
			ctx := t.Context()
			it := r.phoneMade(r.beforeUpdate)
			h.write("after")
			r.c.t = r.c.t.Add(time.Hour)
			reached := make(chan struct{})
			old := r.Popcan
			old.step = func(name string) {
				if name == at {
					close(reached)
					select {}
				}
			}
			if _, err := old.RestorePhone(ctx, it.ID, ""); err != nil {
				t.Fatal(err)
			}
			<-reached
			r.again(h)
			if err := r.ResumePhone(ctx); err != nil {
				t.Fatal(err)
			}
			if h.says() != "after" {
				t.Fatal("the phone was touched")
			}
			if (len(h.ordered) == 1) != c.ordered {
				t.Fatal(h.ordered)
			}
			if !c.ordered {
				r.tick(ctx)
				st := r.PhoneStatus(ctx)
				if len(h.volumes) != 0 || st.LastRestore == nil || st.LastRestore.Error != TroubleInterrupted || st.LastRestore.CopySkipped != "" || st.Restoring != nil {
					t.Fatalf("%v %+v", h.volumes, st)
				}
				if res := r.phoneBack(it.ID); res.Error != "" || h.says() != "before" {
					t.Fatalf("%+v", res)
				}
				return
			}
			if err := r.svc.turn(ctx); !errors.Is(err, ErrBusy) {
				t.Fatal("other work begins while the phone is put back:", err)
			}
			if err := h.Restore(ctx, h.ordered[0], nil); err != nil {
				t.Fatal(err)
			}
			r.RestoreEnded(ctx, h.ordered[0], nil)
			r.tick(ctx)
			if st := r.PhoneStatus(ctx); st.LastRestore.Error != "" || st.LastRestore.ID != it.ID || len(h.volumes) != 0 || h.says() != "before" || r.svc.Running() {
				t.Fatalf("%+v %v", st, h.volumes)
			}
		})
	}
}

func TestAVolumeStaysAfterACopyThatFailed(t *testing.T) {
	t.Parallel()
	r, h := phoned(t)
	ctx := t.Context()
	it := r.phoneMade(r.beforeUpdate)
	h.write("half")
	h.fail = errors.Join(fleet.ErrHalf, errors.New("the engine went away"))
	r.c.t = r.c.t.Add(time.Hour)
	if _, err := r.RestorePhone(ctx, it.ID, ""); err != nil {
		t.Fatal(err)
	}
	r.svc.Wait()
	if st := r.PhoneStatus(ctx); st.Restoring == nil || !r.svc.Running() {
		t.Fatalf("the phone still goes on with it: %+v", st)
	}
	r.RestoreEnded(ctx, "s-1", errors.Join(fleet.ErrHalf, fleet.ErrGivenUp))
	r.tick(ctx)
	r.again(h)
	r.tick(ctx)
	if st := r.PhoneStatus(ctx); st.LastRestore.Error != TroubleInterrupted || len(h.volumes) != 1 {
		t.Fatalf("%+v %v", st.LastRestore, h.volumes)
	}
	h.fail = nil
	stops := h.stops
	if res := r.phoneBack(it.ID); res.Error != "" || h.says() != "before" || h.made != 1 || h.stops != stops {
		t.Fatalf("%+v %d", res, h.made)
	}
	r.tick(ctx)
	if len(h.volumes) != 0 {
		t.Fatal(h.volumes)
	}
}

func TestAReadOfThePhoneThatWasCutIsNoBackup(t *testing.T) {
	t.Parallel()
	r, h := phoned(t)
	reached := make(chan struct{})
	old := r.Popcan
	old.step = func(name string) {
		if name == "phone read" {
			close(reached)
			select {}
		}
	}
	go func() { _, _ = old.CreateWeekly(context.WithoutCancel(t.Context())) }()
	<-reached
	r.again(h)
	r.pumped()
	r.pumped()
	for _, it := range r.phones() {
		if it.Status != itemFailed {
			t.Fatalf("%+v", it)
		}
	}
	snaps, err := r.fake.List(t.Context(), func() engine.Area {
		row, _, _ := r.areaOf(t.Context(), ThingPhone, places.Here)
		a, _ := r.door(t.Context(), &row, r.keyNow().Key, "")
		return a
	}())
	if err != nil || len(snaps) != 0 {
		t.Fatalf("%+v %v", snaps, err)
	}
}

func TestAChangeOfTheKeyReachesThePhonesBackups(t *testing.T) {
	t.Parallel()
	r, h := phoned(t)
	it := r.phoneMade(r.beforeUpdate)
	if _, err := r.ChangeKey(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.pumped()
	if len(r.keyNow().Old) != 0 {
		t.Fatal("the old key is still needed")
	}
	h.write("after")
	if res := r.phoneBack(it.ID); res.Error != "" || h.says() != "before" {
		t.Fatalf("%+v", res)
	}
}

func TestASlowPlaceDoesNotHoldUpABackupOfThePhone(t *testing.T) {
	t.Parallel()
	r, _ := phoned(t)
	ctx := t.Context()
	disk := r.disk("usb")
	if _, err := r.SetPhonePlan(ctx, BackupPlanChange{Preset: presetLight, Places: []string{places.Here, disk}}); err != nil {
		t.Fatal(err)
	}
	first := r.phoneMade(r.CreateWeekly)
	r.pumped()
	row, ok, err := r.areaOf(ctx, ThingPhone, disk)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	a, err := r.door(ctx, &row, r.keyNow().Key, "")
	if err != nil {
		t.Fatal(err)
	}
	second := r.phoneMade(r.beforeUpdate)
	release := r.fake.Hold(a.Name)
	defer release()
	r.c.t = r.c.t.Add(time.Hour)
	over := make(chan struct{})
	go func() { defer close(over); r.pump(ctx) }()
	r.until(func() bool { w := r.laneWork(disk); return w != nil && w.Kind == "copy" })
	third, err := r.beforeUpdate(ctx)
	if err != nil || third.Status != itemDone {
		t.Fatalf("%+v %v", third, err)
	}
	release()
	<-over
	r.pumped()
	for _, it := range []BackupItem{first, second, third} {
		if r.state(it.ID, disk) != spotDone {
			t.Fatalf("%s %+v", it.ID, r.phones())
		}
	}
	if n := r.told.take(); len(n) != 0 {
		t.Fatal(n)
	}
}

func (r *rig) until(ok func() bool) {
	r.t.Helper()
	r.within(10*time.Second, ok)
}

func (r *rig) within(d time.Duration, ok func() bool) {
	r.t.Helper()
	for end := time.Now().Add(d); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			r.t.Fatal("it does not come to that")
		}
	}
}

func TestADamagedWeeklyBackupDoesNotTakeTheGoodOneWithIt(t *testing.T) {
	t.Parallel()
	r, _ := phoned(t)
	ctx := t.Context()
	good := r.phoneMade(r.CreateWeekly)
	r.c.t = r.c.t.AddDate(0, 0, 1)
	bad, err := r.record(ctx, ThingPhone, triggerWeekly, "")
	if err != nil {
		t.Fatal(err)
	}
	row, _, err := r.areaOf(ctx, ThingPhone, places.Here)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.q.BackupItemEnd(ctx, db.BackupItemEndParams{Status: itemDone, ID: bad}); err != nil {
		t.Fatal(err)
	}
	if err := r.q.BackupSpotPut(ctx, db.BackupSpotPutParams{BackupID: bad, AreaID: row.ID, State: spotDamaged}); err != nil {
		t.Fatal(err)
	}
	if err := r.keepPhone(ctx); err != nil {
		t.Fatal(err)
	}
	if it := r.phones()[good.ID]; it.Status != itemDone {
		t.Fatalf("%+v", it)
	}
	r.c.t = r.c.t.AddDate(0, 0, 5)
	if due, err := r.WeeklyDue(ctx); err != nil || !due {
		t.Fatal("a damaged backup counts as the weekly one", err)
	}
}

func TestTheWayBackNeedsNoKeyAndSavesThePhoneFirst(t *testing.T) {
	t.Parallel()
	r, h := phoned(t)
	put(t, filepath.Join(h.at("upd"), "x"), "older system")
	h.volumes = []PhoneVolume{{Ref: "upd", Created: r.c.now(), Update: true}}
	res := r.phoneBack("upd")
	if res.Error != "" || res.Copy == "" || h.says() != "older system" {
		t.Fatalf("%+v %q", res, h.says())
	}
	if back := r.phoneBack(res.Copy); back.Error != "" || h.says() != "before" {
		t.Fatalf("%+v %q", back, h.says())
	}
	if err := os.RemoveAll(KeysDir(r.data)); err != nil {
		t.Fatal(err)
	}
	if res := r.phoneBack("upd"); res.Error != "" || res.CopySkipped != TroubleKey || h.says() != "older system" {
		t.Fatalf("%+v %q", res, h.says())
	}
}

func TestAnUpdateThatCouldNotGoBackIsToldAndKeepsItsCopy(t *testing.T) {
	t.Parallel()
	r, h := phoned(t)
	ctx := t.Context()
	put(t, filepath.Join(h.at("upd"), "x"), "older system")
	h.volumes = []PhoneVolume{{Ref: "upd", Created: r.c.now(), Update: true}}
	r.RestoreEnded(ctx, "upd", errors.Join(fleet.ErrHalf, fleet.ErrGivenUp))
	r.c.t = r.c.t.AddDate(0, 0, 8)
	r.again(h)
	r.tick(ctx)
	st := r.PhoneStatus(ctx)
	if st.LastRestore == nil || !st.LastRestore.Half || st.WayBack == nil || len(h.volumes) != 1 {
		t.Fatalf("%+v %v", st, h.volumes)
	}
	stops := h.stops
	if res := r.phoneBack("upd"); res.Error != "" || res.Half || res.CopySkipped != TroubleDamaged || h.stops != stops {
		t.Fatalf("%+v", res)
	}
}

func TestAHalfPhoneOnAFullDiskIsToldOnceWithTheReason(t *testing.T) {
	t.Parallel()
	r, _ := phoned(t)
	r.svc.free = func() (int64, error) { return spare - 1, nil }
	for range 2 {
		r.RestoreEnded(t.Context(), "upd", errors.Join(fleet.ErrHalf, fleet.ErrGivenUp))
	}
	r.svc.Wait()
	if told := r.told.take(); len(told) != 1 || !told[0].Half || told[0].Why != TroubleNoSpace {
		t.Fatalf("%+v", told)
	}
}

func TestARestoreStopsThePhoneOnce(t *testing.T) {
	t.Parallel()
	r, h := phoned(t)
	disk := r.disk("usb")
	if _, err := r.SetPhonePlan(t.Context(), BackupPlanChange{Preset: presetFull, Places: []string{places.Here, disk}}); err != nil {
		t.Fatal(err)
	}
	it := r.phoneMade(r.beforeUpdate)
	r.pumped()
	r.c.t = r.c.t.Add(time.Hour)
	halts, off := h.halts, false
	h.open = func() {
		off = off || h.off || h.halts != halts
		h.write("until the last moment")
	}
	if _, err := r.RestorePhone(t.Context(), it.ID, disk); err != nil {
		t.Fatal(err)
	}
	r.svc.Wait()
	res := r.PhoneStatus(t.Context()).LastRestore
	if off || h.halts != halts+1 || res.Error != "" || res.Copy == "" || h.says() != "before" {
		t.Fatalf("stopped %d times, off meanwhile: %v, %+v", h.halts-halts, off, res)
	}
	h.open = nil
	if back := r.phoneBack(res.Copy); back.Error != "" || h.says() != "until the last moment" {
		t.Fatalf("what the phone got meanwhile is lost: %+v %q", back, h.says())
	}
}

func TestAHalfPhoneOnAnotherServerIsJudgedByTheDiskThere(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		here, there int64
		want        BackupTrouble
	}{
		"full there": {1 << 40, spare - 1, TroubleNoSpace},
		"full here":  {spare - 1, 1 << 40, TroubleInterrupted},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, h := phoned(t)
			r.SetPhone(farHandset{handset: h, free: c.there})
			r.svc.free = func() (int64, error) { return c.here, nil }
			r.RestoreEnded(t.Context(), "upd", errors.Join(fleet.ErrHalf, fleet.ErrGivenUp))
			r.svc.Wait()
			if st := r.PhoneStatus(t.Context()); st.LastRestore == nil || st.LastRestore.Error != c.want {
				t.Fatalf("%+v", st.LastRestore)
			}
		})
	}
}

func TestABackupNamesTheProcessorOfThePhonesServer(t *testing.T) {
	t.Parallel()
	for arch, want := range map[string]string{"riscv64": tagArch + "riscv64", "": ""} {
		r, h := phoned(t)
		h.arch = arch
		r.phoneMade(r.beforeUpdate)
		row, ok, err := r.areaOf(t.Context(), ThingPhone, places.Here)
		if err != nil || !ok {
			t.Fatal(ok, err)
		}
		a, err := r.door(t.Context(), &row, r.keyNow().Key, "")
		if err != nil {
			t.Fatal(err)
		}
		snaps, err := r.fake.List(t.Context(), a)
		if err != nil || len(snaps) != 1 {
			t.Fatal(snaps, err)
		}
		i := slices.IndexFunc(snaps[0].Tags, func(s string) bool { return strings.HasPrefix(s, tagArch) })
		if want == "" && i >= 0 || want != "" && (i < 0 || snaps[0].Tags[i] != want) {
			t.Fatal(snaps[0].Tags)
		}
	}
}
