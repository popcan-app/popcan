package serverapps_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/packs/first"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/serverappstest"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

// pinned is a checked file: a version of the app with its digest.
func pinned(v, digit, more string) string {
	return strings.Replace(version(v), "notes:"+v, "notes:"+v+"@sha256:"+strings.Repeat(digit, 64), 1) + more
}

// checkedApp is the pack of the app with this file, one version after those of earlier.
func checkedApp(file string, change func(a *shelf.App), earlier ...string) []shelf.Packed {
	a := shelf.App{Name: app, Title: "Notes", Compose: file, Purpose: shelf.Notes, Text: "Keeps notes.", Download: map[string]int64{"web": 1}, Disk: 1, Processors: []string{"amd64", "arm64"}}
	if change != nil {
		change(&a)
	}
	one := []shelf.Request{{Method: "GET", Path: "/", Status: 200}}
	return []shelf.Packed{{App: a, Test: shelf.Test{SignIn: one, Write: one, Read: one}, Version: len(earlier) + 1}}
}

// realPacks are the server apps that come with Popcan.
func realPacks(t *testing.T) []shelf.Packed {
	t.Helper()
	return did[[]shelf.Packed](t)(shelf.FromPacks(first.Packs()))
}

// withPack installs a file with a pack, then gives the server another one, as a new version of Popcan does.
func withPack(t *testing.T, from []shelf.Packed, f serverapps.ServerAppFiles, then []shelf.Packed) *rig {
	t.Helper()
	r := newRig(t)
	r.packs = from
	r.again("1", "2", "3")
	c := did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), app, f, owner))
	r.done(*did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner)).Job, nil)
	r.packs = then
	r.server()
	r.serve()
	return r
}

func TestTheMarkOfACheckedAppIsWorkedOut(t *testing.T) {
	t.Parallel()
	one := pinned("1", "1", "")
	for name, x := range map[string]struct {
		compose, override string
		want              serverapps.Checked
	}{
		"as it is":          {one, "", serverapps.CheckedAsIs},
		"another file":      {one + "# mine\n", "", ""},
		"memory":            {one, `{"services":{"web":{"deploy":{"resources":{"limits":{"memory":"512M"}}}}}}`, serverapps.CheckedAsIs},
		"name of the page":  {one, `{"x-popcan":{"version":1,"web":{"service":"web","port":80,"name":"my-notes"}}}`, serverapps.CheckedAsIs},
		"another variable":  {one, `{"services":{"web":{"environment":{"MORE":"1"}}}}`, serverapps.CheckedChanged},
		"another image too": {one, `{"services":{"web":{"image":"example.org/other:1@sha256:` + strings.Repeat("3", 64) + `"}}}`, serverapps.CheckedChanged},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := checkedApp(one, nil)
			r := newRig(t)
			r.packs = s
			r.server()
			f := serverapps.ServerAppFiles{Compose: x.compose, Override: x.override}
			if c := did[serverapps.ServerAppCheck](t)(r.m.Check(t.Context(), "", f, owner)); c.Checked != x.want || c.Plan == nil {
				t.Errorf("%q %+v", c.Checked, c.Lines)
			}
			r = withPack(t, s, f, s)
			if d := r.get(); d.Checked != x.want {
				t.Errorf("%q", d.Checked)
			}
		})
	}
}

func TestACheckedAppUpdatesOnlyToTheFileThatPassed(t *testing.T) {
	t.Parallel()
	one, two := pinned("1", "1", ""), pinned("2", "2", "")
	override := `{"services":{"web":{"deploy":{"resources":{"limits":{"memory":"512M"}}}}}}`
	r := withPack(t, checkedApp(one, nil), serverapps.ServerAppFiles{Compose: one, Override: override}, checkedApp(two, func(a *shelf.App) { a.Person = true }, one))
	v := did[serverapps.ServerAppVersions](t)(r.m.LookForVersions(t.Context(), app, owner))
	if x := v.Versions[0]; x.Tag != "2" || x.Digest != "sha256:"+strings.Repeat("2", 64) || !x.Person || x.Kind != serverapps.UpdateBig || x.Looked == 0 || v.Plan == nil || !r.get().Newer {
		t.Fatalf("%+v", v)
	}
	r.done(r.update(), nil)
	d := r.get()
	if d.Files.Compose != two || d.Files.Override != override || d.Checked != serverapps.CheckedAsIs || d.Newer || d.Services[0].Memory != 512<<20 {
		t.Fatalf("%+v", d)
	}
	if v = r.versions(); v.Plan != nil || v.Versions[0].Tag != "" {
		t.Errorf("a tag of the registry is offered: %+v", v)
	}
}

