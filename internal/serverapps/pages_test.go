package serverapps_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/store/db"
)

func (r *rig) pagePorts() map[string]int64 {
	r.t.Helper()
	out := map[string]int64{}
	for _, x := range did[[]db.ServerAppPagePort](r.t)(r.st.Q.PagePorts(r.t.Context())) {
		out[x.App+"/"+x.Service] = x.Port
	}
	return out
}

func (r *rig) parts(on map[string]bool) {
	r.t.Helper()
	c := did[serverapps.ServerAppCheck](r.t)(r.m.PutDraft(r.t.Context(), app, serverapps.ServerAppFiles{Compose: several, Answers: map[string]string{"TOWN": "x"}, Wish: on}, owner))
	if c.Plan == nil {
		r.t.Fatalf("%+v", c)
	}
	r.done(*did[serverapps.ServerAppApplied](r.t)(r.m.Apply(r.t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner)).Job, nil)
}

func (r *rig) hasPorts(when string, main int64, want map[string]int64) {
	r.t.Helper()
	if got := r.pagePorts(); r.rowOf(app).Port != main || !maps.Equal(got, want) {
		r.t.Errorf("%s: %d %v, want %d %v", when, r.rowOf(app).Port, got, main, want)
	}
}

func TestEachPageOfAnAppHasAPortOfItsOwn(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.parts(map[string]bool{"feeds": true, "mail": false})
	r.hasPorts("one more page", 8100, map[string]int64{"notes/feeds": 8101})
	if !r.get().NoAccounts {
		t.Error("nobody hears that it has no accounts")
	}
	r.install("wiki")
	if got := r.rowOf("wiki").Port; got != 8102 {
		t.Error("an app got the port of a page", got)
	}
	r.parts(map[string]bool{"feeds": true, "mail": true})
	r.hasPorts("a part is switched on", 8100, map[string]int64{"notes/feeds": 8101, "notes/mail": 8103})
	r.parts(map[string]bool{"feeds": false, "mail": false})
	r.hasPorts("the parts are off", 8100, map[string]int64{"notes/feeds": 8101, "notes/mail": 8103})
	r.parts(map[string]bool{"feeds": true, "mail": true})
	r.hasPorts("and on again", 8100, map[string]int64{"notes/feeds": 8101, "notes/mail": 8103})

	if j := r.ended(putAway(r).ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	if got := r.pagePorts(); len(got) != 0 {
		t.Error("an app that is gone holds ports", got)
	}
	r.install("later")
	if got := r.rowOf("later").Port; got != 8100 {
		t.Error(got)
	}
	if j := r.ended(bringAway(r).ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	r.hasPorts("it came back", 8104, map[string]int64{"notes/feeds": 8101, "notes/mail": 8103})
	r.done(r.m.Remove(t.Context(), app, true, owner))
	if got := r.pagePorts(); len(got) != 0 {
		t.Error("a removed app holds ports", got)
	}
}

func TestAPageThatIsOffComesBackWithAnotherPort(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.parts(map[string]bool{"feeds": true, "mail": true})
	r.parts(map[string]bool{"feeds": true, "mail": false})
	r.hasPorts("before", 8100, map[string]int64{"notes/feeds": 8101, "notes/mail": 8102})
	if j := r.ended(putAway(r).ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	r.install("wiki")
	if err := r.st.Q.PagePortPut(t.Context(), db.PagePortPutParams{App: "wiki", Service: "x", Port: 8102}); err != nil {
		t.Fatal(err)
	}
	if j := r.ended(bringAway(r).ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	r.hasPorts("it came back", 8103, map[string]int64{"notes/feeds": 8101, "notes/mail": 8104, "wiki/x": 8102})
}

func TestAPageWithoutAPortLeftGetsNone(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.install("full")
	for port := int64(8101); port <= 8162; port++ {
		if err := r.st.Q.PagePortPut(t.Context(), db.PagePortPutParams{App: "full", Service: fmt.Sprintf("s%d", port), Port: port}); err != nil {
			t.Fatal(err)
		}
	}
	r.parts(map[string]bool{"feeds": true, "mail": false})
	if got := r.pagePorts(); r.rowOf(app).Port != 8163 || got["notes/feeds"] != 0 || len(got) != 62 {
		t.Error(r.rowOf(app).Port, got)
	}
}

func TestTheListSaysWhichPageIsDown(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.parts(map[string]bool{"feeds": true, "mail": false})
	pages := func() map[string]bool {
		out := map[string]bool{}
		for _, p := range did[[]serverapps.ServerApp](t)(r.m.List(t.Context()))[0].Pages {
			out[p.Service] = p.Up
		}
		return out
	}
	r.until("both are well", func() bool {
		r.m.Look(t.Context())
		return maps.Equal(pages(), map[string]bool{"feeds": true, "web": true})
	})
	r.box.mu.Lock()
	r.box.says = func(a *run.AppState) {
		a.State = run.Failing
		for i := range a.Services {
			if a.Services[i].Service == "feeds" {
				a.Services[i].State = run.Failing
			}
		}
	}
	r.box.mu.Unlock()
	r.until("only one is down", func() bool {
		r.m.Look(t.Context())
		return maps.Equal(pages(), map[string]bool{"feeds": false, "web": true})
	})
	r.until("the owner hears which one", func() bool {
		r.advance(11 * time.Minute)
		r.m.Look(t.Context())
		told := r.troubles()
		return len(told) == 1 && told[0].Code == serverapps.CodeUnhealthy && slices.Equal(told[0].Pages, []string{"Feeds"})
	})
	r.box.mu.Lock()
	r.box.says = nil
	r.box.mu.Unlock()
	r.parts(map[string]bool{"feeds": false, "mail": false})
	r.until("only the main page is left", func() bool {
		r.m.Look(t.Context())
		return len(pages()) == 0
	})
	r.parts(map[string]bool{"feeds": true, "mail": true})
	if got := pages(); !got["feeds"] {
		t.Error("a page that has just begun is said to be down", got)
	}
}

func TestTheFirstStepsAreClosedOnce(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(pinned("1", "1", ""))
	if r.get().StepsSeen {
		t.Error("nobody closed them")
	}
	if d := did[serverapps.ServerAppDetail](t)(r.m.SeeSteps(t.Context(), app)); !d.StepsSeen {
		t.Error("they were closed")
	}
	_, err := r.m.SeeSteps(t.Context(), "nobody")
	want(t, err, serverapps.ErrNotFound)
	r.ended(putAway(r).ID)
	r.ended(bringAway(r).ID)
	if !r.get().StepsSeen {
		t.Error("they come again after the app was away")
	}
}

func TestACopyAndTheWayBackSayWhatTheySwitch(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(twoParts)
	r.ended(order((*serverapps.Manager).Copy)(r).ID)
	if c := r.copies()[0]; c.Switches != nil {
		t.Errorf("%+v", c)
	}
	r.ended(r.switched(map[string]bool{"faces": false, "words": true}).ID)
	then := []serverapps.ServerAppSwitch{{ID: "faces", Name: "faces", Use: true}, {ID: "words", Name: "words"}}
	same(t, r.copies()[0].Switches, then)
	if _, err := r.st.DB.ExecContext(t.Context(), "DELETE FROM server_app_plans WHERE hash = ?", r.copies()[0].Plan); err != nil {
		t.Fatal(err)
	}
	same(t, r.copies()[0].Switches, then)
	was := r.copies()[0]
	// Its data comes back, but the plan of now stays.
	did[serverapps.ServerAppCopy](t)(r.copier.Save(t.Context(), r.box, serverapps.CopyOrder{App: app, Placement: r.row().Placement, Plan: strings.Repeat("0", 64), Tree: was.Tree, ID: "bk_other"}, nil))
	if c := r.copies()[0]; c.ID != "bk_other" || c.Switches != nil {
		t.Errorf("%+v", c)
	}

	f := r.get().Files
	f.Compose = strings.Replace(f.Compose, "example.org/notes:1"+sum("1"), "example.org/notes:2"+sum("2"), 1)
	f.Wish = map[string]bool{"words": false}
	c := r.keeps(f, owner)
	r.ended(did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner)).Job.ID)
	b := r.get().Back
	if b == nil {
		t.Fatal("there is no way back")
	}
	same(t, b.Switches, []serverapps.ServerAppSwitch{{ID: "words", Name: "words", Use: true}})
}
