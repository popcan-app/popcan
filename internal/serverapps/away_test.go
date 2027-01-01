package serverapps_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

var awayCalls = []struct{ method, path, body string }{
	{http.MethodGet, "", ""},
	{http.MethodGet, "/aw_1", ""},
	{http.MethodPut, "/aw_1/keep", `{"days":0}`},
	{http.MethodPost, "/aw_1/bring", `{}`},
	{http.MethodDelete, "/aw_1", ""},
}

func (f *fakeService) LookAway(context.Context, string) (serverapps.ServerAppAwayLook, error) {
	return serverapps.ServerAppAwayLook{}, serverapps.ErrNotBuilt
}

func (f *fakeService) PutAway(context.Context, string, serverapps.ServerAppPutAway, serverapps.By) (serverapps.ServerJob, error) {
	return serverapps.ServerJob{}, serverapps.ErrNotBuilt
}

func (f *fakeService) Away(context.Context) ([]serverapps.ServerAppAway, error) {
	return nil, serverapps.ErrNotBuilt
}

func (f *fakeService) GetAway(context.Context, string) (serverapps.ServerAppAwayDetail, error) {
	return serverapps.ServerAppAwayDetail{}, serverapps.ErrNotBuilt
}

func (f *fakeService) KeepAway(_ context.Context, id string, _ int64, _ serverapps.By) (serverapps.ServerAppAway, error) {
	f.ids = append(f.ids, "keep "+id)
	return serverapps.ServerAppAway{}, serverapps.ErrNotBuilt
}

func (f *fakeService) BringAway(_ context.Context, id string, _ serverapps.ServerAppBringAway, _ serverapps.By) (serverapps.ServerJob, error) {
	f.ids = append(f.ids, "bring "+id)
	return serverapps.ServerJob{}, serverapps.ErrNotBuilt
}

func (f *fakeService) DeleteAway(context.Context, string, serverapps.By) error {
	return serverapps.ErrNotBuilt
}

func putAway(r *rig) serverapps.ServerJob {
	return did[serverapps.ServerJob](r.t)(r.m.PutAway(r.t.Context(), app, serverapps.ServerAppPutAway{}, owner))
}

func bringAway(r *rig) serverapps.ServerJob {
	return did[serverapps.ServerJob](r.t)(r.m.BringAway(r.t.Context(), r.aways()[0].ID, serverapps.ServerAppBringAway{}, owner))
}

var awayScenes = []scene{{serverapps.PutAway, func(r *rig) {
	r.installed(keeping("1"))
	r.box.Write(app, "mine")
}, putAway}}

func (r *rig) aways() []serverapps.ServerAppAway {
	r.t.Helper()
	return did[[]serverapps.ServerAppAway](r.t)(r.m.Away(r.t.Context()))
}

func (r *rig) awaySecrets() int {
	r.t.Helper()
	n := 0
	for _, a := range did[[]db.ServerAppsAway](r.t)(r.st.Q.ServerAppsAway(r.t.Context())) {
		if a.Way != "" {
			r.t.Fatalf("a job of an app that was put away is over: %+v", a)
		}
		n += len(did[[]db.ServerAppAwaySecret](r.t)(r.st.Q.ServerAppAwaySecrets(r.t.Context(), a.ID)))
	}
	return n
}

// laid installs the app with a person, an own file and data, and puts it away.
func laid(t *testing.T) *rig {
	t.Helper()
	r := started(t)
	awayScenes[0].set(r)
	if j := r.ended(putAway(r).ID); j.Status != serverapps.JobDone || j.Code != "" {
		t.Fatalf("%+v", j)
	}
	r.sound()
	return r
}

func (r *rig) isGone() {
	r.t.Helper()
	if row, err := r.st.Q.ServerAppGet(r.t.Context(), app); err == nil {
		r.t.Fatalf("the app is still there: %+v", row)
	}
	r.sound()
}

