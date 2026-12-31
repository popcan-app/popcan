package serverapps_test

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
)

const several = `name: notes
services:
  web:
    image: example.org/notes:1@sha256:1111111111111111111111111111111111111111111111111111111111111111
    mem_limit: 100m
  feeds:
    profiles: [feeds]
    image: example.org/feeds:1@sha256:2222222222222222222222222222222222222222222222222222222222222222
    mem_limit: 200m
    environment: {TOWN: $TOWN}
  jobs:
    profiles: [feeds]
    image: example.org/notes:1@sha256:1111111111111111111111111111111111111111111111111111111111111111
    mem_limit: 50m
  mail:
    profiles: [mail]
    image: example.org/mail:1@sha256:3333333333333333333333333333333333333333333333333333333333333333
    mem_limit: 400m
x-popcan:
  version: 1
  first: none
  web: {service: web, port: 80, title: Notes}
  pages:
    feeds: {port: 81, title: Feeds}
    mail: {port: 82, title: Letters}
  parts:
    mail: {name: Mail, text: Sends letters., needs: [feeds]}
    feeds: {name: Feeds, text: Reads feeds., default: true}
`

const mb = int64(1_000_000)

func severalPack(file string) []shelf.Packed {
	all := checkedApp(file, func(a *shelf.App) {
		a.Download = map[string]int64{"web": 10 * mb, "feeds": 20 * mb, "jobs": 0, "mail": 40 * mb}
		a.About.MadeBy = []packfile.MadeBy{{Name: "Notes", Service: "web", Maker: "One"}, {Name: "Reader", Service: "feeds", Maker: "Two"}, {Name: "Mail", Maker: "Three"}}
		a.Steps, a.Know, a.GoesWith = []string{"Open it."}, []string{"It is small."}, map[string]string{"wiki": "Keeps more.", "nobody": "Is not there."}
	})
	return append(all, checkedApp(strings.Replace(pinned("1", "4", ""), "name: notes", "name: wiki", 1), func(a *shelf.App) { a.Name, a.Title = "wiki", "Wiki" })...)
}

func includesOf(feeds, mail, unsaid bool) []serverapps.ServerAppInclude {
	return []serverapps.ServerAppInclude{
		{ID: "mail", Name: "Mail", Text: "Sends letters.", Program: "Mail", Use: mail, New: unsaid, Needs: []string{"feeds"}, Services: []string{"mail"}, Memory: 400 << 20, Download: 40 * mb},
		{ID: "feeds", Name: "Feeds", Text: "Reads feeds.", Program: "Reader", Use: feeds, Needs: []string{}, Services: []string{"feeds", "jobs"}, Memory: 250 << 20, Download: 20 * mb},
	}
}