func TestACheckedAppUpdatesAtNightUnlessItNeedsAPerson(t *testing.T) {
	t.Parallel()
	one, two := pinned("1", "1", ""), pinned("2", "2", "")
	wants := strings.Replace(two, "    environment:", "    volumes: [\"/DATA/Gallery:/photos\"]\n    environment:", 1)
	for name, x := range map[string]struct {
		compose string
		change  func(a *shelf.App)
		updates bool
	}{
		"a version that passed": {two, nil, true},
		"one for a person":      {two, func(a *shelf.App) { a.Person = true }, false},
		"a broken one":          {two, func(a *shelf.App) { a.Broken = true }, false},
		"one that wants more":   {wants, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := withPack(t, checkedApp(one, nil), serverapps.ServerAppFiles{Compose: one}, checkedApp(x.compose, x.change, one))
			did[serverapps.ServerAppVersions](t)(r.m.UpdateAlone(t.Context(), app, true, owner))
			at := r.clock().UTC()
			r.advance(time.Date(at.Year(), at.Month(), at.Day()+1, 3, 30, 0, 0, time.UTC).Sub(at))
			r.m.Browse(t.Context())
			if x.updates {
				// The server looks by itself too, and may be the one that begins it.
				r.until("the update", func() bool { return r.job().Kind == serverapps.Update })
			}
			j := r.ended(r.job().ID)
			if x.updates != (j.Kind == serverapps.Update && j.Status == serverapps.JobDone) || r.get().Draft != nil {
				t.Errorf("%+v", j)
			}
		})
	}
}

func TestABrokenOrInsecureAppIsNotInstalled(t *testing.T) {
	t.Parallel()
	one, two := pinned("1", "1", ""), pinned("2", "2", "")
	r := newRig(t)
	r.packs = checkedApp(one, func(a *shelf.App) { a.Broken = true })
	r.server()
	c := r.draft(one)
	for _, by := range []serverapps.By{owner, agent} {
		_, err := r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: by.Owner}, by)
		want(t, err, serverapps.ErrBroken)
	}
	r = withPack(t, checkedApp(one, nil), serverapps.ServerAppFiles{Compose: one}, checkedApp(two, func(a *shelf.App) { a.Broken = true }, one))
	if v := r.versions(); v.Plan != nil || r.get().Newer {
		t.Errorf("a broken version is offered: %+v", v)
	}
	r.done(r.m.Restart(t.Context(), app, owner))
	r.done(r.m.Remove(t.Context(), app, false, owner))
	d := r.get()
	r.done(*did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: d.Draft.Hash, Yes: true, Again: true}, owner)).Job, nil)
}

func TestAnAppThatNeedsASecureAddressWaitsForOne(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.draft(version("1"))
	row := did[db.ServerAppPlan](t)(r.st.Q.ServerAppPlanNewest(t.Context(), app))
	p := did[spec.Plan](t)(spec.Decode([]byte(row.Plan)))
	p.Web.Secure = true
	hash := did[string](t)(spec.Hash(p))
	if err := r.st.Q.ServerAppPlanPut(t.Context(), db.ServerAppPlanPutParams{App: app, Hash: hash, Plan: string(did[[]byte](t)(spec.Encode(p))), Tree: row.Tree, CreatedAt: row.CreatedAt + 1}); err != nil {
		t.Fatal(err)
	}
	_, err := r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: hash, Yes: true}, owner)
	want(t, err, serverapps.ErrSecure)
	r.secure = true
	r.done(*did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: hash, Yes: true}, owner)).Job, nil)
}

type unread struct{ serverapps.Files }

func (unread) Get(context.Context, string, string) (serverapps.ServerAppFiles, error) {
	return serverapps.ServerAppFiles{}, errors.New("no disk")
}

func TestAFileThatCannotBeReadOffersNoVersionOfTheRegistry(t *testing.T) {
	t.Parallel()
	one := pinned("1", "1", "")
	s := checkedApp(one, nil)
	r := withPack(t, s, serverapps.ServerAppFiles{Compose: one}, s)
	m := serverapps.New(serverapps.Options{
		Store: r.st, Runtimes: serverappstest.Runtimes{"": r.box}, Secrets: r.stash, Digests: r.digests, Files: unread{r.files}, Tags: r.tags, Packs: newFirstPacks(r, s),
		On: func(context.Context) bool { return true }, Now: r.clock, Log: store.NopLogger(),
	})
	if v := did[serverapps.ServerAppVersions](t)(m.LookForVersions(t.Context(), app, owner)); v.Plan != nil || v.Versions[0].Tag != "" {
		t.Errorf("%+v", v)
	}
}
