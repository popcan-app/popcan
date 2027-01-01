package app

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/doctor"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/service"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

// oldStore has one place that nobody took over yet and one that does not answer. The copies of the first are known once it was
// accepted and read.
type oldStore struct {
	copies   []backup.AppCopy
	accepted []string
	known    []backup.BackupPlace
	arriving map[string]string
	arrived  []string
}

func (o *oldStore) Places(context.Context) (backup.BackupPlaces, error) {
	return backup.BackupPlaces{Items: append([]backup.BackupPlace{{ID: "here"}}, o.known...), Suggested: []backup.BackupPlace{{ID: "dead"}, {ID: "usb"}}}, nil
}

func (o *oldStore) AcceptPlace(_ context.Context, id string, _ places.Off) (backup.BackupPlaceTest, error) {
	if id == "dead" {
		return backup.BackupPlaceTest{}, errors.New("no answer")
	}
	o.accepted = append(o.accepted, id)
	o.known = append(o.known, backup.BackupPlace{ID: id})
	return backup.BackupPlaceTest{}, nil
}

func (o *oldStore) AppCopies(context.Context, string) (backup.AppState, error) {
	if len(o.accepted) == 0 {
		return backup.AppState{}, nil
	}
	return backup.AppState{Copies: o.copies}, nil
}

func (o *oldStore) ArrivingApps(context.Context) map[string]string { return maps.Clone(o.arriving) }

func (o *oldStore) AppArrived(app string) error {
	o.arrived = append(o.arrived, app)
	delete(o.arriving, app)
	return nil
}

// goneStore has no place that answers.
type goneStore struct{ oldStore }

func (o *goneStore) AcceptPlace(context.Context, string, places.Off) (backup.BackupPlaceTest, error) {
	return backup.BackupPlaceTest{Error: "unreachable"}, nil
}

type bringer struct {
	asked  []string
	err    error
	shared serverapps.JobStatus
}

func (b *bringer) RestoreShared(_ context.Context, in serverapps.ServerSharedRestore, by serverapps.By) (serverapps.ServerSharedJob, error) {
	if !by.Owner || in.How != serverapps.SharedFill || in.To != "" {
		return serverapps.ServerSharedJob{}, serverapps.ErrInvalid
	}
	b.asked = append(b.asked, "shared "+in.Copy)
	b.shared = serverapps.JobRunning
	return serverapps.ServerSharedJob{}, nil
}

func (b *bringer) SharedBack(context.Context, string, string) (serverapps.JobStatus, error) {
	return b.shared, nil
}

func (b *bringer) BringBack(_ context.Context, app, id string) (serverapps.ServerJob, error) {
	b.asked = append(b.asked, app+" "+id)
	return serverapps.ServerJob{}, b.err
}

func TestTheStoreOfTheLostServerIsTakenOver(t *testing.T) {
	t.Parallel()
	a := &App{Log: store.NopLogger()}
	waits, done := []backup.BackupSpot{{Place: "usb", State: "waiting"}}, []backup.BackupSpot{{Place: "usb", State: "done"}}
	o := &oldStore{copies: []backup.AppCopy{{ID: "b_half", Status: "running"}, {ID: "b_behind", Status: "done", Places: waits}, {ID: "b_new", Status: "done", Places: done}}}
	a.takePlaces(t.Context(), o)
	if !slices.Equal(o.accepted, []string{"usb"}) {
		t.Errorf("%v", o.accepted)
	}
	if all := offered(o.copies); len(all) != 2 || all[1].ID != "b_new" {
		t.Errorf("a copy nobody can read is offered: %+v", all)
	}
	o.accepted = nil
	b := &bringer{}
	if err := a.bringApp(t.Context(), o, b, "notes"); err != nil || !slices.Equal(b.asked, []string{"notes b_new"}) {
		t.Errorf("%v %v", b.asked, err)
	}
	if err := a.bringApp(t.Context(), &goneStore{}, b, "notes"); !errors.Is(err, machines.ErrStore) || len(b.asked) != 1 {
		t.Error(b.asked, err)
	}
}