func same(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestTheShopShowsAnAppWithTheParts(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.packs = severalPack(several)
	r.server()
	o := did[serverapps.ServerAppOffered](t)(r.m.Offered(t.Context(), app))
	same(t, o.Include, includesOf(true, false, false))
	same(t, compose.Choices([]byte(o.Files.Override)), map[string]bool{"feeds": true, "mail": false})
	same(t, o.Pages, []serverapps.ServerAppPage{
		{Service: "feeds", Title: "Feeds", Program: "Reader", Path: "/open/notes?page=feeds"}, {Service: "web", Title: "Notes", Program: "Notes", Path: "/open/notes"},
	})
	same(t, o.GoesWith, []serverapps.ServerAppGoesWith{{Pack: "wiki", Title: "Wiki", Text: "Keeps more."}})
	if o.Parts != 2 || o.Memory != 350<<20 || o.Download != 30*mb || len(o.Steps) != 1 || len(o.Know) != 1 || len(o.About.MadeBy) != 3 {
		t.Errorf("%+v", o)
	}
	for _, a := range did[serverapps.ServerShelf](t)(r.m.Shelf(t.Context())).Apps {
		if want := map[string]int{app: 2}[a.App]; a.Parts != want {
			t.Errorf("%s has %d parts, want %d", a.App, a.Parts, want)
		}
	}
	plain := did[serverapps.ServerAppOffered](t)(r.m.Offered(t.Context(), "wiki"))
	if plain.Files.Override != "" || plain.Include == nil || plain.Pages == nil || plain.Steps == nil || plain.Know == nil || plain.GoesWith == nil || len(plain.Include)+len(plain.Pages) > 0 {
		t.Errorf("%+v", plain)
	}
}

func TestPartsAreSwitchedBesideTheFile(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.packs = severalPack(several)
	r.server()
	r.serve()
	ctx := t.Context()
	f := serverapps.ServerAppFiles{Compose: several, Answers: map[string]string{"TOWN": "x"}, Override: `{"x-popcan":{"parts":{"feeds":{"use":true}}}}`}
	c := did[serverapps.ServerAppCheck](t)(r.m.Check(ctx, app, f, owner))
	same(t, c.Include, includesOf(true, false, false))
	f.Wish = map[string]bool{"nobody": true}
	_, err := r.m.Check(ctx, app, f, owner)
	want(t, err, serverapps.ErrInvalid)
	f.Wish = nil
	put := func() {
		t.Helper()
		c = did[serverapps.ServerAppCheck](t)(r.m.PutDraft(ctx, app, f, owner))
		r.done(*did[serverapps.ServerAppApplied](t)(r.m.Apply(ctx, app, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner)).Job, nil)
	}
	put()
	d := r.get()
	same(t, d.Include, includesOf(true, false, true))
	same(t, d.Pages, []serverapps.ServerAppPage{
		{Service: "feeds", Title: "Feeds", Program: "Reader", Path: "/open/notes?page=feeds", Up: true}, {Service: "web", Title: "Notes", Program: "Notes", Path: "/open/notes", Up: true},
	})
	same(t, did[[]serverapps.ServerApp](t)(r.m.List(ctx))[0].Pages, d.Pages)
	if len(d.Steps) != 1 || len(d.Know) != 1 || len(d.GoesWith) != 1 || d.GoesWith[0].Here {
		t.Errorf("%+v", d)
	}
	r.box.mu.Lock()
	r.box.says = func(a *run.AppState) {
		for i := range a.Services {
			if a.Services[i].Service == "feeds" {
				a.Services[i].State = run.Failing
			}
		}
	}
	r.box.mu.Unlock()
	if p := r.get().Pages; p[0].Up || !p[1].Up {
		t.Errorf("%+v", p)
	}
	f.Wish = map[string]bool{"feeds": false}
	put()
	same(t, c.Include, includesOf(false, false, false))
	d = r.get()
	same(t, d.Include, includesOf(false, false, false))
	same(t, compose.Choices([]byte(d.Files.Override)), map[string]bool{"feeds": false, "mail": false})
	same(t, d.Pages, []serverapps.ServerAppPage{})
}

type draftService struct {
	serverapps.Service
	came []serverapps.ServerAppFiles
}

func (d *draftService) Check(_ context.Context, _ string, f serverapps.ServerAppFiles, _ serverapps.By) (serverapps.ServerAppCheck, error) {
	d.came = append(d.came, f)
	return serverapps.ServerAppCheck{}, nil
}

func (d *draftService) PutDraft(ctx context.Context, app string, f serverapps.ServerAppFiles, by serverapps.By) (serverapps.ServerAppCheck, error) {
	return d.Check(ctx, app, f, by)
}

func TestTheChoiceOfPartsComesWithTheFile(t *testing.T) {
	t.Parallel()
	e, d := apitest.New(t), &draftService{}
	serverapps.Register(e.API, d, func(context.Context) bool { return true }, func(context.Context) error { return errors.New("not recent") })
	e.Start()
	e.Token = e.Owner()
	const file = `{"compose":"name: notes","parts":{"feeds":true,"mail":false}}`
	for path, method := range map[string]string{"/check": http.MethodPost, "/notes/draft": http.MethodPut} {
		if code, b := e.Do(method, "/api/v1/server-apps"+path, file); code != http.StatusOK {
			t.Fatal(path, code, b)
		}
	}
	for _, f := range d.came {
		same(t, f, serverapps.ServerAppFiles{Compose: "name: notes", Wish: map[string]bool{"feeds": true, "mail": false}})
	}
	if len(d.came) != 2 {
		t.Error(len(d.came))
	}
}
