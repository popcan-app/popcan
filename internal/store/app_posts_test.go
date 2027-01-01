package store

import (
	"math"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/store/db"
)

func postRows(t *testing.T) (*db.Queries, func(id, kind, who, address string, at int64)) {
	t.Helper()
	q, ctx := backupRows(t), t.Context()
	person(t, q, "anna")
	person(t, q, "ben")
	serverApp(t, q, "notes")
	serverApp(t, q, "shelf")
	did(t, q.PersonAppPut(ctx, db.PersonAppPutParams{Person: "ben", App: "notes"}))
	return q, func(id, kind, who, address string, at int64) {
		did(t, q.AppPostAdd(ctx, db.AppPostAddParams{ID: id, App: "notes", Kind: kind, Person: who, Address: address, Title: id, Hash: "h-" + id, At: at}))
	}
}

func idsOf(all []db.AppPost) []string {
	out := []string{}
	for _, p := range all {
		out = append(out, p.ID)
	}
	return out
}

func TestEachSeesOnlyTheirOwnPosts(t *testing.T) {
	t.Parallel()
	q, add := postRows(t)
	ctx, n := t.Context(), must[int64](t)
	add("owners", "message", "", "", 10)
	add("bens-message", "message", "ben", "", 11)
	add("bens-mail", "mail", "ben", "ben@example.com", 12)
	add("strangers", "mail", "?", "martin@example.com", 13)
	add("annas-mail", "mail", "anna", "anna@example.com", 14)
	all := db.AppPostsForOwnerParams{UntilAt: 100, BeforeAt: math.MaxInt64, Lim: 10}
	if got := idsOf(must[[]db.AppPost](t)(q.AppPostsForOwner(ctx, all))); !slices.Equal(got, []string{"annas-mail", "strangers", "bens-mail", "owners"}) {
		t.Errorf("the owner: %v", got)
	}
	_, err := q.AppPostForOwner(ctx, "bens-message")
	none(t, err)
	page := db.AppPostsForPersonParams{Person: "ben", BeforeAt: math.MaxInt64, Lim: 10}
	if got := idsOf(must[[]db.AppPost](t)(q.AppPostsForPerson(ctx, page))); !slices.Equal(got, []string{"bens-mail", "bens-message"}) {
		t.Errorf("Ben: %v", got)
	}
	_, err = q.AppPostForPerson(ctx, db.AppPostForPersonParams{ID: "owners", Person: "ben"})
	none(t, err)
	// Anna may not use the app.
	_, err = q.AppPostForPerson(ctx, db.AppPostForPersonParams{ID: "annas-mail", Person: "anna"})
	none(t, err)
	page.Person = "anna"
	if got := must[[]db.AppPost](t)(q.AppPostsForPerson(ctx, page)); len(got) != 0 {
		t.Errorf("Anna: %v", idsOf(got))
	}
	if n(q.AppPostRead(ctx, db.AppPostReadParams{Now: 20, ID: "owners", Person: "ben"})) != 0 || n(q.AppPostShown(ctx, db.AppPostShownParams{Now: 20, ID: "bens-message"})) != 0 {
		t.Error("somebody else's was changed")
	}
	if n(q.AppPostShown(ctx, db.AppPostShownParams{Now: 20, ID: "bens-mail"})) != 1 {
		t.Error("the owner did not open it")
	}
	if n(q.AppPostsWhose(ctx, db.AppPostsWhoseParams{Person: "ben", App: "notes", Address: "martin@example.com"})) != 1 || n(q.AppPostsWhose(ctx, db.AppPostsWhoseParams{Person: "", App: "notes", Address: "ben@example.com"})) != 0 {
		t.Error("only a mail of nobody can be given to somebody")
	}
}