func TestAnAnswerIsKeptUntilTheCopiesAreKnown(t *testing.T) {
	t.Parallel()
	a := &App{Log: store.NopLogger()}
	b := &bringer{}
	a.machines.places.Lock()
	if a.mayBring(t.Context(), &oldStore{}, "notes", false) != wordNone {
		t.Error("the clock brings a copy while the next place may have a newer one")
	}
	if err := a.bringApp(t.Context(), &oldStore{}, b, "notes"); !errors.Is(err, service.ErrSettles) {
		t.Error("while a place is accepted:", err)
	}
	a.machines.places.Unlock()
	if err := a.bringApp(t.Context(), &oldStore{}, b, "notes"); err != nil {
		t.Error("before its copies are read:", err)
	}
	if len(b.asked) != 0 {
		t.Error(b.asked)
	}
}

func TestTheAnswerOrdersTheRestoreOfEveryApp(t *testing.T) {
	t.Parallel()
	a := &App{Log: store.NopLogger()}
	o := &oldStore{arriving: map[string]string{"notes": "bk_1", "photos": "bk_2", "wiki": "bk_3"}}
	b := &bringer{}
	for _, app := range []string{"notes", "photos", "wiki"} {
		if err := a.bringApp(t.Context(), o, b, app); err != nil {
			t.Error(err)
		}
	}
	if !slices.Equal(b.asked, []string{"notes bk_1", "photos bk_2", "wiki bk_3"}) {
		t.Error(b.asked)
	}
	for _, err := range []error{serverapps.ErrBusy, run.ErrUnavailable, serverapps.ErrThere} {
		b.err = err
		if got := a.bringApp(t.Context(), o, b, "notes"); got != nil {
			t.Errorf("%v: %v", err, got)
		}
	}
	b.err = serverapps.ErrState
	if err := a.bringApp(t.Context(), o, b, "notes"); !errors.Is(err, machines.ErrState) {
		t.Error(err)
	}
	b.err, o.arriving, o.accepted = serverapps.ErrBusy, nil, []string{"usb"}
	o.copies = []backup.AppCopy{{ID: "bk_1", Status: "done", Places: []backup.BackupSpot{{State: "kept"}}}}
	if err := a.bringApp(t.Context(), o, b, "notes"); !errors.Is(err, service.ErrSettles) {
		t.Error("nobody asks again:", err)
	}
}

func TestTheClockWaitsForTheOwnerWithoutARest(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	a := serverIn(t, t.TempDir(), "").a
	set := func(state serverapps.State) {
		t.Helper()
		if _, err := a.Store.DB.ExecContext(ctx, "INSERT INTO server_apps (id, title, machine, placement, wanted, state, since, created_at) VALUES ('notes', 'Notes', '', 1, 0, ?, 1, 1) ON CONFLICT (id) DO UPDATE SET state = excluded.state", string(state)); err != nil {
			t.Fatal(err)
		}
	}
	set(serverapps.Stopped)
	o, b, tried := &oldStore{arriving: map[string]string{"notes": "bk_1", "elsewhere": "bk_2"}}, &bringer{}, map[string]time.Time{}
	word := wordNone
	pass := func(why string, asked int, arrived ...string) {
		t.Helper()
		a.bringAppsOnce(ctx, o, b, func(context.Context, string) appWord { return word }, tried)
		if len(b.asked) != asked || !slices.Equal(o.arrived, arrived) {
			t.Errorf("%s: %v %v", why, b.asked, o.arrived)
		}
	}
	pass("nobody answered", 0, "elsewhere")
	word = wordFree
	b.err = run.ErrUnavailable
	pass("the machine is away", 1, "elsewhere")
	b.err = serverapps.ErrBusy
	pass("a job works on it", 2, "elsewhere")
	b.err = nil
	pass("the order", 3, "elsewhere")
	pass("the job is under way or failed", 3, "elsewhere")
	clear(tried)
	set(serverapps.Removed)
	pass("a removed app waits for its owner", 3, "elsewhere")
	set(serverapps.Running)
	pass("it is back", 3, "elsewhere", "notes")
	set(serverapps.Stopped)
	o.arriving, word = map[string]string{"notes": "bk_1"}, wordLeft
	pass("the owner left it before its copy was known", 3, "elsewhere", "notes", "notes")
}

