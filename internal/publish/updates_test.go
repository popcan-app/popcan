package publish_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/publicpage"
	"github.com/popcan-app/popcan/internal/publish"
	"github.com/popcan-app/popcan/internal/store/db"
)

type desk struct{ asked, settled []string }

func (d *desk) Ask(_ context.Context, page, _, waits string) (string, error) {
	d.asked = append(d.asked, page+" "+waits)
	return "item-" + waits, nil
}

func (d *desk) Settle(_ context.Context, item string) { d.settled = append(d.settled, item) }

func (e *env) follow() {
	e.t.Helper()
	if err := e.svc.Follow(e.t.Context()); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) only() publish.SharedPage {
	e.t.Helper()
	l, err := e.svc.List(e.t.Context())
	if err != nil || len(l.Pages) != 1 {
		e.t.Fatal(l, err)
	}
	return l.Pages[0]
}

func (e *env) version(version, functions, hosts, bookings string) {
	e.t.Helper()
	err := e.q.PutPublicPage(e.t.Context(), db.PutPublicPageParams{
		Name: "poll", Version: version, Title: "Title " + version, Description: "About <it>", Functions: functions, Bookings: bookings, Hosts: hosts,
		Shared: "[]", Browser: "script " + version, Server: "SERVER HALF", BuiltAt: 1,
	})
	if err != nil {
		e.t.Fatal(err)
	}
}

const (
	reads    = `[{"name":"read","needs":["db"]}]`
	asksTo   = `{"talk":{"zone":"Europe/Berlin","days":["tue"],"from":"10:00","to":"12:00","minutes":30}}`
	booksNow = `{"talk":{"zone":"Europe/Berlin","days":["tue"],"from":"10:00","to":"12:00","minutes":30,"confirm":false}}`
)

func TestALaterVersionGoesOnlineByItself(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.build("poll", "v1")
	link := e.publish("poll", "v1", readable("poll")).URL + "/"
	e.build("poll", "v2")
	e.shows(link, "v1")
	e.follow()
	e.shows(link, "v2")
	if p := e.only(); p.Ask || p.Changed || p.Waiting != "" || len(e.desk.asked) != 0 {
		t.Fatalf("%+v %v", p, e.desk.asked)
	}
}

func TestAPrivatePageStaysPrivate(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.build("poll", "v1")
	e.follow()
	if p := e.only(); p.Published != 0 {
		t.Fatalf("%+v", p)
	}
}

func TestAVersionThatWantsMoreWaits(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ functions, hosts, bookings string }{
		"a need":                    {`[{"name":"read","needs":["db","mail.send"]}]`, `[]`, `{}`},
		"a site":                    {`[{"name":"read","needs":["db","net"]}]`, `["weather.example"]`, `{}`},
		"a function":                {`[{"name":"read","needs":["db"]},{"name":"look","needs":[]}]`, `[]`, `{}`},
		"a change of data":          {`[{"name":"read","needs":["db"],"mutates":true}]`, `[]`, `{}`},
		"a booking nobody confirms": {reads, `[]`, booksNow},
		"a renamed function":        {`[{"name":"list","needs":["db"]}]`, `[]`, `{}`},
		"options nobody can read":   {reads, `[]`, `{"talk":{"confirm":"no"}}`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.version("v1", reads, `[]`, `{}`)
			link := e.publish("poll", "v1", readable("poll")).URL + "/"
			e.version("v2", c.functions, c.hosts, c.bookings)
			e.follow()
			e.follow()
			e.shows(link, "v1")
			if p := e.only(); p.Waiting != publish.WaitsRights || !slices.Equal(e.desk.asked, []string{"poll rights"}) {
				t.Fatalf("%+v %v", p, e.desk.asked)
			}
			if err := e.svc.SetAsk(t.Context(), "poll", false, "v2"); err != nil {
				t.Fatal(err)
			}
			e.follow()
			e.shows(link, "v1")

			e.version("v3", reads, `[]`, `{}`)
			e.follow()
			e.shows(link, "v3")
			if !slices.Equal(e.desk.settled, []string{"item-rights"}) {
				t.Fatal(e.desk.settled)
			}
		})
	}
}

