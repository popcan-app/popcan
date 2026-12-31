package store

import (
	"database/sql"
	"errors"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/store/db"
)

func serverApp(t *testing.T, q *db.Queries, id string) {
	t.Helper()
	did(t, q.ServerAppCreate(t.Context(), db.ServerAppCreateParams{ID: id, Title: id, Placement: 1, State: "draft", Now: 10}))
}

func none(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("%v, want no row", err)
	}
}

func TestAServerAppRunsOnlyAPlanTheOwnerApproved(t *testing.T) {
	t.Parallel()
	q, ctx := backupRows(t), t.Context()
	serverApp(t, q, "notes")
	n := must[int64](t)
	did(t, q.ServerAppPlanPut(ctx, db.ServerAppPlanPutParams{App: "notes", Hash: "h1", Plan: "{}", Tree: "t1", CreatedAt: 11}))
	change := db.ServerAppPlanSwitchParams{ID: "notes", Plan: "h1", Title: "Notes"}
	if n(q.ServerAppPlanSwitch(ctx, change)) != 0 {
		t.Fatal("a plan without a yes became the one that runs")
	}
	if n(q.ServerAppPlanAsk(ctx, db.ServerAppPlanAskParams{AskedAt: 12, AskedBy: "token:a", App: "notes", Hash: "h1"})) != 1 {
		t.Fatal("not asked")
	}
	if got := must[[]string](t)(q.ServerAppsAsked(ctx)); !slices.Equal(got, []string{"notes"}) {
		t.Fatal(got)
	}
	if n(q.ServerAppPlanApprove(ctx, db.ServerAppPlanApproveParams{ApprovedAt: 13, ApprovedBy: "owner", App: "notes", Hash: "h1"})) != 1 || n(q.ServerAppPlanSwitch(ctx, change)) != 1 {
		t.Fatal("an approved plan was refused")
	}
	if got := must[[]string](t)(q.ServerAppsAsked(ctx)); len(got) != 0 {
		t.Fatal(got)
	}
	did(t, q.ServerAppPlanPut(ctx, db.ServerAppPlanPutParams{App: "notes", Hash: "h2", Plan: "{}", Tree: "t2", CreatedAt: 14}))
	did(t, q.ServerAppPlanPut(ctx, db.ServerAppPlanPutParams{App: "notes", Hash: "h1", Plan: "{}", Tree: "t3", CreatedAt: 15}))
	if p := must[db.ServerAppPlan](t)(q.ServerAppPlanNewest(ctx, "notes")); p.Hash != "h1" || p.ApprovedAt != 13 || p.Tree != "t3" {
		t.Fatalf("the same plan saved again lost its yes: %+v", p)
	}
	if n(q.ServerAppPlanPrune(ctx, db.ServerAppPlanPruneParams{App: "notes", Before: 100})) != 1 {
		t.Fatal("the plan that runs must stay, the other go")
	}
	if a := must[db.ServerApp](t)(q.ServerAppGet(ctx, "notes")); a.Plan != "h1" || a.Title != "Notes" {
		t.Fatalf("%+v", a)
	}
}

func TestTheTimeOfAStateIsWhenItBegan(t *testing.T) {
	t.Parallel()
	q, ctx := backupRows(t), t.Context()
	serverApp(t, q, "notes")
	set := func(state, code string, now int64) db.ServerApp {
		must[int64](t)(q.ServerAppStateSet(ctx, db.ServerAppStateSetParams{ID: "notes", State: state, Code: code, Now: now}))
		return must[db.ServerApp](t)(q.ServerAppGet(ctx, "notes"))
	}
	if a := set("failing", "unhealthy", 20); a.Since != 20 {
		t.Fatalf("%+v", a)
	}
	if a := set("failing", "memory", 30); a.Since != 20 || a.Code != "memory" {
		t.Fatalf("%+v", a)
	}
}

