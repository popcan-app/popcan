package serverapps_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func sum(digit string) string { return "@sha256:" + strings.Repeat(digit, 64) }

// tree is an app with these services beside web, each with its profile, and these parts, each with what follows its texts.
func tree(v string, services, parts map[string]string) string {
	var out strings.Builder
	out.WriteString("name: notes\nservices:\n  web:\n    image: example.org/notes:" + v + sum(v) + "\n    volumes: [\"data:/data\"]\n")
	for _, name := range slices.Sorted(maps.Keys(services)) {
		out.WriteString("  " + name + ":\n    image: example.org/" + name + ":1" + sum("7") + "\n")
		if part := services[name]; part != "" {
			out.WriteString("    profiles: [" + part + "]\n")
		}
	}
	out.WriteString("volumes: {data: {}}\nx-popcan:\n  version: 1\n  web: {service: web, port: 80}\n")
	for i, id := range slices.Sorted(maps.Keys(parts)) {
		if i == 0 {
			out.WriteString("  parts:\n")
		}
		out.WriteString("    " + id + ": {name: " + id + ", text: Does it." + parts[id] + "}\n")
	}
	return out.String()
}

func choice(parts map[string]bool) string {
	b, _ := compose.SetChoices(nil, parts, nil)
	return string(b)
}

func (r *rig) keeps(f serverapps.ServerAppFiles, by serverapps.By) serverapps.ServerAppCheck {
	r.t.Helper()
	c := did[serverapps.ServerAppCheck](r.t)(r.m.PutDraft(r.t.Context(), app, f, by))
	if c.Plan == nil {
		r.t.Fatalf("no plan: %+v", c.Lines)
	}
	return c
}

func (r *rig) switched(parts map[string]bool) serverapps.ServerJob {
	r.t.Helper()
	f := r.get().Files
	f.Wish = parts
	c := r.keeps(f, owner)
	return *did[serverapps.ServerAppApplied](r.t)(r.m.Apply(r.t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner)).Job
}

func (r *rig) running() []string {
	r.t.Helper()
	out := []string{}
	for _, s := range r.get().Services {
		out = append(out, s.Name)
	}
	slices.Sort(out)
	return out
}

func (r *rig) choices() map[string]bool {
	r.t.Helper()
	return compose.Choices([]byte(r.get().Files.Override))
}

var twoParts = tree("1", map[string]string{"faces": "faces", "words": "words"}, map[string]string{"faces": ", default: true", "words": ""})

func TestPartsAreOnAtFirstAsTheFileSaysAndNeverAgain(t *testing.T) {
	t.Parallel()
	r := started(t)
	ctx := t.Context()
	for name, by := range map[string]serverapps.By{"owner": owner, "agent": agent} {
		for of, id := range map[string]string{"with its name": app, "without": ""} {
			c := did[serverapps.ServerAppCheck](t)(r.m.Check(ctx, id, serverapps.ServerAppFiles{Compose: twoParts}, by))
			if len(c.Include) != 2 || !c.Include[0].Use || c.Include[1].Use || c.Include[0].New {
				t.Errorf("%s, %s: %+v", name, of, c.Include)
			}
		}
	}
	c := did[serverapps.ServerAppCheck](t)(r.m.Check(ctx, app, serverapps.ServerAppFiles{Compose: twoParts, Wish: map[string]bool{"words": true}}, owner))
	if !c.Include[0].Use || !c.Include[1].Use {
		t.Errorf("a wish takes the others along: %+v", c.Include)
	}
	r.keeps(serverapps.ServerAppFiles{Compose: twoParts}, owner)
	same(t, r.choices(), map[string]bool{"faces": true, "words": false})
	r.installed(twoParts + "# no word of parts\n")
	same(t, r.running(), []string{"faces", "web"})
	c = r.keeps(serverapps.ServerAppFiles{Compose: twoParts}, owner)
	if c.Include[0].Use || !c.Include[0].New {
		t.Errorf("what is on at first counts once: %+v", c.Include)
	}
}