func TestPostsGoWithTheirPersonAndTheirApp(t *testing.T) {
	t.Parallel()
	q, add := postRows(t)
	ctx, n := t.Context(), must[int64](t)
	add("owners", "message", "", "", 10)
	add("bens", "mail", "ben", "ben@example.com", 11)
	did(t, q.AppPostReaderAdd(ctx, db.AppPostReaderAddParams{App: "notes"}))
	did(t, q.AppPostReaderAdd(ctx, db.AppPostReaderAddParams{App: "notes", Person: "ben"}))
	did(t, q.AppPostAddressPut(ctx, db.AppPostAddressPutParams{App: "notes", Address: "b@example.com", Person: "ben"}))
	n(q.PersonDelete(ctx, "ben"))
	rest := db.AppPostsForOwnerParams{UntilAt: 100, BeforeAt: math.MaxInt64, Lim: 10}
	if got := idsOf(must[[]db.AppPost](t)(q.AppPostsForOwner(ctx, rest))); !slices.Equal(got, []string{"owners"}) {
		t.Errorf("%v", got)
	}
	if got := must[[]string](t)(q.AppPostReaders(ctx, "notes")); !slices.Equal(got, []string{""}) {
		t.Errorf("%q", got)
	}
	if got := must[[]db.AppPostAddress](t)(q.AppPostAddresses(ctx, "notes")); len(got) != 0 {
		t.Errorf("%v", got)
	}
	if err := q.AppPostAdd(ctx, db.AppPostAddParams{ID: "x", App: "gone", Kind: "mail", Hash: "h", At: 1}); err == nil {
		t.Error("a post of an app that is not there")
	}
	if err := q.AppPostAdd(ctx, db.AppPostAddParams{ID: "x", App: "notes", Kind: "message", Person: "?", Hash: "h", At: 1}); err == nil {
		t.Error("a message for nobody")
	}
	for id, key := range map[string]string{"row": "server:notes", "other": "server:notes2"} {
		did(t, q.InboxInsert(ctx, db.InboxInsertParams{ID: id, Kind: "message", Source: "app", SenderKey: key, Ref: "2027-01-01", Options: "[]", Actions: "[]", Thread: "[]", Status: "open", CreatedAt: 10}))
		did(t, q.InboxPostsNote(ctx, db.InboxPostsNoteParams{Posts: "{}", ID: id}))
	}
	n(q.ServerAppDelete(ctx, "notes"))
	if got := must[[]db.InboxItem](t)(q.InboxPostsUnread(ctx)); len(got) != 1 || got[0].ID != "other" {
		t.Errorf("rows of an app that is gone: %+v", got)
	}
	if got := must[[]db.AppPost](t)(q.AppPostsForOwner(ctx, rest)); len(got) != 0 {
		t.Errorf("%v", idsOf(got))
	}
}