func TestAnAppIsPutAwayAndComesBackAsItWas(t *testing.T) {
	t.Parallel()
	r := started(t)
	ctx := t.Context()
	files := serverapps.ServerAppFiles{Compose: keeping("1"), Own: map[string]serverapps.OwnFile{"a.conf": {Own: compose.Own{Sum: strings.Repeat("a", 64), Size: 1}, Data: []byte("x")}}}
	c := did[serverapps.ServerAppCheck](t)(r.m.PutDraft(ctx, app, files, owner))
	if c.Plan == nil {
		t.Fatalf("%+v", c)
	}
	r.ended(did[serverapps.ServerAppApplied](t)(r.m.Apply(ctx, app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner)).Job.ID)
	r.box.Write(app, "mine")
	r.ended(order((*serverapps.Manager).Copy)(r).ID)
	r.box.Write(app, "newest")
	if err := r.st.Q.PersonCreate(ctx, db.PersonCreateParams{ID: "p1", Name: "Ann", WebauthnID: []byte("w")}); err != nil {
		t.Fatal(err)
	}
	if err := r.st.Q.PersonAppPut(ctx, db.PersonAppPutParams{Person: "p1", App: app}); err != nil {
		t.Fatal(err)
	}
	login := did[string](t)(r.stash.Put(ctx, "", secrets.Secret{Kind: secrets.KindPassword, Name: "Ann", Value: "hers", Private: true}))
	if err := r.st.Q.PersonLoginPut(ctx, db.PersonLoginPutParams{Person: "p1", App: app, Login: "ann", Secret: login}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.Q.DoorCookieAdd(ctx, db.DoorCookieAddParams{App: app, Name: "sid", Most: 9}); err != nil {
		t.Fatal(err)
	}
	was, key := r.row(), r.secret("KEY")

	look := did[serverapps.ServerAppAwayLook](t)(r.m.LookAway(ctx, app))
	if look.Problem != "" || look.Copies != 1 || look.Days != 0 || look.Broken || look.NoNew {
		t.Fatalf("%+v", look)
	}
	if j := r.ended(putAway(r).ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	r.isGone()
	all := r.aways()
	if len(all) != 1 || !all[0].Proved || all[0].Was != serverapps.Running || all[0].Until != 0 || all[0].Taken || all[0].App != app || all[0].Machine != "" {
		t.Fatalf("%+v", all)
	}
	d := did[serverapps.ServerAppAwayDetail](t)(r.m.GetAway(ctx, all[0].ID))
	if d.Missing || len(d.Copies) != 2 || len(d.Secrets) != 1 || !d.Secrets[0].Given {
		t.Fatalf("%+v", d)
	}
	if saves := r.copier.Saves(); !saves[len(saves)-1].Whole || saves[len(saves)-1].Mode != serverapps.CopyCold {
		t.Fatalf("%+v", saves)
	}
	if left := did[[]serverapps.ServerApp](t)(r.m.List(ctx)); len(left) != 0 {
		t.Fatalf("%+v", left)
	}

	if j := r.ended(bringAway(r).ID); j.Status != serverapps.JobDone || j.Code != "" {
		t.Fatalf("%+v", j)
	}
	r.sound()
	now := r.row()
	if r.box.Text(app) != "newest" || r.secret("KEY") != key || now.Plan != was.Plan || now.CreatedAt != was.CreatedAt || now.Port != was.Port || len(r.aways()) != 0 || len(r.copies()) != 2 {
		t.Fatalf("%q %+v %+v %+v", r.box.Text(app), now, r.aways(), r.copies())
	}
	if g := did[serverapps.ServerAppDetail](t)(r.m.Get(ctx, app)); g.Draft != nil || g.Files.Compose != keeping("1") {
		t.Fatalf("%+v", g)
	}
	f := did[serverapps.ServerAppFiles](t)(r.files.Get(ctx, app, ""))
	if string(f.Own["a.conf"].Data) != "x" {
		t.Fatalf("%+v", f)
	}
	p := did[db.PeopleLogin](t)(r.st.Q.PersonLoginGet(ctx, db.PersonLoginGetParams{Person: "p1", App: app}))
	may := did[[]string](t)(r.st.Q.PersonsOfApp(ctx, app))
	knows := did[[]string](t)(r.st.Q.DoorCookies(ctx, app))
	if p.Login != "ann" || p.Secret != login || !slices.Equal(may, []string{"p1"}) || !slices.Equal(knows, []string{"sid"}) {
		t.Fatalf("%+v %v %v", p, may, knows)
	}
}

func TestBringingAnAppBackOutlivesTheServerAtEveryStep(t *testing.T) {
	t.Parallel()
	for _, step := range serverapps.Steps[serverapps.Restore] {
		for _, when := range moments {
			t.Run(when+" "+string(step), func(t *testing.T) {
				t.Parallel()
				r := laid(t)
				j := r.cut(step, when, bringAway)
				if step == serverapps.StepCheck {
					r.isGone()
					if j.Status != serverapps.JobFailed || len(r.aways()) != 1 {
						t.Fatalf("%+v %+v", j, r.aways())
					}
					j = r.ended(bringAway(r).ID)
				}
				r.sound()
				if j.Status != serverapps.JobDone || r.box.Text(app) != "mine" || len(r.aways()) != 0 || r.secret("KEY") == "" {
					t.Fatalf("%+v %q %+v", j, r.box.Text(app), r.aways())
				}
			})
		}
	}
}

func TestAnAppThatDoesNotComeBackStaysPutAway(t *testing.T) {
	t.Parallel()
	for _, when := range append([]string{""}, moments...) {
		t.Run("cut "+when, func(t *testing.T) {
			t.Parallel()
			r := laid(t)
			was := did[[]db.ServerAppsAway](t)(r.st.Q.ServerAppsAway(t.Context()))[0]
			r.box.ill(was.Plan, run.ServiceState{State: run.Failing, Exit: 1})
			var j serverapps.ServerJob
			if when == "" {
				j = r.ended(bringAway(r).ID)
			} else {
				j = r.cut("back", when, bringAway)
			}
			r.isGone()
			now := did[[]db.ServerAppsAway](t)(r.st.Q.ServerAppsAway(t.Context()))[0]
			was.Job = j.ID
			if j.Status != serverapps.JobBack || j.Code != serverapps.CodeEnded || now != was || len(r.box.Beside()) != 0 {
				t.Fatalf("%+v\n%+v\n%+v", j, was, now)
			}
			r.box.well(was.Plan)
			if j := r.ended(bringAway(r).ID); j.Status != serverapps.JobDone || r.box.Text(app) != "mine" {
				t.Fatalf("%+v", j)
			}
			r.sound()
		})
	}
}

func TestTheOwnerStopsPuttingAnAppAwayUntilItIsGone(t *testing.T) {
	t.Parallel()
	for _, step := range serverapps.Steps[serverapps.PutAway] {
		t.Run(string(step), func(t *testing.T) {
			t.Parallel()
			r := started(t)
			awayScenes[0].set(r)
			r.server()
			var j serverapps.ServerJob
			var err error
			r.m.Hook(func(now serverapps.Step, when string) {
				if now == step && when == "before" {
					_, err = r.m.StopJob(context.Background(), j.ID)
				}
			})
			j = putAway(r)
			r.serve()
			j = r.ended(j.ID)
			if step == serverapps.StepRemove || step == serverapps.StepSweep {
				r.isGone()
				if !errors.Is(err, serverapps.ErrState) || j.Status != serverapps.JobDone {
					t.Fatalf("%v %+v", err, j)
				}
				return
			}
			r.sound()
			if err != nil || j.Status == serverapps.JobDone || j.Code != serverapps.CodeStopped || r.row().State != string(serverapps.Running) || r.box.Text(app) != "mine" || len(r.aways()) != 0 || len(r.box.Beside()) != 0 {
				t.Fatalf("%v %+v %+v", err, j, r.row())
			}
		})
	}
}

func TestAnAppStaysWhenItsLastCopyIsNotWhole(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		set  func(r *rig)
		code string
	}{
		"the copy fails":            {func(r *rig) { r.copier.FailCold(errors.New("torn")) }, serverapps.CodeCopy},
		"the disk gets full":        {func(r *rig) { r.copier.FailCold(run.ErrDisk) }, serverapps.CodeDisk},
		"no room for the copy":      {func(r *rig) { r.box.takes.Disk, r.copier.Room = 5<<30, 5<<30 }, serverapps.CodeDisk},
		"no room to prove it":       {func(r *rig) { r.box.takes.Disk, r.room.Disk = 5<<30, 4<<30 }, serverapps.CodeDisk},
		"it does not come back":     {func(r *rig) { r.copier.FailBring(errors.New("torn")) }, serverapps.CodeCopy},
		"its files cannot be moved": {func(r *rig) { r.copier.Fail(errors.New("off")) }, serverapps.CodeCopy},
	} {
		for _, stopped := range []bool{false, true} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				r := started(t)
				awayScenes[0].set(r)
				want := serverapps.Running
				if stopped {
					want = serverapps.Stopped
					r.ended(order((*serverapps.Manager).Stop)(r).ID)
				}
				x.set(r)
				j := r.ended(putAway(r).ID)
				r.sound()
				if j.Status == serverapps.JobDone || j.Code != x.code || r.row().State != string(want) || r.box.Text(app) != "mine" || len(r.aways()) != 0 || len(r.box.Beside()) != 0 || r.secret("KEY") == "" {
					t.Fatalf("%+v %+v %q", j, r.row(), r.box.Text(app))
				}
			})
		}
	}
}