func TestAFunctionMayNotTakeOverWhatAnotherOneMay(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.version("v1", `[{"name":"read","needs":["db"]},{"name":"write","needs":["mail.send"],"mutates":true}]`, `[]`, `{}`)
	link := e.publish("poll", "v1", readable("poll")).URL + "/"
	e.version("v2", `[{"name":"read","needs":["db"]},{"name":"write","needs":["db","mail.send"],"mutates":true}]`, `[]`, `{}`)
	e.follow()
	e.shows(link, "v1")
	if p := e.only(); len(p.NewNeeds) != 0 || !slices.Equal(p.NewFunctions, []string{"write"}) {
		t.Fatalf("%+v", p)
	}
}

func TestABookingThatStillAsksIsNothingNew(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.version("v1", reads, `[]`, asksTo)
	link := e.publish("poll", "v1", readable("poll")).URL + "/"
	e.version("v2", reads, `[]`, asksTo)
	e.follow()
	e.shows(link, "v2")
	e.version("v3", reads, `[]`, booksNow)
	e.follow()
	e.shows(link, "v2")
	if p := e.only(); !slices.Equal(p.NewUnasked, []string{"talk"}) || !slices.Equal(p.Unasked, []string{"talk"}) {
		t.Fatalf("%+v", p)
	}
}

func TestTheOwnerSeesEachUpdateWhenTheyWantTo(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.build("poll", "v1")
	link := e.publish("poll", "v1", readable("poll")).URL + "/"
	if err := e.svc.SetAsk(t.Context(), "poll", true, ""); err != nil {
		t.Fatal(err)
	}
	e.build("poll", "v2")
	e.follow()
	e.build("poll", "v3")
	e.follow()
	e.shows(link, "v1")
	if p := e.only(); !p.Ask || p.Waiting != publish.WaitsUpdate || !slices.Equal(e.desk.asked, []string{"poll update"}) {
		t.Fatalf("%+v %v", p, e.desk.asked)
	}
	for version, want := range map[string]error{"": publish.ErrWaiting, "v2": publish.ErrChanged} {
		if err := e.svc.SetAsk(t.Context(), "poll", false, version); !errors.Is(err, want) {
			t.Fatalf("%q: %v", version, err)
		}
		if p := e.only(); !p.Ask {
			t.Fatal("the switch went off while an update waits")
		}
	}
	e.shows(link, "v1")
	if err := e.svc.SetAsk(t.Context(), "poll", false, "v3"); err != nil {
		t.Fatal(err)
	}
	e.shows(link, "v3")
	if p := e.only(); p.Ask || p.Waiting != "" || !slices.Equal(e.desk.settled, []string{"item-update"}) {
		t.Fatalf("%+v %v", p, e.desk.settled)
	}
}

