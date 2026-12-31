package store

import (
	"testing"

	"github.com/popcan-app/popcan/internal/store/db"
)

func TestTheKeyIsMadeOnce(t *testing.T) {
	t.Parallel()
	q, ctx, n := backupRows(t), t.Context(), must[int64](t)
	first := n(q.OIDCKeyPut(ctx, db.OIDCKeyPutParams{Key: []byte("a"), Salt: []byte("b"), Owner: "me", MadeAt: 1}))
	second := n(q.OIDCKeyPut(ctx, db.OIDCKeyPutParams{Key: []byte("x"), Salt: []byte("y"), Owner: "you", MadeAt: 2}))
	if k := must[db.OidcKey](t)(q.OIDCKeyGet(ctx)); first != 1 || second != 0 || k.Owner != "me" || string(k.Key) != "a" {
		t.Fatal(first, second, k)
	}
}

func TestALastingLoginIsGivenOutOnce(t *testing.T) {
	t.Parallel()
	q, ctx, n := backupRows(t), t.Context(), must[int64](t)
	person(t, q, "anna")
	if n(q.PersonNameTake(ctx, "anna")) != 1 || n(q.PersonNameTake(ctx, "anna")) != 0 {
		t.Fatal("given out twice")
	}
	set := func(login string) int64 {
		return n(q.PersonLastingLoginSet(ctx, db.PersonLastingLoginSetParams{Login: login, ID: "anna"}))
	}
	if set("anna") != 1 || set("other") != 0 {
		t.Fatal("a lasting login changed")
	}
	n(q.PersonDelete(ctx, "anna"))
	if n(q.PersonNameTake(ctx, "anna")) != 0 {
		t.Fatal("given out again")
	}
}

func TestALoginStaysJoinedUntilItIsAnother(t *testing.T) {
	t.Parallel()
	q, ctx, n := backupRows(t), t.Context(), must[int64](t)
	person(t, q, "anna")
	did(t, q.ServerAppCreate(ctx, db.ServerAppCreateParams{ID: "shelf", State: "running", Now: 1}))
	put := func(login, secret string) int64 {
		did(t, q.PersonLoginPut(ctx, db.PersonLoginPutParams{Person: "anna", App: "shelf", Login: login, Secret: secret}))
		return must[db.PeopleLogin](t)(q.PersonLoginGet(ctx, db.PersonLoginGetParams{Person: "anna", App: "shelf"})).GoodAt
	}
	if put("anna", "s1") != 0 {
		t.Fatal("joined by itself")
	}
	join := func(login string) int64 {
		return n(q.PersonLoginJoined(ctx, db.PersonLoginJoinedParams{Now: 10, Person: "anna", App: "shelf", Login: login}))
	}
	if join("ben") != 0 || join("anna") != 1 || put("anna", "s2") != 10 || put("maria", "s2") != 0 {
		t.Fatal("another password keeps it joined, another login does not")
	}
	join("maria")
	if n(q.PersonLoginsRestored(ctx, db.PersonLoginsRestoredParams{App: "shelf", Copied: 10})) != 0 || n(q.PersonLoginsRestored(ctx, db.PersonLoginsRestoredParams{App: "shelf", Copied: 9})) != 1 {
		t.Fatal("only what is younger than the copy is forgotten")
	}
}

func TestTheSignInOfAnAppRemembersItsFirstTime(t *testing.T) {
	t.Parallel()
	q, ctx, n := backupRows(t), t.Context(), must[int64](t)
	did(t, q.ServerAppCreate(ctx, db.ServerAppCreateParams{ID: "shelf", State: "running", Now: 1}))
	get := func() db.ServerAppSignIn { return must[db.ServerAppSignIn](t)(q.ServerAppSignInGet(ctx, "shelf")) }
	did(t, q.ServerAppSignInSeen(ctx, db.ServerAppSignInSeenParams{App: "shelf", Address: "http://a", Now: 2}))
	if s := get(); s.State != "" || s.Seen != "http://a" || s.BegunAt != 0 {
		t.Fatalf("%+v", s)
	}
	did(t, q.ServerAppSignInShut(ctx, db.ServerAppSignInShutParams{App: "shelf", Form: "/login", Now: 10}))
	n(q.ServerAppSignInOpen(ctx, db.ServerAppSignInOpenParams{App: "shelf", Address: "http://a", Now: 20}))
	did(t, q.ServerAppSignInShut(ctx, db.ServerAppSignInShutParams{App: "shelf", Form: "/in", Now: 30}))
	if s := get(); s.Open != 0 || s.State != "on" || s.BegunAt != 10 || s.OnAt != 20 || s.Form != "/in" || s.Seen != "http://a" {
		t.Fatalf("%+v", s)
	}
	did(t, q.ServerAppSignInState(ctx, db.ServerAppSignInStateParams{App: "shelf", State: "fails", Code: "who", Step: "signin", Now: 31}))
	n(q.ServerAppSignInTried(ctx, "shelf"))
	n(q.ServerAppSignInOpen(ctx, db.ServerAppSignInOpenParams{App: "shelf", Address: "http://b", Now: 40}))
	n(q.ServerAppSignInDone(ctx, db.ServerAppSignInDoneParams{App: "shelf", Done: "h"}))
	if s := get(); s.Open != 1 || s.Code != "" || s.Tries != 0 || s.OnAt != 20 || s.Address != "http://b" || s.Done != "h" {
		t.Fatalf("%+v", s)
	}
	n(q.ServerAppSignInRestored(ctx, db.ServerAppSignInRestoredParams{App: "shelf", Copied: 15}))
	if s := get(); s.Open != 0 || s.BegunAt != 10 || s.OnAt != 0 || s.Done != "" {
		t.Fatalf("a copy from before the first success: %+v", s)
	}
	n(q.ServerAppSignInAnew(ctx, db.ServerAppSignInAnewParams{App: "shelf", Now: 50}))
	if s := get(); s.State != "" || s.BegunAt != -1 || s.Seen != "http://a" {
		t.Fatalf("%+v", s)
	}
}

func TestOnlySettingsYoungerThanTheCopyAreForgotten(t *testing.T) {
	t.Parallel()
	q, ctx, n := backupRows(t), t.Context(), must[int64](t)
	did(t, q.ServerAppCreate(ctx, db.ServerAppCreateParams{ID: "shelf", State: "running", Now: 1}))
	put := func(name, state string, at int64) {
		did(t, q.ServerAppSettingPut(ctx, db.ServerAppSettingPutParams{App: "shelf", Name: name, State: state, Now: at}))
	}
	put("books", "wanted", 5)
	put("books", "done", 6)
	put("podcasts", "yours", 9)
	n(q.ServerAppSettingsRestored(ctx, db.ServerAppSettingsRestoredParams{App: "shelf", Copied: 6}))
	if all := must[[]db.ServerAppSetting](t)(q.ServerAppSettingsOf(ctx, "shelf")); len(all) != 1 || all[0].Name != "books" || all[0].State != "done" {
		t.Fatalf("%+v", all)
	}
	n(q.ServerAppDelete(ctx, "shelf"))
	if all := must[[]db.ServerAppSetting](t)(q.ServerAppSettingsOf(ctx, "shelf")); len(all) != 0 {
		t.Fatalf("%+v", all)
	}
}