func TestABrokenAppIsPutAwayOnlyAsItIs(t *testing.T) {
	t.Parallel()
	r := started(t)
	awayScenes[0].set(r)
	r.ended(order((*serverapps.Manager).Stop)(r).ID)
	if _, err := r.st.Q.ServerAppStateSet(t.Context(), db.ServerAppStateSetParams{State: string(serverapps.Stopped), Code: serverapps.CodeCopy, Now: 1, ID: app}); err != nil {
		t.Fatal(err)
	}
	if look := did[serverapps.ServerAppAwayLook](t)(r.m.LookAway(t.Context(), app)); !look.Broken {
		t.Fatalf("%+v", look)
	}
	if _, err := r.m.PutAway(t.Context(), app, serverapps.ServerAppPutAway{}, owner); !errors.Is(err, serverapps.ErrState) {
		t.Fatal(err)
	}
	forEver := int64(0)
	for fault, code := range map[error]string{run.ErrRefused: serverapps.CodeRefuses, run.ErrHost: serverapps.CodeHost} {
		r.copier.FailBring(fault)
		j := r.ended(did[serverapps.ServerJob](t)(r.m.PutAway(t.Context(), app, serverapps.ServerAppPutAway{AsIs: true, Days: &forEver}, owner)).ID)
		if j.Status == serverapps.JobDone || j.Code != code || len(r.aways()) != 0 {
			t.Fatalf("a fault of the machine passed for a torn copy: %+v", j)
		}
		if _, err := r.st.Q.ServerAppStateSet(t.Context(), db.ServerAppStateSetParams{State: string(serverapps.Stopped), Code: serverapps.CodeCopy, Now: 1, ID: app}); err != nil {
			t.Fatal(err)
		}
	}
	r.copier.FailBring(errors.New("torn"))
	j := r.ended(did[serverapps.ServerJob](t)(r.m.PutAway(t.Context(), app, serverapps.ServerAppPutAway{AsIs: true, Days: &forEver}, owner)).ID)
	r.isGone()
	a := r.aways()[0]
	if j.Status != serverapps.JobDone || a.Proved || a.Until != 0 || a.Days != 0 || a.Was != serverapps.Stopped || a.Code != serverapps.CodeCopy {
		t.Fatalf("%+v %+v", j, a)
	}
	if saves := r.copier.Saves(); saves[len(saves)-1].Whole {
		t.Fatal("files that cannot be read stop it")
	}
	r.copier.FailBring(nil)
	if j := r.ended(bringAway(r).ID); j.Status != serverapps.JobDone || r.row().State != string(serverapps.Stopped) || r.row().Code != "" {
		t.Fatalf("%+v %+v", j, r.row())
	}
	r.sound()
}

