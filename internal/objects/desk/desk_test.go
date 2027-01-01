package desk

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/objectstest"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestAStorageHereIsMadeAndRemoved(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	c, err := r.Add(t.Context(), objects.StorageAdd{Name: "Home storage"})
	r.must(err)
	if c.State != objects.Making || c.Making == nil || c.Making.Status != running || c.Making.Step != "pull" {
		t.Fatalf("%+v", c)
	}
	_, err = r.ForApps().Give(t.Context(), "notes", want("files"), c.ID)
	r.is(err, objects.ErrState)
	r.once()
	c, err = r.Card(t.Context(), c.ID)
	r.must(err)
	if c.State != objects.Works || c.Making != nil || c.Can.IfNoneMatch != objects.Yes || c.Can.Tried == 0 || c.Free != 400<<30 {
		t.Fatalf("%+v\n%s", c, r.log)
	}
	if a := r.hidden(c.ID); a == nil || a.State != run.Healthy {
		t.Fatalf("%+v", a)
	}
	if left := r.real(c.ID).Files("popcan-health"); len(left) != 0 {
		t.Fatal(left)
	}
	_, err = r.Add(t.Context(), objects.StorageAdd{Name: "home STORAGE"})
	r.is(err, objects.ErrExists)
	_, err = r.Add(t.Context(), objects.StorageAdd{Name: "Other", Disk: "0b1e7a52-3c4d-4e5f-8a9b-0c1d2e3f4a5b"})
	r.is(err, objects.ErrNotBuilt)
	_, err = r.Add(t.Context(), objects.StorageAdd{Name: "Other", Machine: "m_attic"})
	r.is(err, objects.ErrUnsupported)
	_, err = r.MoveStorage(t.Context(), c.ID, objects.StorageTo{Disk: "0b1e7a52-3c4d-4e5f-8a9b-0c1d2e3f4a5b"})
	r.is(err, objects.ErrNotBuilt)
	r.must(r.RemoveStorage(t.Context(), c.ID))
	if r.hidden(c.ID) != nil || r.stash.Len() != 0 {
		t.Fatal("something of it stayed")
	}
	r.is(r.RemoveStorage(t.Context(), c.ID), objects.ErrNotFound)
}

func TestAStorageThatDoesNotStartSaysWhyAndIsTriedAgain(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.engine.Away(true)
	c, err := r.Add(t.Context(), objects.StorageAdd{Name: "Home"})
	r.must(err)
	r.once()
	c, err = r.Card(t.Context(), c.ID)
	r.must(err)
	if c.State != objects.Making || c.Making == nil || c.Making.Status != failed || c.Making.Code != "download" {
		t.Fatalf("%+v %+v", c, c.Making)
	}
	r.once()
	r.engine.Away(false)
	again, err := r.Try(t.Context(), objects.StorageAsk{ID: c.ID, Kind: objects.Own})
	r.must(err)
	r.once()
	if again, err = r.Tried(t.Context(), again.ID); err != nil || again.Status != passed {
		t.Fatal(again, err)
	}
	// One that was cut in the making goes on after a restart of the server.
	c, err = r.Add(t.Context(), objects.StorageAdd{Name: "Second"})
	r.must(err)
	r.Desk.mu.Lock()
	r.places[c.ID].making.stop()
	r.Desk.mu.Unlock()
	r.again()
	r.once()
	if c, err = r.Card(t.Context(), c.ID); err != nil || c.State != objects.Works {
		t.Fatal(c, err)
	}
	// Stopping the making takes everything away.
	c, err = r.Add(t.Context(), objects.StorageAdd{Name: "Third"})
	r.must(err)
	got, err := r.StopTry(t.Context(), c.Making.ID)
	if err != nil || got.Status != stopped {
		t.Fatal(got, err)
	}
	_, err = r.Card(t.Context(), c.ID)
	r.is(err, objects.ErrNotFound)
}

