package serverapps_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"testing/fstest"
	"time"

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

// checkedApp is a shelf whose newest file of the app is compose.
func checkedApp(t *testing.T, compose string, change func(a *shelf.App), earlier ...string) *shelf.Shelf {
	t.Helper()
	a := shelf.App{Purpose: shelf.Notes, Text: "Keeps notes.", Download: 1, Disk: 1, Processors: []string{"amd64", "arm64"}, Earlier: []string{}}
	for _, e := range earlier {
		a.Earlier = append(a.Earlier, shelf.Sum(e))
	}
	if change != nil {
		change(&a)
	}
	s, err := shelf.Load(fstest.MapFS{
		"apps/notes/compose.yaml": {Data: []byte(compose)},
		"apps/notes/app.json":     {Data: did[[]byte](t)(json.Marshal(a))},
		"apps/notes/test.json":    {Data: []byte(`{"signIn":[{"method":"GET","path":"/","status":200}],"write":[{"method":"GET","path":"/","status":200}],"read":[{"method":"GET","path":"/","status":200}]}`)},
		"mends/README.md":         {Data: []byte("x")},
		"more.json":               {Data: []byte(`{"source":{"name":"","page":"","files":"","commit":"","licence":""},"apps":[]}`)},
		"categories.json":         {Data: []byte(`[{"id":"media","of":["photos","films","notes","files","news"],"words":[]}]`)},
		"icons.json":              {Data: []byte(`{}`)},
		"facts.json":              {Data: []byte(`{}`)},
		"shop.json":               {Data: []byte(`{"featured":"notes","start":[]}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// shelved installs a file with a shelf, then gives the server another shelf, as a new version of Popcan does.
func shelved(t *testing.T, from *shelf.Shelf, f serverapps.ServerAppFiles, then *shelf.Shelf) *rig {
	t.Helper()
	r := newRig(t)
	r.shelf = from
	r.again("1", "2", "3")
	c := did[serverapps.ServerAppCheck](t)(r.m.PutDraft(t.Context(), app, f, owner))
	r.done(*did[serverapps.ServerAppApplied](t)(r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner)).Job, nil)
	r.shelf = then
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
			s := checkedApp(t, one, nil)
			r := newRig(t)
			r.shelf = s
			r.server()
			f := serverapps.ServerAppFiles{Compose: x.compose, Override: x.override}
			if c := did[serverapps.ServerAppCheck](t)(r.m.Check(t.Context(), "", f, owner)); c.Checked != x.want || c.Plan == nil {
				t.Errorf("%q %+v", c.Checked, c.Lines)
			}
			r = shelved(t, s, f, s)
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
	r := shelved(t, checkedApp(t, one, nil), serverapps.ServerAppFiles{Compose: one, Override: override}, checkedApp(t, two, func(a *shelf.App) { a.Person = true }, one))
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
			r := shelved(t, checkedApp(t, one, nil), serverapps.ServerAppFiles{Compose: one}, checkedApp(t, x.compose, x.change, one))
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
	r.shelf = checkedApp(t, one, func(a *shelf.App) { a.Broken = true })
	r.server()
	c := r.draft(one)
	for _, by := range []serverapps.By{owner, agent} {
		_, err := r.m.Apply(t.Context(), app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: by.Owner}, by)
		want(t, err, serverapps.ErrBroken)
	}
	r = shelved(t, checkedApp(t, one, nil), serverapps.ServerAppFiles{Compose: one}, checkedApp(t, two, func(a *shelf.App) { a.Broken = true }, one))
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
	s := checkedApp(t, one, nil)
	r := shelved(t, s, serverapps.ServerAppFiles{Compose: one}, s)
	m := serverapps.New(serverapps.Options{
		Store: r.st, Runtimes: serverappstest.Runtimes{"": r.box}, Secrets: r.stash, Digests: r.digests, Files: unread{r.files}, Tags: r.tags, Shelf: s,
		On: func(context.Context) bool { return true }, Now: r.clock, Log: store.NopLogger(),
	})
	if v := did[serverapps.ServerAppVersions](t)(m.LookForVersions(t.Context(), app, owner)); v.Plan != nil || v.Versions[0].Tag != "" {
		t.Errorf("%+v", v)
	}
}
