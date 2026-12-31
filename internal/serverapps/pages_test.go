package serverapps_test

import (
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/store/db"
)

func (r *rig) pagePorts() map[string]int64 {
	r.t.Helper()
	out := map[string]int64{"": r.row().Port}
	for _, x := range did[[]db.ServerAppPagePort](r.t)(r.st.Q.ServerAppPagePortsOf(r.t.Context(), app)) {
		out[x.Service] = x.Port
	}
	return out
}

func TestEveryPageHasAPortOfItsOwnAndKeepsIt(t *testing.T) {
	t.Parallel()
	r := started(t)
	first := int64(config.FirstAppPort)
	// Its first settings would be made at a time of their own.
	file, _, _ := strings.Cut(bareApp, "x-popcan-pack:")
	r.keeps(serverapps.ServerAppFiles{Compose: file, Wish: map[string]bool{"feeds": true}}, owner)
	d := r.get()
	r.ended(did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{
		Plan: d.Draft.Hash, Yes: true, Secrets: map[string]string{"web_key": "a", "feeds_key": "b"},
	}, owner)).Job.ID)
	ports := map[string]int64{"": first, "feeds": first + 1}
	same(t, r.pagePorts(), ports)
	if !r.get().NoAccounts {
		t.Error("nobody hears that it has no accounts")
	}
	r.ended(r.switched(map[string]bool{"feeds": false}).ID)
	same(t, r.pagePorts(), ports)
	r.install("other")
	if got := r.rowOf("other").Port; got != first+2 {
		t.Error("another app got the port of a page that is off", got)
	}
	r.ended(r.switched(map[string]bool{"feeds": true}).ID)
	same(t, r.pagePorts(), ports)

	if j := r.ended(putAway(r).ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	r.install("later")
	if got := r.rowOf("later").Port; got != first {
		t.Error("the ports of an app that is away stay taken", got)
	}
	if j := r.ended(bringAway(r).ID); j.Status != serverapps.JobDone {
		t.Fatalf("%+v", j)
	}
	same(t, r.pagePorts(), map[string]int64{"": first + 3, "feeds": first + 1})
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