func TestASwitchIsAChangeWithoutACopy(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(twoParts)
	// A copy would not fit on this disk.
	r.room.Disk = 1
	copies := len(did[serverapps.ServerAppCopies](t)(r.m.Copies(t.Context(), app)).Copies)
	port, placement := r.row().Port, r.row().Placement
	for _, x := range []struct {
		parts map[string]bool
		runs  []string
	}{
		{map[string]bool{"faces": false}, []string{"web"}},
		{map[string]bool{"faces": true, "words": true}, []string{"faces", "web", "words"}},
	} {
		j := r.ended(r.switched(x.parts).ID)
		if j.Kind != serverapps.Change || j.Status != serverapps.JobDone {
			t.Fatalf("%+v", j)
		}
		same(t, r.running(), x.runs)
	}
	if now := r.row(); now.Port != port || now.Placement != placement || !r.box.HasData(app) {
		t.Errorf("%+v", now)
	}
	if n := len(did[serverapps.ServerAppCopies](t)(r.m.Copies(t.Context(), app)).Copies); n != copies {
		t.Errorf("%d copies, %d before", n, copies)
	}
	r.room.Disk = 0
	other := strings.Replace(twoParts, "notes:1"+sum("1"), "notes:2"+sum("2"), 1)
	f := r.get().Files
	f.Compose = other
	c := r.keeps(f, owner)
	if j := r.ended(did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner)).Job.ID); j.Kind != serverapps.Update {
		t.Errorf("another image of a program that runs: %+v", j)
	}
}

func TestOnlyTheOwnerSwitches(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(twoParts)
	for _, parts := range []map[string]bool{{"faces": false}, {"words": true}} {
		f := r.get().Files
		f.Wish = parts
		c := r.keeps(f, agent)
		a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash}, agent))
		if !a.Asks || a.Job != nil {
			t.Errorf("%v: %+v", parts, a)
		}
	}
	// Taking the part out of the file switches it off as well.
	for _, without := range []string{tree("1", map[string]string{"words": "words"}, map[string]string{"words": ""}), tree("1", nil, nil)} {
		c := r.keeps(serverapps.ServerAppFiles{Compose: without}, agent)
		if a := did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash}, agent)); !a.Asks || a.Job != nil || !c.Plan.NeedsMe {
			t.Errorf("%+v", a)
		}
	}
	same(t, r.running(), []string{"faces", "web"})
}

func TestNothingRunsWithAPartThatLacksAnother(t *testing.T) {
	t.Parallel()
	r := started(t)
	needy := tree("1", map[string]string{"faces": "faces", "words": "words"}, map[string]string{"faces": ", default: true, needs: [words]", "words": ""})
	r.packs = checkedApp(needy, nil)
	r.server()
	r.serve()
	if o := did[serverapps.ServerAppOffered](t)(r.m.Offered(t.Context(), app)); len(o.Include) != 2 {
		t.Errorf("the shop does not show it: %+v", o)
	}
	for _, by := range []serverapps.By{owner, agent} {
		c := r.keeps(serverapps.ServerAppFiles{Compose: needy}, by)
		_, err := r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: by.Owner}, by)
		want(t, err, serverapps.ErrParts)
	}
	c := r.keeps(serverapps.ServerAppFiles{Compose: needy, Wish: map[string]bool{"words": true}}, owner)
	r.done(*did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner)).Job, nil)
	same(t, r.running(), []string{"faces", "web", "words"})
}

func TestTheMarkStaysWithAnyChoiceOfParts(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		override string
		want     serverapps.Checked
	}{
		"parts":          {choice(map[string]bool{"faces": false, "words": true}), serverapps.CheckedAsIs},
		"parts and more": {`{"services":{"web":{"environment":{"A":"1"}}},"x-popcan":{"parts":{"words":{"use":true}}}}`, serverapps.CheckedChanged},
	} {
		s := checkedApp(twoParts, nil)
		r := withPack(t, s, serverapps.ServerAppFiles{Compose: twoParts, Override: x.override}, s)
		if d := r.get(); d.Checked != x.want {
			t.Errorf("%s: %q", name, d.Checked)
		}
	}
}