func TestAnAppGetsItsBucketAndKeyOnce(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	id := r.home("Home")
	apps := r.ForApps()
	v, err := apps.Give(t.Context(), "notes", want("files", "back_ups"), "")
	r.must(err)
	if v.Address != "http://popcan.internal:9000" || v.Port != "9000" || v.Buckets["files"] != "notes-files" || v.Buckets["back_ups"] != "notes-back-ups" || v.Secret.Empty() {
		t.Fatalf("%+v", v)
	}
	k, ok := r.Key(v.Key)
	if !ok || k.App != "notes" || len(k.Rights) != 2 || k.Secret.Open() != v.Secret.Open() {
		t.Fatalf("%+v %v", k, ok)
	}
	r.again()
	w, err := r.ForApps().Give(t.Context(), "notes", want("files", "back_ups"), "")
	r.must(err)
	if w.Key != v.Key || w.Secret.Open() != v.Secret.Open() || w.Buckets["files"] != v.Buckets["files"] {
		t.Fatalf("%+v", w)
	}
	b, ok := r.Bucket("notes-files")
	if !ok || b.At != (objects.Side{Storage: id, Bucket: "notes-files", Gen: 1}) || b.App != "notes" || b.Slot != "files" || b.Closed != "" || b.Full || b.Moving {
		t.Fatalf("%+v", b)
	}
	d, err := r.Detail(t.Context(), "notes-files")
	r.must(err)
	if d.Title != "NOTES" || d.For != "Notes and files" || len(d.Access) != 1 || d.Removeable || !d.Backup.Possible || !d.Backup.On || d.Warning != objects.NoBackup {
		t.Fatalf("%+v", d)
	}
	r.is(r.RemoveBucket(t.Context(), "notes-files"), objects.ErrInUse)
	r.is(r.RemoveStorage(t.Context(), id), objects.ErrInUse)
	write(t, r.real(id), "notes-files", "a", "text")
	r.must(r.ForApps().End(t.Context(), "notes", false))
	if _, ok := r.Key(v.Key); ok {
		t.Fatal("the key stayed")
	}
	if all, _ := r.real(id).Buckets(t.Context()); !slices.Equal(all, []string{"popcan-health"}) {
		t.Fatal(all)
	}
	r.must(r.RemoveStorage(t.Context(), id))
}

func TestFilesOutsideOutliveTheirAppUntilTheOwnerSaysSo(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	id := r.provider("Cloud")
	v, err := r.ForApps().Give(t.Context(), "notes", want("files"), id)
	r.must(err)
	b, _ := r.Bucket(v.Buckets["files"])
	write(t, r.real(id), b.At.Bucket, "a", "text")
	r.must(r.ForApps().End(t.Context(), "notes", false))
	if _, ok := r.Key(v.Key); ok || len(r.real(id).Files(b.At.Bucket)) != 1 {
		t.Fatal("the key stayed, or the files went")
	}
	// One that gets its name later does not find them.
	n, err := r.ForApps().Give(t.Context(), "notes", want("files"), id)
	r.must(err)
	is, _ := r.Bucket(n.Buckets["files"])
	if is.Name == b.Name || n.Key == v.Key || len(r.real(id).Files(is.At.Bucket)) != 0 {
		t.Fatalf("%+v", n)
	}
	r.must(r.RemoveBucket(t.Context(), b.Name))
	r.must(r.ForApps().End(t.Context(), "notes", true))
	r.must(r.ForApps().End(t.Context(), "notes", true))
	if all, _ := r.Buckets(t.Context()); len(all) != 0 {
		t.Fatal(all)
	}
	r.must(r.RemoveStorage(t.Context(), id))
}