func TestANameNeverGetsAnOldPlacementAgain(t *testing.T) {
	t.Parallel()
	q, ctx := backupRows(t), t.Context()
	for want := int64(1); want <= 3; want++ {
		got := must[int64](t)(q.ServerAppPlacementNext(ctx, "notes"))
		if got != want {
			t.Fatalf("%d, want %d", got, want)
		}
		serverApp(t, q, "notes")
		must[int64](t)(q.ServerAppDelete(ctx, "notes"))
	}
	if got := must[int64](t)(q.ServerAppPlacementNext(ctx, "photos")); got != 1 {
		t.Fatal(got)
	}
}

func TestAnAppKeepsItsRowWhileStashHasItsSecrets(t *testing.T) {
	t.Parallel()
	q, ctx := backupRows(t), t.Context()
	serverApp(t, q, "notes")
	did(t, q.PersonCreate(ctx, db.PersonCreateParams{ID: "p1", Name: "Anna", WebauthnID: []byte("1"), CreatedAt: 1}))
	did(t, q.ServerAppSecretPut(ctx, db.ServerAppSecretPutParams{App: "notes", Name: "KEY", Secret: "s1"}))
	did(t, q.ServerAppSecretPut(ctx, db.ServerAppSecretPutParams{App: "notes", Name: "KEY", Secret: "s2"}))
	if s := must[[]db.ServerAppSecret](t)(q.ServerAppSecrets(ctx, "notes")); len(s) != 1 || s[0].Secret != "s2" {
		t.Fatalf("%+v", s)
	}
	did(t, q.PersonLoginPut(ctx, db.PersonLoginPutParams{Person: "p1", App: "notes", Login: "anna", Secret: "s3"}))
	if _, err := q.ServerAppDelete(ctx, "notes"); err == nil {
		t.Fatal("secrets were left without an app")
	}
	must[int64](t)(q.ServerAppSecretDelete(ctx, db.ServerAppSecretDeleteParams{App: "notes", Name: "KEY"}))
	if _, err := q.ServerAppDelete(ctx, "notes"); err == nil {
		t.Fatal("a login was left without an app")
	}
	if _, err := q.PersonDelete(ctx, "p1"); err == nil {
		t.Fatal("a login was left without a person")
	}
	must[int64](t)(q.PersonLoginDelete(ctx, db.PersonLoginDeleteParams{Person: "p1", App: "notes"}))
	if must[int64](t)(q.ServerAppDelete(ctx, "notes")) != 1 || must[int64](t)(q.PersonDelete(ctx, "p1")) != 1 {
		t.Fatal("not deleted")
	}
}

func TestOneJobRunsForAThing(t *testing.T) {
	t.Parallel()
	q, ctx := backupRows(t), t.Context()
	n := must[int64](t)
	job := func(id, thing string, at int64) error {
		return q.ServerJobCreate(ctx, db.ServerJobCreateParams{ID: id, Thing: thing, Kind: "install", Step: "check", Data: "{}", Actor: "owner", StartedAt: at})
	}
	did(t, job("j1", "app:notes", 1))
	if job("j2", "app:notes", 2) == nil {
		t.Fatal("two jobs for one app")
	}
	did(t, job("j3", "app:photos", 3))
	if n(q.ServerJobStep(ctx, db.ServerJobStepParams{Step: "pull", Data: `{"a":1}`, ID: "j1"})) != 1 || n(q.ServerJobStop(ctx, "j1")) != 1 {
		t.Fatal("no step")
	}
	if all := must[[]db.ServerJob](t)(q.ServerJobsRunning(ctx)); len(all) != 2 || all[0].ID != "j1" || all[0].Step != "pull" || all[0].Stopping != 1 {
		t.Fatalf("%+v", all)
	}
	if n(q.ServerJobEnd(ctx, db.ServerJobEndParams{Status: "back", Code: "stopped", EndedAt: 5, ID: "j1"})) != 1 || n(q.ServerJobEnd(ctx, db.ServerJobEndParams{Status: "done", EndedAt: 6, ID: "j1"})) != 0 {
		t.Fatal("a job ends once")
	}
	if n(q.ServerJobStep(ctx, db.ServerJobStepParams{Step: "start", ID: "j1"})) != 0 {
		t.Fatal("a step after the end")
	}
	did(t, job("j4", "app:notes", 1))
	if j := must[db.ServerJob](t)(q.ServerJobLast(ctx, "app:notes")); j.ID != "j4" {
		t.Fatalf("%+v", j)
	}
	if n(q.ServerJobPrune(ctx, 100)) != 1 {
		t.Fatal("only what ended goes")
	}
	_, err := q.ServerJobGet(ctx, "j1")
	none(t, err)
}

