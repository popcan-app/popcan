package serverapps_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
)

const bigger = `{"services":{"web":{"deploy":{"resources":{"limits":{"memory":"512M"}}}}}}`

// others is a source whose packs are not those of the binary.
type others struct {
	serverapps.Packs
	change func(p *serverapps.PackApp)
}

func (o others) Apps(ctx context.Context) []serverapps.PackApp {
	all := slices.Clone(o.Packs.Apps(ctx))
	for i := range all {
		o.change(&all[i])
	}
	return all
}

func (r *rig) from(change func(p *serverapps.PackApp)) {
	r.t.Helper()
	r.packs, r.source = nil, others{r.source, change}
	r.server()
	r.serve()
}

func (r *rig) atNight() {
	r.t.Helper()
	did[serverapps.ServerAppVersions](r.t)(r.m.UpdateAlone(r.t.Context(), app, true, owner))
	at := r.clock().UTC()
	r.advance(time.Date(at.Year(), at.Month(), at.Day()+1, 3, 30, 0, 0, time.UTC).Sub(at))
	r.m.Browse(r.t.Context())
	r.ended(r.job().ID)
}

func TestAPackKnowsWhichVersionRuns(t *testing.T) {
	t.Parallel()
	one, two := pinned("1", "1", ""), pinned("2", "2", "")
	first := checkedApp(one, nil)
	r := withPack(t, first, serverapps.ServerAppFiles{Compose: one}, checkedApp(two, nil, one))
	base := func(want string) {
		t.Helper()
		if got, ok := r.source.Base(t.Context(), app); got.Compose != want || ok != (want != "") {
			t.Errorf("the base is %q", got)
		}
	}
	base(one)
	r.done(r.update(), nil)
	base(two)
	if d := r.get(); d.Checked != serverapps.CheckedAsIs || d.Newer {
		t.Errorf("%+v", d)
	}
	r.done(r.m.GoBack(t.Context(), app, owner))
	base(one)
	if d := r.get(); d.Checked != serverapps.CheckedAsIs || !d.Newer || d.Files.Compose != one {
		t.Errorf("after going back: %+v", d)
	}
	r.done(r.m.Remove(t.Context(), app, true, owner))
	base("")
	r.installed(two + "# mine\n")
	if d := r.get(); d.Checked != "" || d.Newer {
		t.Errorf("a file of the owner with the name of a pack: %+v", d)
	}
}

func TestWhatTheOwnerChangedInTheFileStaysOrIsAConflict(t *testing.T) {
	t.Parallel()
	one, two := pinned("1", "1", ""), pinned("2", "2", "")
	mine := strings.Replace(one, "256M", "300M", 1)
	r := withPack(t, checkedApp(one, nil), serverapps.ServerAppFiles{Compose: one}, checkedApp(one, nil))
	r.installed(mine)
	if d, v := r.get(), r.versions(); d.Checked != serverapps.CheckedChanged || d.Newer || v.Plan != nil || v.Misfit != "" {
		t.Errorf("%q %+v", d.Checked, v)
	}
	r.packs = checkedApp(two, nil, one)
	r.server()
	r.serve()
	if d, v := r.get(), r.versions(); d.Checked != serverapps.CheckedChanged || v.Plan != nil || v.Misfit != serverapps.MisfitFile || v.Versions[0].Tag != "" {
		t.Errorf("both changed the file: %q %+v", d.Checked, v)
	}
	r.atNight()
	if r.job().Kind == serverapps.Update {
		t.Error("a conflict was updated at night")
	}
	r.installed(two)
	if d := r.get(); d.Checked != serverapps.CheckedAsIs || d.Newer {
		t.Errorf("the owner took the new file: %+v", d)
	}
}

func TestChangesThatDoNotFitCanBeTakenAway(t *testing.T) {
	t.Parallel()
	one := pinned("1", "1", "")
	two := strings.NewReplacer("  web:\n", "  page:\n", "service: web", "service: page").Replace(pinned("2", "2", ""))
	changes := `{"services":{"web":{"environment":{"MORE":"1"}}}}`
	r := withPack(t, checkedApp(one, nil), serverapps.ServerAppFiles{Compose: one, Override: changes}, checkedApp(two, nil, one))
	v := r.versions()
	if v.Misfit != serverapps.MisfitChanges || v.Plan == nil || !r.get().Newer {
		t.Fatalf("%+v", v)
	}
	r.atNight()
	if r.job().Kind == serverapps.Update {
		t.Fatal("what the owner changed was taken away at night")
	}
	r.done(r.m.Update(t.Context(), app, serverapps.ServerAppUpdate{Plan: v.Plan.Hash, Yes: true}, owner))
	if d := r.get(); d.Files.Override != "" || d.Files.Compose != two || d.Checked != serverapps.CheckedAsIs {
		t.Errorf("%+v", d.Files)
	}
}

func TestAQuestionOfTheNewFileWaitsForTheOwner(t *testing.T) {
	t.Parallel()
	one := pinned("1", "1", "")
	two := strings.Replace(pinned("2", "2", ""), "KEY: $KEY", "KEY: $KEY\n      TOWN: $TOWN", 1)
	r := withPack(t, checkedApp(one, nil), serverapps.ServerAppFiles{Compose: one}, checkedApp(two, nil, one))
	if v := r.versions(); v.Misfit != serverapps.MisfitAnswers || v.Plan != nil {
		t.Errorf("%+v", v)
	}
}

