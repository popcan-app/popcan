package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/engine/restic"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/ids"
)

// cutWhileDeleting leaves the exclusive lock of a real run that was ended without a warning.
func cutWhileDeleting(t *testing.T, a engine.Area) {
	t.Helper()
	l := enginetest.Local{Program: enginetest.Program(t, restic.Version), Cache: t.TempDir()}
	started := make(chan *os.Process, 1)
	l.Started = func(p *os.Process) { started <- p }
	over := make(chan error, 1)
	go func() { over <- restic.New(l).Prune(t.Context(), a) }()
	p := <-started
	for end := time.Now().Add(20 * time.Second); ; {
		names, _ := filepath.Glob(filepath.Join(a.Reach.Folder, "locks", "*"))
		if slices.ContainsFunc(names, func(n string) bool { return len(filepath.Base(n)) == 64 }) {
			break
		}
		if time.Now().After(end) {
			t.Fatal("it never took a lock")
		}
		time.Sleep(time.Millisecond)
	}
	if err := p.Signal(syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	if err := <-over; err == nil {
		t.Fatal("it ended before it was cut")
	}
	if err := restic.New(enginetest.Local{Program: l.Program, Cache: l.Cache}).Prune(t.Context(), a); !errors.Is(err, engine.ErrLocked) {
		t.Fatal("no lock was left:", err)
	}
}

// lostWhileDeleting is a server made from the backup of one that had Popcan, a phone and an app in a place and was cut off
// while it deleted in each of the three areas there.
func lostWhileDeleting(t *testing.T) (n *appRig, app, phone string, areas []engine.Area) {
	t.Helper()
	r := &appRig{rig: realRig(t)}
	r.with(r.real)
	ctx := t.Context()
	far := r.disk("far")
	if err := r.SetAppPlan(ctx, "notes", presetLight, []string{far}); err != nil {
		t.Fatal(err)
	}
	one := r.save("notes", "one", AppOrder{})
	if _, err := r.st.DB.ExecContext(ctx, "INSERT INTO owner (id, name, webauthn_id, created_at) VALUES (1, 'Me', x'00', 1)"); err != nil {
		t.Fatal(err)
	}
	r.firstReal()
	r.pumped()
	pl, err := r.book.Get(far)
	if err != nil {
		t.Fatal(err)
	}
	keys := r.keyNow()
	for _, name := range []string{ThingPopcan, ThingPhone, "app-notes"} {
		a, err := r.book.Area(ctx, pl, name, engine.NewSecret(keys.Key), "")
		if err != nil {
			t.Fatal(err)
		}
		areas = append(areas, a)
	}
	phone = ids.New(idPrefix)
	from := t.TempDir()
	put(t, filepath.Join(from, "x"), "the phone")
	if err := errors.Join(r.real.Init(ctx, areas[1], nil), r.book.Hold(ctx, r.real, areas[1])); err != nil {
		t.Fatal(err)
	}
	if _, err := r.real.Backup(ctx, areas[1], engine.Source{Folder: from}, []string{tagFormat, tagWhy + "weekly", tagID + phone}, nil); err != nil {
		t.Fatal(err)
	}
	for _, a := range areas {
		cutWhileDeleting(t, a)
	}

	n = &appRig{rig: r.next()}
	n.v = visited{r.v.Engine, filepath.Join(t.TempDir(), "app")}
	n.real, n.disks = n.v, r.disks
	n.wire()
	if _, err := n.UsePlace(ctx, BackupPlaceInput{Kind: "disk", Name: "far", Folder: "far"}); err != nil {
		t.Fatal(err)
	}
	n.wants("locked")
	x := n.opened(keys.Key)
	if _, err := n.TakeArrival(ctx, x.Found[0].ID, true); err != nil {
		t.Fatal(err)
	}
	n.wants("ready")
	n.restart()
	n.pumped()
	return n, one.ID, phone, areas
}

func (r *rig) suggested() BackupPlace {
	r.t.Helper()
	pl, err := r.Places(r.t.Context())
	if err != nil || len(pl.Suggested) != 1 {
		r.t.Fatalf("%+v %v", pl, err)
	}
	return pl.Suggested[0]
}

func TestResticAServerLostWhileItDeletedIsFollowed(t *testing.T) {
	t.Parallel()
	n, one, phone, areas := lostWhileDeleting(t)
	ctx := t.Context()
	if n.numbered() != "before" || n.arriving() != phone {
		t.Fatal("the backup or the phone did not come:", n.numbered(), n.arriving())
	}
	id := n.suggested().ID
	refused := func(why string, off places.Off) {
		t.Helper()
		if x, err := n.AcceptPlace(ctx, id, off); err != nil || x.Error != TroubleLocked {
			t.Fatalf("%s: %+v %v", why, x, err)
		}
		if got := n.suggested(); got.Error != TroubleLocked || got.Looks {
			t.Fatalf("%s is not said: %+v", why, got)
		}
	}
	refused("without the owner's word", places.OffUnsaid)
	app := areas[2]
	if err := n.real.Unlock(ctx, app); err != nil {
		t.Fatal(err)
	}
	third, err := n.real.AddKey(ctx, app, engine.NewSecret("another"), "popcan-writer-7-aaaaaaaaaaaaaaaa")
	if err != nil {
		t.Fatal(err)
	}
	cutWhileDeleting(t, app)
	refused("a lock of a server that may live", places.OffLost)
	if err := n.real.Prune(ctx, app); !errors.Is(err, engine.ErrLocked) {
		t.Fatal("it was taken away:", err)
	}
	if err := errors.Join(n.real.Unlock(ctx, app), n.real.RemoveKey(ctx, app, third)); err != nil {
		t.Fatal(err)
	}
	cutWhileDeleting(t, app)
	if x, err := n.AcceptPlace(ctx, id, places.OffLost); err != nil || x.Place == nil {
		t.Fatalf("%+v %v", x, err)
	}
	if got := n.ArrivingApps(ctx); got["notes"] != one {
		t.Fatal("its copy is not known before the area is read again:", got)
	}
	if err := n.BringApp(ctx, "notes", one, n.by(), nil); err != nil || n.text != "one" {
		t.Fatal(n.text, err)
	}
	for _, a := range areas {
		if err := n.real.Prune(ctx, a); err != nil {
			t.Error(a.Name, "stays locked:", err)
		}
	}
}

func TestAPlaceWhoseLockIsOfAnyServerGoesOnWithTheOwnersWord(t *testing.T) {
	r := withApps(t)
	ctx := t.Context()
	far := r.disk("far")
	if err := r.SetAppPlan(ctx, "notes", presetLight, []string{far}); err != nil {
		t.Fatal(err)
	}
	r.save("notes", "one", AppOrder{})
	r.pumped()
	pl, err := r.book.Get(far)
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.book.Area(ctx, pl, "app-notes", engine.NewSecret(r.keyNow().Key), "")
	if err != nil {
		t.Fatal(err)
	}
	n := r.follow(false)
	told := 0
	n.o.Coming = func(context.Context) { told++ }
	if _, err := n.fake.AddKey(ctx, a, engine.NewSecret("another"), "popcan-writer-7-aaaaaaaaaaaaaaaa"); err != nil {
		t.Fatal(err)
	}
	n.fake.StopBefore(1)
	if err := n.fake.Prune(ctx, a); !errors.Is(err, engine.ErrInterrupted) {
		t.Fatal(err)
	}
	n.fake.Start()
	id := n.suggested().ID
	if x, err := n.AcceptPlace(ctx, id, places.OffLost); err != nil || x.Error != TroubleLocked || told != 0 {
		t.Fatalf("%+v %v", x, err)
	}
	if x, err := n.AcceptPlace(ctx, id, places.OffAll); err != nil || x.Place == nil || told != 1 {
		t.Fatalf("%+v %v %d", x, err, told)
	}
}