func TestAFailingAppIsPutAwayAndComesBackStopped(t *testing.T) {
	t.Parallel()
	r := started(t)
	awayScenes[0].set(r)
	r.ended(order((*serverapps.Manager).Copy)(r).ID)
	r.box.Write(app, "worse")
	if _, err := r.st.Q.ServerAppStateSet(t.Context(), db.ServerAppStateSetParams{State: string(serverapps.Failing), Code: serverapps.CodeEnded, Now: 1, ID: app}); err != nil {
		t.Fatal(err)
	}
	for _, earlier := range []bool{false, true} {
		r.server()
		r.serve()
		r.ended(putAway(r).ID)
		r.isGone()
		a := r.aways()[0]
		if a.Was != serverapps.Failing || a.Code != serverapps.CodeEnded {
			t.Fatalf("%+v", a)
		}
		in, want, text := serverapps.ServerAppBringAway{}, serverapps.Stopped, "worse"
		if earlier {
			all := did[serverapps.ServerAppAwayDetail](t)(r.m.GetAway(t.Context(), a.ID)).Copies
			in.Copy, want, text = all[len(all)-1].ID, serverapps.Running, "mine"
		}
		r.ended(did[serverapps.ServerJob](t)(r.m.BringAway(t.Context(), a.ID, in, owner)).ID)
		r.sound()
		if r.row().State != string(want) || r.box.Text(app) != text {
			t.Fatalf("%+v %q", r.row(), r.box.Text(app))
		}
		if _, err := r.st.Q.ServerAppStateSet(t.Context(), db.ServerAppStateSetParams{State: string(serverapps.Failing), Code: serverapps.CodeEnded, Now: 1, ID: app}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNothingIsPutAwayWithoutAPlaceForItsCopy(t *testing.T) {
	t.Parallel()
	r := started(t)
	awayScenes[0].set(r)
	r.copier.Trouble("off")
	if look := did[serverapps.ServerAppAwayLook](t)(r.m.LookAway(t.Context(), app)); look.Problem != "off" {
		t.Fatalf("%+v", look)
	}
	if _, err := r.m.PutAway(t.Context(), app, serverapps.ServerAppPutAway{}, owner); !errors.Is(err, serverapps.ErrNoPlace) {
		t.Fatal(err)
	}
	r.sound()
	u := uncopied(t)
	u.installed(version("1"))
	if _, err := u.m.PutAway(t.Context(), app, serverapps.ServerAppPutAway{}, owner); !errors.Is(err, serverapps.ErrNotBuilt) {
		t.Fatal(err)
	}
}

func TestOnlyTheOwnerPutsAnAppAway(t *testing.T) {
	t.Parallel()
	r := laid(t)
	id := r.aways()[0].ID
	_, put := r.m.PutAway(t.Context(), app, serverapps.ServerAppPutAway{}, agent)
	_, brings := r.m.BringAway(t.Context(), id, serverapps.ServerAppBringAway{}, agent)
	_, keeps := r.m.KeepAway(t.Context(), id, 0, agent)
	for _, err := range []error{put, brings, keeps, r.m.DeleteAway(t.Context(), id, agent)} {
		if !errors.Is(err, serverapps.ErrYes) {
			t.Error(err)
		}
	}
	for _, days := range []int64{-1, serverapps.MaxAwayDays + 1} {
		if _, err := r.m.KeepAway(t.Context(), id, days, owner); !errors.Is(err, serverapps.ErrInvalid) {
			t.Error(err)
		}
	}
}

func TestTheSameAppIsInstalledBesideOneThatWasPutAway(t *testing.T) {
	t.Parallel()
	r := laid(t)
	r.installed(keeping("1"))
	r.sound()
	first := r.aways()[0]
	if r.box.Text(app) == "mine" || !first.Taken || len(r.copies()) != 0 {
		t.Fatalf("%q %+v %+v", r.box.Text(app), first, r.copies())
	}
	key := r.secret("KEY")
	if _, err := r.m.BringAway(t.Context(), first.ID, serverapps.ServerAppBringAway{}, owner); !errors.Is(err, serverapps.ErrThere) {
		t.Fatal(err)
	}
	r.box.Write(app, "second")
	r.ended(putAway(r).ID)
	r.isGone()
	all := r.aways()
	if len(all) != 2 || all[0].Taken || all[1].Taken {
		t.Fatalf("%+v", all)
	}
	r.ended(did[serverapps.ServerJob](t)(r.m.BringAway(t.Context(), first.ID, serverapps.ServerAppBringAway{}, owner)).ID)
	if r.box.Text(app) != "mine" || r.secret("KEY") == key {
		t.Fatalf("%q", r.box.Text(app))
	}
	other := r.aways()[0]
	if err := r.m.DeleteAway(t.Context(), other.ID, owner); err != nil {
		t.Fatal(err)
	}
	if r.box.Text(app) != "mine" || r.secret("KEY") == "" || len(r.copies()) != 1 || len(r.aways()) != 0 || r.stash.Len() != 1 {
		t.Fatalf("%+v %d", r.copies(), r.stash.Len())
	}
	r.sound()
}

func TestAnAppIsDeletedForGood(t *testing.T) {
	t.Parallel()
	r := laid(t)
	id := r.aways()[0].ID
	if err := r.m.DeleteAway(t.Context(), id, owner); err != nil {
		t.Fatal(err)
	}
	if left := did[serverapps.ServerAppCopies](t)(r.copier.List(t.Context(), spec.AwayOf(id))).Copies; len(left) != 0 || len(r.aways()) != 0 || r.stash.Len() != 0 {
		t.Fatalf("%+v %+v", left, r.aways())
	}
	if err := r.m.DeleteAway(t.Context(), id, owner); !errors.Is(err, serverapps.ErrNotFound) {
		t.Fatal(err)
	}
	r.sound()
}

func TestADeletionThatIsCutGoesOnAndIsNotTakenBack(t *testing.T) {
	t.Parallel()
	r := laid(t)
	a := r.aways()[0]
	r.copier.FailForget(errors.New("the place is away"))
	if err := r.m.DeleteAway(t.Context(), a.ID, owner); err == nil {
		t.Fatal("it is deleted without its copies")
	}
	if now := r.aways(); len(now) != 1 || !now[0].Going {
		t.Fatalf("%+v", now)
	}
	if _, err := r.m.KeepAway(t.Context(), a.ID, 0, owner); !errors.Is(err, serverapps.ErrState) {
		t.Fatal(err)
	}
	if _, err := r.m.BringAway(t.Context(), a.ID, serverapps.ServerAppBringAway{}, owner); !errors.Is(err, serverapps.ErrBusy) {
		t.Fatal(err)
	}
	r.copier.FailForget(nil)
	r.advance(time.Hour)
	r.m.CleanUp(t.Context())
	if len(r.aways()) != 0 {
		t.Fatalf("%+v", r.aways())
	}
}

func TestWhatWasPutAwayGoesWhenItsTimeIsOver(t *testing.T) {
	t.Parallel()
	r := laid(t)
	id := r.aways()[0].ID
	did[serverapps.ServerAppAway](t)(r.m.KeepAway(t.Context(), id, 0, owner))
	r.advance(4000 * 24 * time.Hour)
	r.m.CleanUp(t.Context())
	if len(r.aways()) != 1 || len(r.notices()) != 0 {
		t.Fatalf("%+v %+v", r.aways(), r.notices())
	}
	did[serverapps.ServerAppAway](t)(r.m.KeepAway(t.Context(), id, 30, owner))
	for _, x := range []struct {
		days, left, told int
	}{{22, 1, 0}, {2, 1, 1}, {1, 1, 1}, {6, 0, 1}} {
		r.advance(time.Duration(x.days) * 24 * time.Hour)
		r.m.CleanUp(t.Context())
		if len(r.aways()) != x.left || len(r.notices()) != x.told {
			t.Fatalf("%+v: %+v %+v", x, r.aways(), r.notices())
		}
	}
	if n := r.notices()[0]; n.Kind != serverapps.NoticeAwayEnds || n.App != app || n.Until == 0 {
		t.Fatalf("%+v", n)
	}
	r.sound()
}

func TestNothingThatWasPutAwayGoesBeforeTheOwnerHeardOfIt(t *testing.T) {
	t.Parallel()
	r := laid(t)
	did[serverapps.ServerAppAway](t)(r.m.KeepAway(t.Context(), r.aways()[0].ID, 90, owner))
	r.advance(4000 * 24 * time.Hour)
	r.m.CleanUp(t.Context())
	if all, n := r.aways(), r.notices(); len(all) != 1 || len(n) != 1 || n[0].Until != all[0].Until || all[0].Until != r.clock().Add(7*24*time.Hour).Unix() {
		t.Fatalf("%+v %+v", r.aways(), r.notices())
	}
	r.advance(6 * 24 * time.Hour)
	r.m.CleanUp(t.Context())
	if len(r.aways()) != 1 {
		t.Fatal("it went before the day the notice names")
	}
	r.advance(25 * time.Hour)
	r.m.CleanUp(t.Context())
	if len(r.aways()) != 0 || len(r.notices()) != 1 {
		t.Fatalf("%+v %+v", r.aways(), r.notices())
	}
}

func TestDataThatIsThereAgainIsNotLostToAnEarlierCopy(t *testing.T) {
	t.Parallel()
	for _, step := range []serverapps.Step{serverapps.StepCheck, serverapps.StepSwitch} {
		r, far := withAttic(t)
		if _, err := r.put(app, keeping("1"), attic); err != nil {
			t.Fatal(err)
		}
		r.box.ShareBackups(far.Fake)
		far.Write(app, "then")
		r.ended(order((*serverapps.Manager).Copy)(r).ID)
		far.Write(app, "newest")
		r.server()
		hidden := far.Hide(app)
		r.m.Hook(func(now serverapps.Step, when string) {
			if now == step && when == "before" {
				hidden()
			}
		})
		j := putAway(r)
		r.serve()
		if j = r.ended(j.ID); j.Status == serverapps.JobDone || len(r.aways()) != 0 || far.Text(app) != "newest" {
			t.Fatalf("%s: %+v %+v %q", step, j, r.aways(), far.Text(app))
		}
	}
}

func TestAPasswordThatIsGoneIsGivenAgainToBringAnAppBack(t *testing.T) {
	t.Parallel()
	r := laid(t)
	a := r.aways()[0]
	held := did[[]db.ServerAppAwaySecret](t)(r.st.Q.ServerAppAwaySecrets(t.Context(), a.ID))
	bring := func(given map[string]string) error {
		j, err := r.m.BringAway(t.Context(), a.ID, serverapps.ServerAppBringAway{Secrets: given}, owner)
		if err == nil {
			r.ended(j.ID)
		}
		return err
	}
	if err := bring(map[string]string{"KEY": "other"}); !errors.Is(err, serverapps.ErrInvalid) {
		t.Fatal(err)
	}
	if err := r.stash.Delete(t.Context(), held[0].Secret); err != nil {
		t.Fatal(err)
	}
	if d := did[serverapps.ServerAppAwayDetail](t)(r.m.GetAway(t.Context(), a.ID)); !d.Secrets[0].Gone || d.Secrets[0].Given {
		t.Fatalf("%+v", d.Secrets)
	}
	if err := bring(nil); !errors.Is(err, serverapps.ErrValue) {
		t.Fatal(err)
	}
	if err := bring(map[string]string{"KEY": "again"}); err != nil || r.secret("KEY") != "again" {
		t.Fatal(err)
	}
	r.sound()
}

func TestAnAppOfAJoinedServerIsPutAwayAndComesBack(t *testing.T) {
	t.Parallel()
	for _, lost := range []bool{false, true} {
		r, far := withAttic(t)
		if _, err := r.put(app, keeping("1"), attic); err != nil {
			t.Fatal(err)
		}
		r.box.ShareBackups(far.Fake)
		far.Write(app, "mine")
		j := r.ended(putAway(r).ID)
		if j.Status != serverapps.JobDone || far.HasData(app) || r.aways()[0].Machine != attic {
			t.Fatalf("%+v %+v", j, r.aways())
		}
		if uses := did[[]machines.Use](t)(r.m.Uses(t.Context(), attic)); len(uses) != 0 {
			t.Fatalf("%+v", uses)
		}
		to, box := attic, far
		if lost {
			r.gone(attic)
			to, box = "", r.box
		}
		j = r.ended(bringAway(r).ID)
		r.sound()
		if j.Status != serverapps.JobDone || r.row().Machine != to || box.Text(app) != "mine" {
			t.Fatalf("%+v %+v %q", j, r.row(), box.Text(app))
		}
	}
}

func TestAMachineIsInUseUntilTheFoldersOfAnAppAreGone(t *testing.T) {
	t.Parallel()
	r, far := withAttic(t)
	if _, err := r.put(app, keeping("1"), attic); err != nil {
		t.Fatal(err)
	}
	r.server()
	r.m.Hook(func(step serverapps.Step, when string) {
		if step != serverapps.StepRemove || when != "before" {
			return
		}
		far.Away(true)
		if uses := did[[]machines.Use](t)(r.m.Uses(t.Context(), attic)); len(uses) != 1 || uses[0].ID != app {
			t.Errorf("%+v", uses)
		}
		if _, err := r.m.PutDraft(context.Background(), app, serverapps.ServerAppFiles{Compose: version("1")}, owner); !errors.Is(err, serverapps.ErrBusy) {
			t.Error("another app of this name begins too early:", err)
		}
		if a := r.aways(); len(a) != 1 || a[0].Way != "out" || a[0].Job == nil {
			t.Errorf("%+v", a)
		}
	})
	begun := r.clock()
	r.m.Wait(func(ctx context.Context, d time.Duration) error {
		r.advance(d)
		if r.clock().Sub(begun) > 3*time.Hour {
			far.Away(false)
		}
		return ctx.Err()
	})
	j := putAway(r)
	r.serve()
	if j = r.ended(j.ID); j.Status != serverapps.JobDone || far.HasData(app) {
		t.Fatalf("%+v", j)
	}
}

func TestAnAppOfALostServerIsPutAwayWithTheCopyThereIs(t *testing.T) {
	t.Parallel()
	r, far := withAttic(t)
	if _, err := r.put(app, keeping("1"), attic); err != nil {
		t.Fatal(err)
	}
	r.box.ShareBackups(far.Fake)
	far.Write(app, "then")
	r.ended(order((*serverapps.Manager).Copy)(r).ID)
	r.gone(attic)
	if look := did[serverapps.ServerAppAwayLook](t)(r.m.LookAway(t.Context(), app)); !look.NoNew || look.Problem != "" {
		t.Fatalf("%+v", look)
	}
	made := r.copies()[0].ID
	j := r.ended(putAway(r).ID)
	if a := r.aways(); j.Status != serverapps.JobDone || len(a) != 1 || a[0].Copy != made || a[0].Proved {
		t.Fatalf("%+v %+v", j, a)
	}
	r.ended(bringAway(r).ID)
	r.sound()
	if r.box.Text(app) != "then" || r.row().Machine != "" {
		t.Fatalf("%q %+v", r.box.Text(app), r.row())
	}
}

func TestAnAppWithNeitherDataNorACopyIsNotPutAway(t *testing.T) {
	t.Parallel()
	r, _ := withAttic(t)
	if _, err := r.put(app, keeping("1"), attic); err != nil {
		t.Fatal(err)
	}
	r.gone(attic)
	if look := did[serverapps.ServerAppAwayLook](t)(r.m.LookAway(t.Context(), app)); look.Problem != "no-data" {
		t.Fatalf("%+v", look)
	}
	if _, err := r.m.PutAway(t.Context(), app, serverapps.ServerAppPutAway{}, owner); !errors.Is(err, serverapps.ErrNoData) {
		t.Fatal(err)
	}
}

func TestAnAppComesBackWithTheVersionOfItsCopyAfterAnUpdate(t *testing.T) {
	t.Parallel()
	r := started(t)
	restores(r)
	first := byHand(r.copies())
	r.ended(putAway(r).ID)
	r.isGone()
	a := r.aways()[0]
	r.ended(did[serverapps.ServerJob](t)(r.m.BringAway(t.Context(), a.ID, serverapps.ServerAppBringAway{Copy: first.ID}, owner)).ID)
	r.sound()
	if d := did[serverapps.ServerAppDetail](t)(r.m.Get(t.Context(), app)); r.box.Text(app) != "then" || r.row().Plan != first.Plan || d.Draft != nil || d.Files.Compose != keeping("1") {
		t.Fatalf("%q %+v %+v", r.box.Text(app), r.row(), d.Draft)
	}
	if j := r.ended(r.apply(keeping("2")).ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
}

// A copy of the database that was made while a job ran has the job no more once it is put back.
func TestAnAppWhoseJobIsForgottenIsPutAwayAgain(t *testing.T) {
	t.Parallel()
	for _, way := range []string{"out", "back"} {
		r := laid(t)
		a := did[[]db.ServerAppsAway](t)(r.st.Q.ServerAppsAway(t.Context()))[0]
		if way == "back" {
			r.server()
			bringAway(r)
			if _, err := r.st.DB.ExecContext(t.Context(), "DELETE FROM server_jobs"); err != nil {
				t.Fatal(err)
			}
		} else if _, err := r.st.Q.ServerAppAwayWay(t.Context(), db.ServerAppAwayWayParams{Way: way, Job: "sjob_gone", ID: a.ID}); err != nil {
			t.Fatal(err)
		}
		r.m.CleanUp(t.Context())
		r.isGone()
		if now := did[[]db.ServerAppsAway](t)(r.st.Q.ServerAppsAway(t.Context())); len(now) != 1 || now[0] != a {
			t.Fatalf("%+v %+v", a, now)
		}
	}
}

func TestAnAppComesBackToAShelfWithANewerFile(t *testing.T) {
	t.Parallel()
	one, two := pinned("1", "1", ""), pinned("2", "2", "")
	r := withPack(t, checkedApp(one, nil), serverapps.ServerAppFiles{Compose: one}, checkedApp(one, nil))
	r.ended(putAway(r).ID)
	r.isGone()
	r.packs = checkedApp(two, nil, one)
	r.server()
	r.serve()
	if j := r.ended(bringAway(r).ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	r.sound()
	if d := r.get(); d.Files.Compose != one || d.Checked != serverapps.CheckedAsIs || d.Draft != nil {
		t.Fatalf("%+v", d)
	}
	did[serverapps.ServerAppVersions](t)(r.m.LookForVersions(t.Context(), app, owner))
	if !r.get().Newer {
		t.Fatal("the newer file is not offered")
	}
	r.done(r.update(), nil)
	if d := r.get(); d.Files.Compose != two {
		t.Fatalf("%+v", d)
	}
}