func TestWhatAnAppHasAtHome(t *testing.T) {
	t.Parallel()
	q, ctx := backupRows(t), t.Context()
	n := must[int64](t)
	serverApp(t, q, "notes")
	serverApp(t, q, "wiki")
	if n(q.ServerAppPortSet(ctx, db.ServerAppPortSetParams{Port: 8100, ID: "notes"})) != 1 || n(q.ServerAppPortSet(ctx, db.ServerAppPortSetParams{Port: 8101, ID: "notes"})) != 0 {
		t.Fatal("an app does not keep its first port")
	}
	if _, err := q.ServerAppPortSet(ctx, db.ServerAppPortSetParams{Port: 8100, ID: "wiki"}); err == nil {
		t.Fatal("two apps have one port")
	}
	if n(q.ServerAppCardSeen(ctx, db.ServerAppCardSeenParams{Now: 20, ID: "notes"})) != 1 || n(q.ServerAppCardSeen(ctx, db.ServerAppCardSeenParams{Now: 21, ID: "notes"})) != 0 {
		t.Fatal("the first look is not kept")
	}
	n(q.ServerAppInnerHostSet(ctx, db.ServerAppInnerHostSetParams{InnerHost: "localhost", ID: "notes"}))
	n(q.ServerAppAddressSet(ctx, db.ServerAppAddressSetParams{Address: "http://192.0.2.1:8100", ID: "notes"}))
	if a := must[db.ServerApp](t)(q.ServerAppGet(ctx, "notes")); a.Port != 8100 || a.CardSeenAt != 20 || a.InnerHost != "localhost" || a.Address != "http://192.0.2.1:8100" {
		t.Fatalf("%+v", a)
	}
	page := func(app, service string, port int64) error {
		return q.ServerAppPagePortPut(ctx, db.ServerAppPagePortPutParams{App: app, Service: service, Port: port})
	}
	if page("notes", "feeds", 8101) != nil || page("wiki", "feeds", 8101) == nil || page("notes", "feeds", 8102) == nil {
		t.Fatal("a page has one port, and a port one page")
	}
	if n(q.ServerAppStepsSeen(ctx, db.ServerAppStepsSeenParams{Now: 20, ID: "notes"})) != 1 || n(q.ServerAppStepsSeen(ctx, db.ServerAppStepsSeenParams{Now: 21, ID: "notes"})) != 0 {
		t.Fatal("the first close is not kept")
	}
	for _, name := range []string{"sid", "sid", "auth", "more"} {
		n(q.DoorCookieAdd(ctx, db.DoorCookieAddParams{App: "notes", Name: name, Most: 2}))
	}
	n(q.DoorCookieAdd(ctx, db.DoorCookieAddParams{App: "wiki", Name: "other", Most: 2}))
	if got := must[[]string](t)(q.DoorCookies(ctx, "notes")); !slices.Equal(got, []string{"auth", "sid"}) {
		t.Fatal(got)
	}
	n(q.ServerAppDelete(ctx, "notes"))
	if got := must[[]string](t)(q.DoorCookies(ctx, "notes")); len(got) != 0 {
		t.Fatal(got)
	}
	if n(q.ServerAppPortSet(ctx, db.ServerAppPortSetParams{Port: 8100, ID: "wiki"})) != 1 {
		t.Fatal("the port of an app that is gone stays taken")
	}
	if len(must[[]db.ServerAppPagePort](t)(q.ServerAppPagePorts(ctx))) != 0 || page("wiki", "feeds", 8101) != nil {
		t.Fatal("the port of a page of an app that is gone stays taken")
	}
	if a, b := must[string](t)(q.DoorKey(ctx, "first")), must[string](t)(q.DoorKey(ctx, "second")); a != "first" || b != "first" {
		t.Fatal("the key of the door changes")
	}
}