func TestANewVersionKeepsWhatIsOnAndStartsNothing(t *testing.T) {
	t.Parallel()
	faces, words := map[string]string{"faces": "faces"}, map[string]string{"faces": "faces", "words": "words"}
	on, off := map[string]bool{"faces": true}, map[string]bool{"faces": false}
	for name, x := range map[string]struct {
		was, next string
		override  string
		night     bool
		misfit    serverapps.Misfit
		runs      []string
		choices   map[string]bool
		fresh     []string
	}{
		"nothing new in parts": {
			tree("1", faces, map[string]string{"faces": ""}), tree("2", faces, map[string]string{"faces": ", default: true"}), choice(off),
			true, "",
			[]string{"web"},
			off, nil,
		},
		"a new part": {
			tree("1", faces, map[string]string{"faces": ""}), tree("2", words, map[string]string{"faces": "", "words": ", default: true"}), choice(on),
			true, "",
			[]string{"faces", "web"},
			on,
			[]string{"words"},
		},
		"what runs becomes a part": {
			tree("1", map[string]string{"faces": ""}, nil), tree("2", faces, map[string]string{"faces": ""}), "",
			true, "",
			[]string{"faces", "web"},
			on, nil,
		},
		"a part with another name": {
			tree("1", faces, map[string]string{"faces": ""}), tree("2", map[string]string{"faces": "people"}, map[string]string{"people": ""}), choice(on),
			true, "",
			[]string{"faces", "web"},
			map[string]bool{"people": true},
			nil,
		},
		"a part that is gone": {
			tree("1", words, map[string]string{"faces": "", "words": ""}), tree("2", faces, map[string]string{"faces": ""}), choice(map[string]bool{"faces": true, "words": false}),
			true, "",
			[]string{"faces", "web"},
			on, nil,
		},
		"what is off becomes fixed": {
			tree("1", faces, map[string]string{"faces": ""}), tree("2", map[string]string{"faces": ""}, nil), choice(off),
			false, "",
			[]string{"faces", "web"},
			nil, nil,
		},
		"the changes of the owner do not fit": {
			tree("1", words, map[string]string{"faces": "", "words": ""}), strings.ReplaceAll(tree("2", words, map[string]string{"faces": "", "words": ""}), "  faces:\n", "  people:\n"),
			`{"services":{"faces":{"environment":{"A":"1"}}},"x-popcan":{"parts":{"faces":{"use":true}}}}`,
			false, serverapps.MisfitChanges,
			[]string{"people", "web"},
			on,
			[]string{"words"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := withPack(t, checkedApp(x.was, nil), serverapps.ServerAppFiles{Compose: x.was, Override: x.override}, checkedApp(x.next, nil, x.was))
			v := r.versions()
			if v.Plan == nil || v.Misfit != x.misfit {
				t.Fatalf("%+v", v)
			}
			r.atNight()
			if came := r.get().Files.Compose == x.next; came != x.night {
				t.Fatalf("came at night: %t, %+v", came, v.Plan.Changes)
			}
			if !x.night {
				_, err := r.m.Update(t.Context(), app, serverapps.ServerAppUpdate{Plan: v.Plan.Hash}, owner)
				want(t, err, serverapps.ErrYes)
				r.done(r.m.Update(t.Context(), app, serverapps.ServerAppUpdate{Plan: v.Plan.Hash, Yes: true}, owner))
			}
			same(t, r.running(), x.runs)
			same(t, r.choices(), x.choices)
			fresh := []string(nil)
			for _, p := range r.get().Include {
				if p.New {
					fresh = append(fresh, p.ID)
				}
			}
			same(t, fresh, x.fresh)
		})
	}
}