func TestPublishingKeepsTheChoiceAboutUpdates(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.build("poll", "v1")
	e.look("poll")
	yes := true
	if _, err := e.svc.Publish(t.Context(), "poll", "v1", true, &yes, readable("poll")); err != nil {
		t.Fatal(err)
	}
	e.build("poll", "v2")
	e.follow()
	e.publish("poll", "v2", nil)
	if p := e.only(); !p.Ask || p.Waiting != "" || !slices.Equal(e.desk.settled, []string{"item-update"}) {
		t.Fatalf("%+v %v", p, e.desk.settled)
	}
	e.build("poll", "v3")
	e.follow()
	if err := e.svc.Withdraw(t.Context(), "poll"); err != nil || len(e.desk.settled) != 2 {
		t.Fatal(err, e.desk.settled)
	}
	if err := e.svc.SetAsk(t.Context(), "poll", false, ""); !errors.Is(err, publish.ErrPrivate) {
		t.Fatal(err)
	}
	if err := e.svc.SetAsk(t.Context(), "none", false, ""); !errors.Is(err, publish.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestTheQuestionGoesWithTheFileOfThePage(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.version("v1", reads, `[]`, `{}`)
	e.publish("poll", "v1", readable("poll"))
	e.version("v2", reads, `[]`, booksNow)
	e.follow()
	pages := publicpage.New(publicpage.Options{Q: e.q, Kept: e.svc.Follow, Gone: e.svc.Gone})
	if err := pages.Keep(t.Context(), map[string]string{}); err != nil {
		t.Fatal(err)
	}
	if l, err := e.svc.List(t.Context()); err != nil || len(l.Pages) != 0 || !slices.Equal(e.desk.settled, []string{"item-rights"}) {
		t.Fatalf("%+v %v %v", l, err, e.desk.settled)
	}
}

func TestVisitorsBookByThePublishedOptions(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.version("v1", reads, `[]`, asksTo)
	e.publish("poll", "v1", nil)
	e.version("v2", reads, `[]`, booksNow)
	e.follow()
	if p, err := e.svc.Program(t.Context(), "poll"); err != nil || string(p.Bookings["talk"]) != asksTo[len(`{"talk":`):len(asksTo)-1] {
		t.Fatalf("%s %v", p.Bookings["talk"], err)
	}
}

func TestABrokenBuildLeavesThePageAsItIs(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.build("poll", "v1")
	link := e.publish("poll", "v1", readable("poll")).URL + "/"
	pages := publicpage.New(publicpage.Options{Q: e.q, Kept: e.svc.Follow})
	if err := pages.Keep(t.Context(), map[string]string{"poll": "does not build"}); err == nil {
		t.Fatal("the build should have failed")
	}
	e.shows(link, "v1")
	e.build("poll", "v2")
	_ = pages.Keep(t.Context(), map[string]string{"poll": "does not build"})
	e.shows(link, "v2")
}

func (e *env) fields(version, script string) {
	e.t.Helper()
	secret := int64(0)
	if len(publicpage.SecretKinds(script)) > 0 {
		secret = 1
	}
	err := e.q.PutPublicPage(e.t.Context(), db.PutPublicPageParams{
		Name: "poll", Version: version, Title: "Title " + version, Description: "About <it>", Functions: "[]", Bookings: "{}", Hosts: "[]",
		Shared: "[]", Browser: script, Server: "SERVER HALF", SecretFields: secret, BuiltAt: 1,
	})
	if err != nil {
		e.t.Fatal(err)
	}
}

func TestAVersionThatNewlyAsksForAPasswordOrACardWaitsOnce(t *testing.T) {
	t.Parallel()
	const password, card = `h("input",{type:"password"})`, `h("input",{autoComplete:"cc-number"})`
	e := newEnv(t)
	e.fields("v1", `h("input",{type:"text"})`)
	e.publish("poll", "v1", readable("poll"))
	online := func(want string) {
		t.Helper()
		e.follow()
		if n, err := e.q.PublishedState(t.Context(), "poll"); err != nil || n.Version != want {
			t.Fatalf("%s is online, not %s: %v", n.Version, want, err)
		}
	}

	e.fields("v2", password)
	online("v1")
	if p := e.only(); !p.NewSecret || p.Waiting != publish.WaitsRights || !slices.Equal(e.desk.asked, []string{"poll rights"}) {
		t.Fatalf("%+v %v", p, e.desk.asked)
	}
	if err := e.svc.SetAsk(t.Context(), "poll", false, "v2"); err != nil {
		t.Fatal(err)
	}
	online("v1")
	e.publish("poll", "v2", nil)
	if p := e.only(); p.NewSecret || p.Waiting != "" {
		t.Fatalf("%+v", p)
	}

	e.fields("v3", password+";more()")
	online("v3")
	e.fields("v4", password+card)
	online("v3")
	e.fields("v5", `h("p",{})`)
	online("v5")
	if p := e.only(); p.NewSecret || p.Waiting != "" {
		t.Fatalf("%+v", p)
	}
}

func TestTheListTellsWhatVisitorsCanDoNowApartFromTheWaitingVersion(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.version("v1", reads, `[]`, booksNow)
	e.publish("poll", "v1", nil)
	if err := e.svc.SetAsk(t.Context(), "poll", true, ""); err != nil {
		t.Fatal(err)
	}
	e.version("v2", `[]`, `[]`, `{}`)
	e.follow()
	p := e.only()
	if p.Waiting != publish.WaitsUpdate || len(p.Functions) != 0 || len(p.Unasked) != 0 {
		t.Fatalf("%+v", p)
	}
	if len(p.Accepted) == 0 || !slices.Equal(p.AcceptedUnasked, []string{"talk"}) {
		t.Fatalf("what visitors can do is missing: %+v", p)
	}
}