func TestPostsAreCountedAndTidied(t *testing.T) {
	t.Parallel()
	q, add := postRows(t)
	ctx, n := t.Context(), must[int64](t)
	add("a", "message", "", "", 10)
	n(q.AppPostRead(ctx, db.AppPostReadParams{Now: 11, ID: "a"}))
	again := func(hash, who string, since int64) int {
		return len(must[[]string](t)(q.AppPostAgain(ctx, db.AppPostAgainParams{Now: 20, App: "notes", Hash: hash, Person: who, Since: since})))
	}
	if again("h-a", "", 10) != 0 || again("h-b", "", 5) != 0 || again("h-a", "ben", 5) != 0 || again("h-a", "", 5) != 1 {
		t.Error("the same is what has the same words for the same person a moment ago")
	}
	if p := must[db.AppPost](t)(q.AppPostForOwner(ctx, "a")); p.Times != 2 || p.At != 20 || p.ReadAt != 0 {
		t.Errorf("%+v", p)
	}
	add("s", "mail", "?", "m@example.com", 21)
	add("bens", "mail", "ben", "", 16)
	add("b", "message", "", "", 22)
	add("c", "message", "", "", 23)
	if n(q.AppPostsOld(ctx, db.AppPostsOldParams{Before: 15, UnknownBefore: 22})) != 1 || n(q.AppPostsMany(ctx, db.AppPostsManyParams{App: "notes", Keep: 2})) != 1 {
		t.Error("the wrong number went")
	}
	_, err := q.AppPostForOwner(ctx, "a")
	none(t, err)
	if got := must[[]db.AppPost](t)(q.AppPostsForPerson(ctx, db.AppPostsForPersonParams{Person: "ben", BeforeAt: math.MaxInt64, Lim: 10})); !slices.Equal(idsOf(got), []string{"bens"}) {
		t.Errorf("many for the owner took one of Ben: %v", idsOf(got))
	}
	for _, c := range []db.AppPostCountParams{{App: "notes", Hour: 5, Kept: 1}, {App: "notes", Hour: 5, LeftOut: 2}, {App: "notes", Hour: 6, Kept: 4}, {App: "shelf", Hour: 5, Kept: 9}} {
		did(t, q.AppPostCount(ctx, c))
	}
	if c := must[db.AppPostCountedRow](t)(q.AppPostCounted(ctx, db.AppPostCountedParams{App: "notes", FromHour: 5, UntilHour: 7})); c.Kept != 5 || c.LeftOut != 2 {
		t.Errorf("%+v", c)
	}
	if c := must[db.AppPostCountedRow](t)(q.AppPostCounted(ctx, db.AppPostCountedParams{App: "notes", FromHour: 90, UntilHour: 91})); c.Kept != 0 {
		t.Errorf("%+v", c)
	}
}

func TestAWayWorksOnceSomethingCame(t *testing.T) {
	t.Parallel()
	q, _ := postRows(t)
	ctx := t.Context()
	set := func(kind, state string, tried int64) {
		did(t, q.AppPostWayPut(ctx, db.AppPostWayPutParams{App: "notes", Kind: kind, State: state, TriedAt: tried}))
	}
	set("mail", "failed", 5)
	set("mail", "waiting", 0)
	set("message", "yours", 0)
	for _, kind := range []string{"mail", "message"} {
		did(t, q.AppPostWayCame(ctx, db.AppPostWayCameParams{App: "notes", Kind: kind, Now: 9}))
	}
	ways := must[[]db.AppPostWay](t)(q.AppPostWays(ctx, "notes"))
	if len(ways) != 2 || ways[0].State != "working" || ways[0].TriedAt != 5 || ways[0].CameAt != 9 || ways[1].State != "yours" || ways[1].CameAt != 9 {
		t.Errorf("%+v", ways)
	}
}

func TestTheRowOfADayIsUnreadAgain(t *testing.T) {
	t.Parallel()
	q := backupRows(t)
	ctx := t.Context()
	did(t, q.InboxInsert(ctx, db.InboxInsertParams{ID: "i", Kind: "message", Source: "app", Sender: "Notes", SenderKey: "server:notes", Ref: "2027-01-01", Title: "1", Options: "[]", Actions: "[]", Thread: "[]", Status: "open", CreatedAt: 1, Push: "app"}))
	did(t, q.InboxMarkRead(ctx, db.InboxMarkReadParams{ReadAt: 2, ID: "i"}))
	of := db.InboxPostsOpenParams{SenderKey: "server:notes", Ref: "2027-01-01"}
	did(t, q.InboxPostsPut(ctx, db.InboxPostsPutParams{ID: "i", Title: "2", Posts: "{}", CreatedAt: 3}))
	if r := must[db.InboxItem](t)(q.InboxPostsOpen(ctx, of)); r.ReadAt != 0 || r.Title != "2" || r.CreatedAt != 3 || r.Push != "app" || r.Posts != "{}" {
		t.Errorf("%+v", r)
	}
	of.Ref = "2027-01-02"
	_, err := q.InboxPostsOpen(ctx, of)
	none(t, err)
}