func TestWhatAnAppMayNotAsk(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.home("Home")
	browser := want("files")
	browser[0].Browser = true
	unused := want("files")
	unused[0].Use = false
	for name, x := range map[string]struct {
		in   func() error
		want error
	}{
		"nothing":    {func() error { _, err := r.ForApps().Give(t.Context(), "a", nil, ""); return err }, objects.ErrInvalid},
		"not used":   {func() error { _, err := r.ForApps().Give(t.Context(), "a", unused, ""); return err }, objects.ErrInvalid},
		"browser":    {func() error { _, err := r.ForApps().Give(t.Context(), "a", browser, ""); return err }, objects.ErrUnsupported},
		"no storage": {func() error { _, err := r.ForApps().Give(t.Context(), "a", want("files"), "sto_x"); return err }, objects.ErrNotFound},
		"no bucket": {func() error {
			_, err := r.Give(t.Context(), objects.Key{Kind: objects.KeyApp, App: "a", Rights: []objects.Right{{Bucket: "none"}}})
			return err
		}, objects.ErrInvalid},
		"bad name":    {func() error { _, err := r.Make(t.Context(), objects.Bucket{Name: "../x"}); return err }, objects.ErrInvalid},
		"no such key": {func() error { return r.Take(t.Context(), "PC") }, objects.ErrNotFound},
	} {
		if err := x.in(); !errors.Is(err, x.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A bucket cut in the making is closed until it is there, one that was there and is gone is never made again.
func TestABucketIsMadeOnce(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	id := r.home("Home")
	r.real(id).Fault(func(f *objectstest.Faults) { f.Silent = true })
	_, err := r.ForApps().Give(t.Context(), "notes", want("files"), id)
	r.is(err, objects.ErrUnclear)
	if b, ok := r.Bucket("notes-files"); !ok || b.Closed != objects.ClosedMaking {
		t.Fatal(b, ok)
	}
	r.once()
	if c, _ := r.Card(t.Context(), id); c.State != objects.Away || len(c.Affected) != 1 || c.Affected[0].App != "notes" {
		t.Fatalf("%+v", c)
	}
	r.real(id).Fault(func(f *objectstest.Faults) { f.Silent = false })
	r.again()
	r.once()
	if b, _ := r.Bucket("notes-files"); b.Closed != "" {
		t.Fatal(b)
	}
	r.must(r.real(id).RemoveBucket(t.Context(), "notes-files"))
	r.once()
	r.once()
	if b, _ := r.Bucket("notes-files"); b.Closed != objects.ClosedGone {
		t.Fatal(b)
	}
	if all, _ := r.real(id).Buckets(t.Context()); slices.Contains(all, "notes-files") {
		t.Fatal("it was made again")
	}
	cards, err := r.Cards(t.Context())
	if err != nil || cards[0].State != objects.BucketGone {
		t.Fatal(cards, err)
	}
	// It comes back when its disk does, and not for an empty one somebody made.
	r.must(r.real(id).MakeBucket(t.Context(), "notes-files"))
	r.once()
	if b, _ := r.Bucket("notes-files"); b.Closed != objects.ClosedGone {
		t.Fatal(b)
	}
	write(t, r.real(id), "notes-files", "a", "text")
	r.once()
	if b, _ := r.Bucket("notes-files"); b.Closed != "" {
		t.Fatal(b)
	}
}

func TestABackupKeepsAwayFromTheBucketsOfApps(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	id := r.provider("Cloud")
	b, err := r.Make(t.Context(), objects.Bucket{Name: "notes-files", App: "notes", Slot: "files", At: objects.Side{Storage: id}})
	r.must(err)
	r.home("Home")
	r.again()
	if !r.HasBucket(away, b.At.Bucket) || r.HasBucket(away, "copies") || r.HasBucket("https://elsewhere.example.com", b.At.Bucket) || r.HasBucket("", "copies") {
		t.Fatal("the buckets of apps are not told from others")
	}
}

func TestAProviderGetsNamesNobodyElseHas(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	id := r.provider("Cloud")
	v, err := r.ForApps().Give(t.Context(), "notes", want("files"), id)
	r.must(err)
	b, _ := r.Bucket(v.Buckets["files"])
	if b.Name != "notes-files" || !strings.HasPrefix(b.At.Bucket, "notes-files-") || len(b.At.Bucket) != len("notes-files-")+6 {
		t.Fatal(b)
	}
	d, err := r.Detail(t.Context(), b.Name)
	if err != nil || d.Backup.Possible || d.Kind != objects.Outside || d.Warning != objects.NoBackup {
		t.Fatal(d, err)
	}
	// A bucket with files under a name we wanted is somebody else's.
	taken := &takenOnce{Store: r.fake(away)}
	r.put(away, taken)
	r.again()
	v, err = r.ForApps().Give(t.Context(), "photos", want("files"), id)
	r.must(err)
	if b, _ := r.Bucket(v.Buckets["files"]); b.At.Bucket == taken.name || taken.name == "" || len(taken.Files(taken.name)) != 1 {
		t.Fatal(b, taken.name)
	}
}

type takenOnce struct {
	*objectstest.Store
	name string
}

func (s *takenOnce) MakeBucket(ctx context.Context, name string) error {
	if s.name == "" {
		s.name = name
		if err := s.Store.MakeBucket(ctx, name); err != nil {
			return err
		}
		_, err := s.Put(ctx, name, "theirs", strings.NewReader("x"), 1, objects.Object{}, objects.Condition{})
		return err
	}
	return s.Store.MakeBucket(ctx, name)
}

func TestASwitchIsOnTheDiskOrTheBucketTakesNoWrite(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	home, cloud := r.home("Home"), r.provider("Cloud")
	_, err := r.ForApps().Give(t.Context(), "notes", want("files"), home)
	r.must(err)
	b, _ := r.Bucket("notes-files")
	to := objects.Side{Storage: cloud, Bucket: "there"}
	wrong := b.At
	wrong.Gen++
	r.is(r.Switch(t.Context(), b.Name, wrong, to, nil), objects.ErrChanged)
	refused := errors.New("no")
	r.is(r.Switch(t.Context(), b.Name, b.At, to, func(*sql.Tx) error { return refused }), refused)
	if is, _ := r.Bucket(b.Name); is.At != b.At || is.Full {
		t.Fatal(is)
	}
	var path string
	r.must(r.st.DB.QueryRowContext(t.Context(), "SELECT file FROM pragma_database_list WHERE name = 'main'").Scan(&path))
	if os.Getuid() == 0 {
		t.Skip("root reads every file")
	}
	r.must(os.Chmod(filepath.Clean(path)+"-wal", 0))
	err = r.Switch(t.Context(), b.Name, b.At, to, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(t.Context(), "INSERT INTO settings (key, value, updated_at) VALUES ('also', '1', 1)")
		return err
	})
	if err == nil {
		t.Fatal("a switch that is not on the disk was a yes")
	}
	if is, ok := r.Bucket(b.Name); ok {
		t.Fatal(is, "it takes writes while nobody knows where it is")
	}
	r.later(2 * settleWait)
	if is, ok := r.Bucket(b.Name); ok {
		t.Fatal(is, "it takes writes before the disk has it")
	}
	r.must(os.Chmod(filepath.Clean(path)+"-wal", 0o600))
	r.later(2 * settleWait)
	is, _ := r.Bucket(b.Name)
	if is.Full || is.At != (objects.Side{Storage: cloud, Bucket: "there", Gen: 2}) {
		t.Fatal(is)
	}
	r.must(r.Switch(t.Context(), b.Name, is.At, b.At, nil))
	r.again()
	if is, _ := r.Bucket(b.Name); is.At != (objects.Side{Storage: home, Bucket: "notes-files", Gen: 3}) {
		t.Fatal(is)
	}
}

func TestAMoveClosesTheBucketUntilItWatches(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	home := r.home("Home")
	_, err := r.ForApps().Give(t.Context(), "notes", want("files"), home)
	r.must(err)
	r.must(r.st.Q.StorageMoveAdd(t.Context(), db.StorageMoveAddParams{ID: "mov_1", Bucket: "notes-files", FromStorage: home, FromBucket: "notes-files", ToStorage: "sto_b", ToBucket: "x", Step: "planned", Data: "{}", Now: 1}))
	r.again()
	step := func(s string) {
		_, err := r.st.Q.StorageMoveStep(t.Context(), db.StorageMoveStepParams{Step: s, Data: "{}", Now: 2, ID: "mov_1"})
		r.must(err)
	}
	if b, _ := r.Bucket("notes-files"); b.Moving {
		t.Fatal("a plan holds up nothing")
	}
	step("copy")
	r.again()
	if b, _ := r.Bucket("notes-files"); !b.Moving {
		t.Fatal("a move takes writes past its list")
	}
	r.is(r.Remove(t.Context(), "notes-files", true), objects.ErrInUse)
	r.is(r.ForApps().End(t.Context(), "notes", true), objects.ErrInUse)
	// The mover writes its rows itself, and the end of a move has to be seen at once.
	step("over")
	if b, _ := r.Bucket("notes-files"); b.Moving {
		t.Fatal("the end of the move was not seen")
	}
}

func TestAfterARestoreElsewhereTheOwnerSaysWhichSideHolds(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	home, cloud := r.home("Home"), r.provider("Cloud")
	for _, app := range []string{"notes", "photos", "plain", "lost"} {
		_, err := r.ForApps().Give(t.Context(), app, want("files"), home)
		r.must(err)
	}
	r.must(r.fake(away).MakeBucket(t.Context(), "went-here"))
	raw, err := json.Marshal(Moved{Storage: cloud, Bucket: "went-here"})
	r.must(err)
	write(t, r.real(home), "notes-files", objects.Mark+"mov_1", string(raw))
	write(t, r.real(home), "photos-files", objects.Mark+"mov_2", "garbage")
	r.must(r.real(home).RemoveBucket(t.Context(), "lost-files"))
	_, err = r.st.DB.ExecContext(t.Context(), "UPDATE storage_buckets SET closed = 'unseen'")
	r.must(err)
	r.again()
	if b, _ := r.Bucket("plain-files"); b.Closed != objects.ClosedUnseen {
		t.Fatal(b)
	}
	r.once()
	got := map[string]string{}
	all, err := r.Buckets(t.Context())
	r.must(err)
	for _, b := range all {
		got[b.Name] = b.Closed
	}
	if fmt.Sprint(got) != "map[lost-files:gone notes-files:moved photos-files:moved plain-files:]" {
		t.Fatal(got)
	}
	_, err = r.ChangeBucket(t.Context(), "plain-files", objects.BucketChange{Side: "old"})
	r.is(err, objects.ErrState)
	_, err = r.ChangeBucket(t.Context(), "photos-files", objects.BucketChange{Side: "new"})
	r.is(err, objects.ErrNotFound)
	d, err := r.ChangeBucket(t.Context(), "photos-files", objects.BucketChange{Side: "old"})
	if err != nil || d.State != objects.BucketWorks || len(r.real(home).Files("photos-files")) != 0 {
		t.Fatal(d, err)
	}
	d, err = r.ChangeBucket(t.Context(), "notes-files", objects.BucketChange{Side: "new"})
	if b, _ := r.Bucket("notes-files"); err != nil || d.State != objects.BucketWorks || b.At.Storage != cloud || b.At.Bucket != "went-here" {
		t.Fatal(d, b, err)
	}
}

func TestTheFloorOfTheDiskAndTheSizes(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	home, cloud := r.home("Home"), r.provider("Cloud")
	_, err := r.ForApps().Give(t.Context(), "notes", want("files"), home)
	r.must(err)
	for i := range 2500 {
		write(t, r.real(home), "notes-files", fmt.Sprintf("f%04d", i), "four")
	}
	write(t, r.real(home), "notes-files", objects.Mark+"mov_1", "{}")
	r.once()
	d, err := r.Detail(t.Context(), "notes-files")
	if err != nil || d.Bytes != 10_000 || d.Files != 2500 || d.Measured == 0 {
		t.Fatal(d, err)
	}
	r.mu.Lock()
	r.free = 12 << 30
	r.mu.Unlock()
	r.once()
	p, err := r.Page(t.Context())
	r.must(err)
	h, err := r.Card(t.Context(), home)
	r.must(err)
	if h.State != objects.NearlyFull || h.Used != 10_000 || p.Room == nil || p.Room.Bucket != "notes-files" || p.Room.To != cloud || p.FreeHere != 12<<30 || len(p.Providers) != 6 {
		t.Fatalf("%+v", p)
	}
	r.mu.Lock()
	r.free = 4 << 30
	r.mu.Unlock()
	r.once()
	if b, _ := r.Bucket("notes-files"); !b.Full || b.Closed != "" {
		t.Fatal(b)
	}
	if c, _ := r.Card(t.Context(), home); c.State != objects.NoWrites || len(c.Affected) != 1 {
		t.Fatal(c)
	}
	o, err := r.Offers(t.Context(), "", spec.Copies{}, 1)
	if err != nil || o[0].ID != home || !o[0].Usual || o[0].Why != "room" || o[1].Why != "" {
		t.Fatal(o, err)
	}
	r.Wrote("notes-files", 5, false)
	flushed := r.engine.flushes
	r.once()
	if r.engine.flushes <= flushed {
		t.Fatal("what was written is not flushed")
	}
}

func TestWhatWasUsedAndAskedIsKept(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	home := r.home("Home")
	v, err := r.ForApps().Give(t.Context(), "notes", want("files"), home)
	r.must(err)
	stop := r.run()
	r.Used(v.Key, r.from("10.0.0.7"))
	r.Wrote("notes-files", 1, true)
	stop()
	r.again()
	d, err := r.Detail(t.Context(), "notes-files")
	if b, _ := r.Bucket("notes-files"); err != nil || !b.Asked || d.Access[0].Used == 0 || d.Access[0].From != "10.0.0.7" {
		t.Fatal(d, err)
	}
	weak := &ignores{Store: objectstest.NewStore()}
	r.put(away, weak)
	r.provider("Weak")
	d, err = r.Detail(t.Context(), "notes-files")
	if err != nil || len(d.CanMoveTo) != 1 || d.CanMoveTo[0].Why != "conditions" {
		t.Fatal(d.CanMoveTo, err)
	}
}

func TestALostSecretIsMadeAnew(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	home := r.home("Home")
	v, err := r.ForApps().Give(t.Context(), "notes", want("files"), home)
	r.must(err)
	keys, err := r.st.Q.StorageKeys(t.Context())
	r.must(err)
	places, err := r.st.Q.StoragePlaces(t.Context())
	r.must(err)
	r.must(errors.Join(r.stash.Delete(t.Context(), keys[0].Secret), r.stash.Delete(t.Context(), places[0].Secret)))
	r.again()
	if _, ok := r.Key(v.Key); ok {
		t.Fatal("a key without a secret opens something")
	}
	w, err := r.ForApps().Give(t.Context(), "notes", want("files"), home)
	r.must(err)
	if w.Key != v.Key || w.Secret.Empty() || w.Secret.Open() == v.Secret.Open() {
		t.Fatal(w)
	}
	r.once()
	if s, _ := r.Storage(home); s.Secret.Empty() {
		t.Fatal("the storage has no key")
	}
}

// Nothing the panel gets and nothing in the log has a secret in it.
func TestNoSecretIsShown(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	home, cloud := r.home("Home"), r.provider("Cloud")
	v, err := r.ForApps().Give(t.Context(), "notes", want("files"), home)
	r.must(err)
	r.fake(away).Fault(func(f *objectstest.Faults) { f.Silent = true })
	r.later(7 * time.Hour)
	r.once()
	page, err := r.Page(t.Context())
	r.must(err)
	detail, err := r.Detail(t.Context(), "notes-files")
	r.must(err)
	s, _ := r.Storage(home)
	o, _ := r.Storage(cloud)
	k, _ := r.Key(v.Key)
	raw, err := json.Marshal([]any{page, detail, s, o, k})
	r.must(err)
	all := string(raw) + fmt.Sprintf("%+v %#v %+v", s, o, k) + r.log.String()
	for _, secret := range []string{v.Secret.Open(), s.Secret.Open(), "very-secret-outside"} {
		if secret == "" || strings.Contains(all, secret) {
			t.Fatal("a secret is shown")
		}
	}
	rest, err := json.Marshal(page.ForOthers())
	r.must(err)
	if strings.Contains(string(rest), "AKIDOUTSIDE") || strings.Contains(string(rest), "s3.example.com") {
		t.Fatal(string(rest))
	}
}