func TestOnlyASettledVersionOfCommunityComesAtNight(t *testing.T) {
	t.Parallel()
	one, two := pinned("1", "1", ""), pinned("2", "2", "")
	elsewhere := strings.Replace(two, "example.org/", "example.com/", 1)
	ago := func(r *rig, d time.Duration) int64 { return r.clock().Add(-d).Unix() }
	for name, x := range map[string]struct {
		next    string
		change  func(r *rig, p *serverapps.PackApp)
		updates bool
	}{
		"known for four days":    {two, func(r *rig, p *serverapps.PackApp) { p.SeenAt = ago(r, 96*time.Hour) }, true},
		"known for a day":        {two, func(r *rig, p *serverapps.PackApp) { p.SeenAt = ago(r, 24*time.Hour) }, false},
		"of another source":      {two, func(_ *rig, p *serverapps.PackApp) { p.Trusted = false }, false},
		"it changes code, too":   {two, func(_ *rig, p *serverapps.PackApp) { p.More = true }, false},
		"an image of elsewhere":  {elsewhere, func(*rig, *serverapps.PackApp) {}, false},
		"nothing speaks against": {two, func(*rig, *serverapps.PackApp) {}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := withPack(t, checkedApp(one, nil), serverapps.ServerAppFiles{Compose: one, Override: bigger}, checkedApp(x.next, nil, one))
			at := &serverapps.PackApp{}
			x.change(r, at)
			r.from(func(p *serverapps.PackApp) { x.change(r, p) })
			if v := r.versions(); v.Plan == nil {
				t.Fatalf("it is not offered: %+v", v)
			}
			r.atNight()
			if got := r.job().Kind == serverapps.Update; got != x.updates {
				t.Errorf("updated: %v", got)
			}
		})
	}
}

func TestAPackNobodyCheckedHasNoMark(t *testing.T) {
	t.Parallel()
	one := pinned("1", "1", "")
	r := withPack(t, checkedApp(one, nil), serverapps.ServerAppFiles{Compose: one}, checkedApp(one, nil))
	r.from(func(p *serverapps.PackApp) { p.Trusted = false })
	offer := did[serverapps.ServerAppOffered](t)(r.m.Offered(t.Context(), app))
	if d := r.get(); d.Checked != "" || offer.Checked || len(r.versions().Versions) != 1 {
		t.Errorf("%q %v", d.Checked, offer.Checked)
	}
	if f := did[serverapps.ServerShelf](t)(r.m.Shelf(t.Context())); f.Featured != "" || len(f.Start) != 0 || len(f.Apps) != 1 {
		t.Errorf("%+v", f)
	}
}

func TestAPackIsSetUpWithoutAModelWhateverHappens(t *testing.T) {
	t.Parallel()
	one := pinned("1", "1", "")
	r, c := withChats(t)
	r.packs = checkedApp(one, nil)
	r.server()
	r.serve()
	ctx := t.Context()
	if _, err := r.m.BeginPack(ctx, app, agent); !errors.Is(err, serverapps.ErrYes) {
		t.Error("an agent began a pack", err)
	}
	if _, err := r.m.BeginPack(ctx, "nobody", owner); !errors.Is(err, serverapps.ErrNotFound) {
		t.Error(err)
	}
	r.box.fail("start", errors.New("no"))
	is := did[serverapps.ServerAppSetup](t)(r.m.BeginPack(ctx, app, owner))
	if is.State != serverapps.SetupWaits || is.Plan == "" || !is.Own {
		t.Fatalf("%+v", is)
	}
	r.ended(did[serverapps.ServerAppApplied](t)(r.m.Apply(ctx, app, serverapps.ServerAppApply{Plan: is.Plan, Yes: true}, owner)).Job.ID)
	r.until("the end of the setup", func() bool { return r.setup().State == serverapps.SetupDone })
	if said := c.words(); len(said) != 0 || !slices.Contains(c.noted(), serverapps.SayNotInstalled) {
		t.Errorf("a model heard %v, the owner %v", said, c.noted())
	}

	asks := strings.Replace(one, "KEY: $KEY", "KEY: $KEY\n      TOWN: $TOWN", 1)
	r, _ = withChats(t)
	r.packs = checkedApp(asks, nil)
	r.server()
	if _, err := r.m.BeginPack(ctx, app, owner); !errors.Is(err, serverapps.ErrNotAlone) {
		t.Error("nobody answered the question of the file", err)
	}
}

func TestAnAppOfAPackHidesTheOneOfTheList(t *testing.T) {
	t.Parallel()
	real := did[*shelf.Shelf](t)(shelf.Embedded())
	r := newRig(t)
	r.shelf, r.packs = real, checkedApp(pinned("1", "1", ""), func(a *shelf.App) { a.Name = "gitea" })
	r.server()
	for _, a := range did[serverapps.ServerShelfMore](t)(r.m.More(t.Context())).Apps {
		if a.App == "gitea" {
			t.Error("the same app is offered twice")
		}
	}
}
