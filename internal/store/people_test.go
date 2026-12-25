package store

import (
	"database/sql"
	"testing"

	"github.com/popcan-app/popcan/internal/store/db"
)

func person(t *testing.T, q *db.Queries, id string) {
	t.Helper()
	did(t, q.PersonCreate(t.Context(), db.PersonCreateParams{ID: id, Name: id, WebauthnID: []byte(id), CreatedAt: 1}))
}

func text(s string) sql.NullString { return sql.NullString{String: s, Valid: true} }

func TestAnInvitationWorksOnceAndANewOneEndsTheOld(t *testing.T) {
	t.Parallel()
	q, ctx := backupRows(t), t.Context()
	person(t, q, "anna")
	put := func(hash string, until int64) {
		did(t, q.PersonInvitePut(ctx, db.PersonInvitePutParams{Hash: hash, Person: "anna", ExpiresAt: until}))
	}
	take := func(hash string, now int64) (string, error) {
		return q.PersonInviteTake(ctx, db.PersonInviteTakeParams{Hash: hash, Now: now})
	}
	put("one", 100)
	put("two", 100)
	_, err := take("one", 10)
	none(t, err)
	_, err = take("two", 100)
	none(t, err)
	if who := must[string](t)(take("two", 99)); who != "anna" {
		t.Fatal(who)
	}
	_, err = take("two", 99)
	none(t, err)
	if open := must[[]db.PeopleInvite](t)(q.PersonInvites(ctx, 10)); len(open) != 0 {
		t.Fatalf("%+v", open)
	}
	put("three", 200)
	if open := must[[]db.PeopleInvite](t)(q.PersonInvites(ctx, 10)); len(open) != 1 || open[0].Hash != "three" {
		t.Fatalf("%+v", open)
	}
}

func TestAPersonReachesOnlyTheirOwnPasskeys(t *testing.T) {
	t.Parallel()
	q, ctx := backupRows(t), t.Context()
	n := must[int64](t)
	person(t, q, "anna")
	person(t, q, "ben")
	did(t, q.PersonPasskeyCreate(ctx, db.PersonPasskeyCreateParams{ID: "k", Person: "anna", Name: "Phone", Credential: "{}", CreatedAt: 1}))
	if n(q.PersonPasskeyRename(ctx, db.PersonPasskeyRenameParams{Name: "x", ID: "k", Person: "ben"})) != 0 || n(q.PersonPasskeyDelete(ctx, db.PersonPasskeyDeleteParams{ID: "k", Person: "ben"})) != 0 ||
		n(q.PersonPasskeyUsed(ctx, db.PersonPasskeyUsedParams{Credential: "x", LastUsedAt: 5, ID: "k", Person: "ben"})) != 0 {
		t.Fatal("somebody else's passkey was changed")
	}
	if n(q.PersonPasskeyUsed(ctx, db.PersonPasskeyUsedParams{Credential: "{}", LastUsedAt: 7, ID: "k", Person: "anna"})) != 1 {
		t.Fatal("not used")
	}
	if all := must[[]db.PersonPasskeysAllRow](t)(q.PersonPasskeysAll(ctx)); len(all) != 1 || all[0] != (db.PersonPasskeysAllRow{Person: "anna", Passkeys: 1, LastUsedAt: 7}) {
		t.Fatalf("%+v", all)
	}
	if p := must[db.Person](t)(q.PersonByHandle(ctx, []byte("ben"))); p.ID != "ben" {
		t.Fatalf("%+v", p)
	}
}

func TestTheDoorIsOpenOnlyAsLongAsTheSignInAndTheRight(t *testing.T) {
	t.Parallel()
	q, ctx := backupRows(t), t.Context()
	serverApp(t, q, "notes")
	serverApp(t, q, "photos")
	person(t, q, "anna")
	did(t, q.CreateSession(ctx, db.CreateSessionParams{TokenHash: "so", CreatedAt: 1, ExpiresAt: 100}))
	did(t, q.PersonSessionCreate(ctx, db.PersonSessionCreateParams{TokenHash: "sm", Person: "anna", CreatedAt: 1, ExpiresAt: 100}))
	did(t, q.PersonAppPut(ctx, db.PersonAppPutParams{Person: "anna", App: "notes"}))
	did(t, q.PersonAppPut(ctx, db.PersonAppPutParams{Person: "anna", App: "notes"}))
	member := func(session, app string, now int64) bool {
		return must[int64](t)(q.DoorMemberMay(ctx, db.DoorMemberMayParams{Session: session, App: app, Now: now})) == 1
	}
	owner := func(session, app string, now int64) bool {
		return must[int64](t)(q.DoorOwnerMay(ctx, db.DoorOwnerMayParams{Session: session, App: app, Now: now})) == 1
	}
	if !member("sm", "notes", 99) || member("sm", "photos", 99) || member("sm", "notes", 100) || member("so", "notes", 99) {
		t.Fatal("a member's right")
	}
	if !owner("so", "photos", 99) || owner("so", "photos", 100) || owner("so", "gone", 99) || owner("sm", "notes", 99) {
		t.Fatal("the owner's right")
	}

	for hash, s := range map[string][2]sql.NullString{"both": {text("so"), text("sm")}, "neither": {}} {
		if q.DoorSessionCreate(ctx, db.DoorSessionCreateParams{Hash: hash, App: "notes", OwnerSession: s[0], MemberSession: s[1], Now: 5}) == nil {
			t.Fatalf("a door session of %s", hash)
		}
	}
	did(t, q.DoorSessionCreate(ctx, db.DoorSessionCreateParams{Hash: "do", App: "photos", OwnerSession: text("so"), Now: 5}))
	did(t, q.DoorSessionCreate(ctx, db.DoorSessionCreateParams{Hash: "dm", App: "notes", MemberSession: text("sm"), Now: 5}))
	get := func(hash, app string, since int64) error {
		_, err := q.DoorSessionGet(ctx, db.DoorSessionGetParams{Hash: hash, App: app, Since: since})
		return err
	}
	did(t, get("dm", "notes", 4))
	none(t, get("dm", "photos", 4))
	none(t, get("dm", "notes", 5))
	must[int64](t)(q.PersonSessionDelete(ctx, "sm"))
	none(t, get("dm", "notes", 0))
	did(t, q.DeleteSession(ctx, "so"))
	none(t, get("do", "photos", 0))
}

func TestWhatGoesWithAPersonAndAnApp(t *testing.T) {
	t.Parallel()
	q, ctx := backupRows(t), t.Context()
	serverApp(t, q, "notes")
	person(t, q, "anna")
	did(t, q.PersonAppPut(ctx, db.PersonAppPutParams{Person: "anna", App: "notes"}))
	did(t, q.PersonSessionCreate(ctx, db.PersonSessionCreateParams{TokenHash: "sm", Person: "anna", CreatedAt: 1, ExpiresAt: 100}))
	if apps := must[[]db.ServerApp](t)(q.PersonApps(ctx, "anna")); len(apps) != 1 || apps[0].ID != "notes" {
		t.Fatalf("%+v", apps)
	}
	must[int64](t)(q.ServerAppDelete(ctx, "notes"))
	if all := must[[]db.PersonAppsAllRow](t)(q.PersonAppsAll(ctx)); len(all) != 0 {
		t.Fatalf("%+v", all)
	}
	must[int64](t)(q.PersonDelete(ctx, "anna"))
	_, err := q.PersonSessionGet(ctx, db.PersonSessionGetParams{TokenHash: "sm", Now: 5})
	none(t, err)
}