func TestAVersionThatNeedsAChoiceWaitsForIt(t *testing.T) {
	t.Parallel()
	services := map[string]string{"faces": "faces", "words": "words"}
	one, two := tree("1", services, map[string]string{"faces": "", "words": ""}), tree("2", services, map[string]string{"faces": ", needs: [words]", "words": ""})
	r := withPack(t, checkedApp(one, nil), serverapps.ServerAppFiles{Compose: one, Override: choice(map[string]bool{"faces": true, "words": false})}, checkedApp(two, nil, one))
	v := r.versions()
	if v.Misfit != serverapps.MisfitParts || v.Plan == nil || len(v.Include) != 2 {
		t.Fatalf("%+v", v)
	}
	r.atNight()
	if r.get().Files.Compose != one {
		t.Fatal("it came at night")
	}
	up := serverapps.ServerAppUpdate{Plan: v.Plan.Hash, Yes: true}
	_, err := r.m.Update(t.Context(), app, up, owner)
	want(t, err, serverapps.ErrParts)
	_, err = r.m.AskUpdate(t.Context(), app, v.Plan.Hash, agent)
	want(t, err, serverapps.ErrParts)
	if d := r.get(); d.Draft != nil || d.Files.Compose != one {
		t.Errorf("what cannot run lies there as a draft: %+v", d.Draft)
	}
	up.Parts = map[string]bool{"faces": true}
	_, err = r.m.Update(t.Context(), app, up, owner)
	want(t, err, serverapps.ErrParts)
	up.Parts = map[string]bool{"words": true}
	r.done(r.m.Update(t.Context(), app, up, owner))
	same(t, r.running(), []string{"faces", "web", "words"})
	if d := r.get(); d.Checked != serverapps.CheckedAsIs || d.Newer {
		t.Errorf("%q %t", d.Checked, d.Newer)
	}
}

func withFile(text string, more ...string) func(a *shelf.App) {
	return func(a *shelf.App) {
		a.Files = map[string][]byte{"a.conf": []byte(text)}
		for _, name := range more {
			a.Files[name] = []byte("more")
		}
	}
}

func TestAPackBringsItsOwnFiles(t *testing.T) {
	t.Parallel()
	mounts := func(v string) string {
		return strings.Replace(pinned(v, v, ""), "    environment:", "    volumes: [\"./files/a.conf:/etc/a.conf:ro\"]\n    environment:", 1)
	}
	one, two := mounts("1"), mounts("2")
	text := func(r *rig) string {
		r.t.Helper()
		return string(did[[]byte](r.t)(r.m.OwnFile(r.t.Context(), app, "", "a.conf")))
	}
	r := withPack(t, checkedApp(one, withFile("one")), serverapps.ServerAppFiles{Compose: one}, checkedApp(two, withFile("two", "b.conf"), one))
	if d := r.get(); text(r) != "one" || d.Checked != serverapps.CheckedAsIs || !d.Newer {
		t.Fatalf("%s %+v", text(r), d)
	}
	if c := did[serverapps.ServerAppCheck](t)(r.m.Check(t.Context(), "", serverapps.ServerAppFiles{Compose: two}, owner)); c.Plan == nil || c.Checked != serverapps.CheckedAsIs {
		t.Errorf("without a name: %+v", c.Lines)
	}
	r.done(r.m.Update(t.Context(), app, serverapps.ServerAppUpdate{Plan: r.versions().Plan.Hash, Yes: true}, owner))
	if d := r.get(); text(r) != "two" || d.Checked != serverapps.CheckedAsIs || d.Newer || len(did[serverapps.ServerAppOwnFiles](t)(r.m.OwnFiles(t.Context(), app, "")).Files) != 2 {
		t.Errorf("%s %+v", text(r), d)
	}
	r.done(r.m.GoBack(t.Context(), app, owner))
	if text(r) != "one" {
		t.Errorf("after going back: %s", text(r))
	}

	fresh := newRig(t)
	fresh.packs = checkedApp(one, withFile("one"))
	fresh.server()
	for _, by := range []serverapps.By{owner, agent} {
		f, base, err := fresh.m.SetupFiles(t.Context(), app)
		if err != nil {
			t.Fatal(err)
		}
		if c := did[serverapps.ServerAppCheck](t)(fresh.m.Edit(t.Context(), app, serverapps.ServerAppEdit{Base: base, Files: &f}, by)); c.Plan == nil || text(fresh) != "one" {
			t.Errorf("a setup lost the files of the pack: %+v", c.Lines)
		}
	}

	edit := func(r *rig, says string) {
		r.t.Helper()
		trees := did[map[string]string](r.t)(r.files.Newest(r.t.Context()))
		c := did[serverapps.ServerAppCheck](r.t)(r.m.Edit(r.t.Context(), app, serverapps.ServerAppEdit{Base: trees[app], Changes: []serverapps.ServerAppFileChange{{Do: serverapps.FilePut, Path: "a.conf", Text: &says}}}, owner))
		r.done(*did[serverapps.ServerAppApplied](r.t)(r.m.Apply(r.t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner)).Job, nil)
	}
	for name, x := range map[string]struct {
		next   string
		misfit serverapps.Misfit
	}{"the pack leaves the file": {"one", ""}, "both changed it": {"two", serverapps.MisfitFile}} {
		same := checkedApp(one, withFile("one"))
		r := withPack(t, same, serverapps.ServerAppFiles{Compose: one}, same)
		edit(r, "mine")
		if d, v := r.get(), r.versions(); d.Checked != serverapps.CheckedChanged || d.Newer || v.Misfit != "" {
			t.Errorf("%s: %q %+v", name, d.Checked, v)
		}
		r.packs = checkedApp(two, withFile(x.next), one)
		r.server()
		r.serve()
		v := r.versions()
		if v.Misfit != x.misfit || (v.Plan == nil) != (x.misfit != "") {
			t.Fatalf("%s: %+v", name, v)
		}
		r.atNight()
		if r.get().Files.Compose != one {
			t.Errorf("%s: a changed file was updated at night", name)
		}
		if v.Plan != nil {
			r.done(r.m.Update(t.Context(), app, serverapps.ServerAppUpdate{Plan: v.Plan.Hash, Yes: true}, owner))
			if text(r) != "mine" || r.get().Checked != serverapps.CheckedChanged {
				t.Errorf("%s: %s", name, text(r))
			}
		}
	}
}