func TestTheDateOfTheBackupThatWaits(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if got := RestoredFrom(dir); got != 0 {
		t.Error(got)
	}
	if err := os.Mkdir(filepath.Join(dir, "restore"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "restore", "manifest.json"), []byte(`{"created":1766700000123}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := RestoredFrom(dir); got != 1766700000 {
		t.Error(got)
	}
}

func TestAMoveEndsWithItsPart(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	q := serverIn(t, t.TempDir(), "").a
	if err := q.Store.Q.ServerJobCreate(ctx, db.ServerJobCreateParams{ID: "sjob_aaaaaaaaaaaaaaaa", Thing: machines.MainJobs, Kind: "main-move", Step: "warm", Data: `{"was":"m_aaaaaaaaaaaaaaaa"}`, Actor: "owner", StartedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if err := machines.MainBusy(ctx, q.Store.Q); !errors.Is(err, machines.ErrMainMoves) {
		t.Fatal(err)
	}
	if err := q.Settings.Set(ctx, machines.Setting, "false"); err != nil {
		t.Fatal(err)
	}
	if j, err := q.Store.Q.ServerJobLast(ctx, machines.MainJobs); err != nil || j.Stopping == 0 && j.Status == "running" {
		t.Errorf("the move goes on: %+v %v", j, err)
	}
	if err := machines.MainBusy(ctx, q.Store.Q); err != nil {
		t.Error("the apps are held:", err)
	}
	if err := q.Store.Q.DeleteSetting(ctx, machines.Setting); err != nil {
		t.Fatal(err)
	}
	if err := machines.MainBusy(ctx, q.Store.Q); err != nil {
		t.Error("the apps are held by a part that went back to its default:", err)
	}
}

func TestTheAnswerForThePhoneStartsIt(t *testing.T) {
	t.Parallel()
	ctx, dir := t.Context(), t.TempDir()
	a := serverIn(t, dir, "").a
	wants := func(why, want string) {
		t.Helper()
		var got string
		if err := a.Store.DB.QueryRowContext(ctx, "SELECT state FROM devices WHERE id = ?", fleet.PhoneID).Scan(&got); err != nil || got != want {
			t.Errorf("%s: %q %v", why, got, err)
		}
	}
	if _, err := a.Store.DB.ExecContext(ctx, "UPDATE devices SET state = 'stopped'"); err != nil {
		t.Fatal(err)
	}
	if err := a.bringMissing(ctx, "phone", fleet.PhoneID, true); err != nil {
		t.Fatal(err)
	}
	wants("nothing arrives", "stopped")
	if err := errors.Join(os.MkdirAll(filepath.Join(dir, "backups"), 0o700), os.WriteFile(filepath.Join(dir, "backups", "arriving.json"), []byte(`{"id":"`+ids.New("bk_")+`"}`), 0o600)); err != nil {
		t.Fatal(err)
	}
	if err := a.bringMissing(ctx, "phone", fleet.PhoneID, true); err != nil {
		t.Fatal(err)
	}
	wants("the owner's word", "running")
}

func TestTheSignInsOfAgentsDoNotGoAlong(t *testing.T) {
	t.Parallel()
	a := serverIn(t, t.TempDir(), "").a
	again := func() bool {
		return slices.Contains(a.mainChanges(t.Context()), machines.MainChange{Thing: machines.ThingAgents, Fate: "again"})
	}
	if again() {
		t.Error("nobody is signed in")
	}
	if _, err := a.Store.DB.ExecContext(t.Context(), "INSERT INTO agent_connections (id, name, provider, model, kind, created_at, updated_at) VALUES ('c_1', 'Claude', 'claude', '', 'external', 1, 1)"); err != nil {
		t.Fatal(err)
	}
	if !again() {
		t.Error("the page does not say that an agent has to sign in again")
	}
}

func TestTheAnswerForAnAppTurnsServerAppsOn(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	a := serverIn(t, t.TempDir(), "").a
	if err := a.Settings.Reset(ctx, serverapps.Setting); err != nil {
		t.Fatal(err)
	}
	if a.serverAppsOn(ctx) {
		t.Fatal("they are on already")
	}
	if err := a.bringMissing(ctx, "app", "notes", true); err != nil && !errors.Is(err, machines.ErrStore) {
		t.Fatal(err)
	}
	if !a.serverAppsOn(ctx) {
		t.Error("the app has nothing to run in")
	}
}

func TestAServerWithoutHelpersTurnsServerAppsOnForThoseOfTheLostOne(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	a := serverIn(t, t.TempDir(), "").a
	if err := a.Settings.Reset(ctx, serverapps.Setting); err != nil {
		t.Fatal(err)
	}
	o := &oldStore{arriving: map[string]string{}}
	word := wordFree
	pass := func(why string, want bool) {
		t.Helper()
		if err := a.appsOnForLost(ctx, o, func(context.Context, string) appWord { return word }); err != nil || a.serverAppsOn(ctx) != want {
			t.Errorf("%s: %v %v", why, a.serverAppsOn(ctx), err)
		}
	}
	pass("nothing comes", false)
	o.arriving["notes"] = "bk_1"
	pass("an app this server does not know", false)
	if _, err := a.Store.DB.ExecContext(ctx, "INSERT INTO server_apps (id, title, machine, placement, wanted, state, since, created_at) VALUES ('notes', 'Notes', '', 1, 0, 'removed', 1, 1)"); err != nil {
		t.Fatal(err)
	}
	pass("a removed app", false)
	if _, err := a.Store.DB.ExecContext(ctx, "UPDATE server_apps SET state = 'stopped'"); err != nil {
		t.Fatal(err)
	}
	word = wordNone
	pass("nobody answered", false)
	word = wordFree
	if err := a.Settings.Set(ctx, serverapps.Setting, "false"); err != nil {
		t.Fatal(err)
	}
	pass("the owner turned them off", false)
	if err := a.Settings.Reset(ctx, serverapps.Setting); err != nil {
		t.Fatal(err)
	}
	pass("it may come", true)
}

func TestThePlacesThatAreNotUsedSayWhy(t *testing.T) {
	t.Parallel()
	o := &troubled{}
	got, err := storesOf(t.Context(), o)
	want := []machines.MainStore{{ID: "usb", Name: "USB", Trouble: "locked"}, {ID: "nas", Name: "NAS", Looks: true}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("%+v %v", got, err)
	}
}

type troubled struct{ oldStore }

func (*troubled) Places(context.Context) (backup.BackupPlaces, error) {
	return backup.BackupPlaces{Suggested: []backup.BackupPlace{{ID: "usb", Name: "USB", Error: backup.TroubleLocked}, {ID: "nas", Name: "NAS", Looks: true}}}, nil
}

func TestTheClockWakesWhenMoreIsKnownOfTheOtherServer(t *testing.T) {
	t.Parallel()
	a := serverIn(t, t.TempDir(), "").a
	for range 3 {
		a.appsCome(t.Context())
	}
	select {
	case <-a.serverSide.comes:
	default:
		t.Error("it waits for the next round")
	}
}

func TestTheDoctorNamesAppsWhoseCopyStaysBehind(t *testing.T) {
	t.Parallel()
	if r := copiesBehind(nil, nil); r.ID != "" {
		t.Error(r)
	}
	if r := copiesBehind([]string{"notes", "wiki"}, nil); r.ID != "app-copies" || r.Status != doctor.Warn || !strings.Contains(r.Detail, "notes, wiki") {
		t.Error(r)
	}
}

type turned struct {
	oldStore
	left backup.LeftApp
}

func (o *turned) LeftApp(context.Context, string) (backup.LeftApp, error) { return o.left, nil }

func TestAnAppOfTheLostServerComesBackInItsTurn(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	a := serverIn(t, t.TempDir(), "").a
	o := &turned{oldStore{arriving: map[string]string{}}, backup.LeftLooks}
	b := &bringer{}
	pass := func(why string, ordered bool, state, code string, asked int) {
		t.Helper()
		is, why2, err := a.bringInTurn(ctx, o, b, "notes", ordered)
		if err != nil || is != state || why2 != code || len(b.asked) != asked {
			t.Errorf("%s: %q %q %v, asked %q", why, is, why2, err, b.asked)
		}
	}
	job := func(status, code string) {
		t.Helper()
		if _, err := a.Store.DB.ExecContext(ctx, "DELETE FROM server_jobs WHERE thing = 'app:notes'"); err != nil {
			t.Fatal(err)
		}
		if _, err := a.Store.DB.ExecContext(ctx, "INSERT INTO server_jobs (id, thing, kind, step, status, code, data, actor, started_at) VALUES ('sjob_1', 'app:notes', 'restore', 'bring', ?, ?, '{}', 'owner', 1)", status, code); err != nil {
			t.Fatal(err)
		}
	}
	job("failed", "restored")
	pass("its backups are still read", false, "waits", "", 0)
	o.left = backup.LeftNone
	pass("there is no copy", false, "none", "", 0)
	o.left, o.arriving["notes"] = backup.LeftHas, "bk_1"
	b.err = run.ErrUnavailable
	pass("the engine only starts", false, "waits", "", 1)
	b.err = serverapps.ErrThere
	pass("it is here", false, "back", "", 2)
	b.err, o.arriving["notes"] = serverapps.ErrFit, "bk_1"
	pass("it is refused", false, "failed", "other", 3)
	b.err = nil
	pass("the order", false, "comes", "", 4)
	job("running", "")
	pass("under way", true, "comes", "", 4)
	job("failed", "disk")
	pass("it did not work", true, "failed", "disk", 4)
	job("done", "")
	pass("it worked", true, "back", "", 4)
	if _, err := a.Store.DB.ExecContext(ctx, "INSERT INTO server_jobs (id, thing, kind, step, status, code, data, actor, started_at) VALUES ('sjob_2', 'app:notes', 'arrange', 'signin', 'failed', 'other', '{}', 'owner', 2)"); err != nil {
		t.Fatal(err)
	}
	pass("it worked, but not its sign-in", true, "back", "", 4)
	if len(o.arriving) != 0 {
		t.Error("the clock would bring it again", o.arriving)
	}
}

type twoPlaces struct {
	turned
	looks, taken bool
}

func (o *twoPlaces) Places(context.Context) (backup.BackupPlaces, error) {
	if o.taken {
		return backup.BackupPlaces{Items: []backup.BackupPlace{{ID: "here"}, {ID: "nas"}}}, nil
	}
	return backup.BackupPlaces{Items: []backup.BackupPlace{{ID: "here"}}, Suggested: []backup.BackupPlace{{ID: "nas", Looks: o.looks}}}, nil
}

func (o *twoPlaces) AcceptPlace(context.Context, string, places.Off) (backup.BackupPlaceTest, error) {
	o.taken, o.arriving["notes"] = true, "bk_newer"
	return backup.BackupPlaceTest{}, nil
}

func TestAnAppDoesNotComeBackFromAnOlderCopyWhileAPlaceIsUnread(t *testing.T) {
	t.Parallel()
	a, b := serverIn(t, t.TempDir(), "").a, &bringer{}
	o := &twoPlaces{turned: turned{oldStore{arriving: map[string]string{"notes": "bk_older"}}, backup.LeftHas}, looks: true}
	if is, _, err := a.bringInTurn(t.Context(), o, b, "notes", false); err != nil || is != "waits" || len(b.asked) != 0 {
		t.Fatalf("%q %v %q", is, err, b.asked)
	}
	o.looks = false
	if is, _, err := a.bringInTurn(t.Context(), o, b, "notes", false); err != nil || is != "comes" || len(b.asked) != 1 || !strings.Contains(b.asked[0], "bk_newer") {
		t.Fatalf("%q %v %q", is, err, b.asked)
	}
}

type phoneOf struct {
	coming, during bool
	asked          int
}

func (p *phoneOf) BringPhone(context.Context) error {
	p.asked++
	if p.during {
		p.coming = false
	}
	return nil
}

func (p *phoneOf) Coming() bool { return p.coming }

// TestThePhoneThatCameBackIsTurnedOn has its data arrive before the owner's word, after it and in the same moment.
func TestThePhoneThatCameBackIsTurnedOn(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		p    phoneOf
		runs bool
	}{
		"the data is back already": {phoneOf{}, true},
		"it comes just then":       {phoneOf{coming: true, during: true}, true},
		"it is still on its way":   {phoneOf{coming: true}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := serverIn(t, t.TempDir(), "").a
			if err := a.Fleet.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := a.Fleet.Stop(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := a.bringPhone(t.Context(), &tc.p); err != nil || tc.p.asked != 1 {
				t.Fatal(err, tc.p.asked)
			}
			d, err := a.Fleet.Get(t.Context())
			if on := err == nil && d.State != "stopped"; on != tc.runs {
				t.Errorf("%+v %v", d.State, err)
			}
		})
	}
}

func TestARestoreSaysWhatWaits(t *testing.T) {
	t.Parallel()
	if got := restoredWords(nil, nil, false, false); got != "" {
		t.Errorf("nothing waits: %q", got)
	}
	got := restoredWords([]backup.BackupPlace{{Name: "NAS"}}, []string{"Memos"}, true, false)
	for _, x := range []string{"NAS", "Memos", "Bring back all apps", "Your phone"} {
		if !strings.Contains(got, x) {
			t.Errorf("%q does not name %s", got, x)
		}
	}
	if strings.Contains(got, "Your other servers") {
		t.Error("a single server has no others:", got)
	}
	a := serverIn(t, t.TempDir(), "").a
	if _, err := a.Store.DB.ExecContext(t.Context(), "INSERT INTO server_apps (id, title, machine, placement, wanted, state, since, created_at, plan) VALUES ('notes', 'Notes', '', 1, 0, 'stopped', 1, 1, 'x')"); err != nil {
		t.Fatal(err)
	}
	for want := range 2 {
		var n int
		if err := a.Store.DB.QueryRowContext(t.Context(), "SELECT count(*) FROM inbox_items WHERE body LIKE '%Bring back all apps%'").Scan(&n); err != nil || n != want {
			t.Errorf("%d messages, not %d: %v", n, want, err)
		}
		if want == 0 {
			a.tellRestored(t.Context())
		}
	}
}

func TestANoteLiesInEveryPlaceButThisServer(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := &enginetest.Disks{Root: filepath.Join(dir, "disks")}
	if _, err := d.Add("usb"); err != nil {
		t.Fatal(err)
	}
	book, err := places.Open(places.Options{Keys: filepath.Join(dir, "keys"), Areas: filepath.Join(dir, "areas"), Disks: d})
	if err != nil {
		t.Fatal(err)
	}
	if len(notesIn(book)()) != 0 {
		t.Error("this server is a place of its own")
	}
	if _, err := book.Save(t.Context(), places.Place{Name: "USB", Kind: places.KindDisk, Disk: enginetest.DiskID("usb")}, nil); err != nil {
		t.Fatal(err)
	}
	const name = "popcan-main-0123456789abcdef0123456789abcdef"
	list := notesIn(book)()
	if len(list) != 1 || list[0].Apart {
		t.Fatalf("%+v", list)
	}
	if err := list[0].Write(t.Context(), name, []byte("x")); err != nil {
		t.Fatal(err)
	}
	if raw, err := list[0].Read(t.Context(), name); err != nil || string(raw) != "x" {
		t.Error(raw, err)
	}
}