func TestAPackWithMoreThanItsAppIsAddedAsAWhole(t *testing.T) {
	t.Parallel()
	one := pinned("1", "1", "")
	r := newRig(t)
	r.packs = checkedApp(one, nil)
	r.server()
	beside := true
	r.from(func(p *serverapps.PackApp) { p.Beside = beside })
	ctx := t.Context()
	if o := did[serverapps.ServerAppOffered](t)(r.m.Offered(ctx, app)); o.Source != firstSource {
		t.Errorf("the shop does not say so: %+v", o)
	}
	if c := did[serverapps.ServerAppCheck](t)(r.m.Check(ctx, app, serverapps.ServerAppFiles{Compose: one}, owner)); c.Plan == nil {
		t.Error("it cannot be looked at")
	}
	for _, by := range []serverapps.By{owner, agent} {
		_, err := r.m.PutDraft(ctx, app, serverapps.ServerAppFiles{Compose: one}, by)
		want(t, err, serverapps.ErrPack)
	}
	_, err := r.m.BeginPack(ctx, app, owner)
	want(t, err, serverapps.ErrPack)
	beside = false
	r.installed(one)
	if o := did[serverapps.ServerAppOffered](t)(r.m.Offered(ctx, app)); o.Source != "" {
		t.Errorf("%+v", o)
	}
	beside = true
	r.installed(strings.Replace(one, "256M", "300M", 1))
}

func TestAnInstalledAppGetsNoDefaultsWithANewVersion(t *testing.T) {
	t.Parallel()
	next := serverapps.ServerAppFiles{Compose: twoParts}
	if got := serverapps.Carried(next, &spec.Plan{}); got != "" {
		t.Errorf("a part was switched on by itself: %s", got)
	}
	same(t, compose.Choices([]byte(serverapps.Carried(next, nil))), map[string]bool{"faces": true, "words": false})
}

func TestAVersionWithoutAPartThatIsOnWaitsForTheOwner(t *testing.T) {
	t.Parallel()
	one, two := tree("1", map[string]string{"faces": "faces"}, map[string]string{"faces": ""}), tree("2", nil, nil)
	for use, came := range map[bool]bool{true: false, false: true} {
		r := withPack(t, checkedApp(one, nil), serverapps.ServerAppFiles{Compose: one, Override: choice(map[string]bool{"faces": use})}, checkedApp(two, nil, one))
		r.atNight()
		if got := r.get().Files.Compose == two; got != came {
			t.Errorf("on: %t, came at night: %t", use, got)
		}
	}
}
