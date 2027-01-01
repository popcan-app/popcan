package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/people"
	"github.com/popcan-app/popcan/internal/people/peopletest"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

type household struct {
	t     *testing.T
	a     *App
	h     http.Handler
	owner string
}

func newHousehold(t *testing.T) *household {
	t.Helper()
	made := &lateService{}
	a, err := Build(t.Context(), config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger(), func(a *App) { a.serverSide.people = made })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	made.Service = a.newPeople(peopletest.Apps{{ID: "films", Title: "Films", Works: true}, {ID: "notes", Title: "Notes"}}, nil)
	for _, id := range []string{"films", "notes"} {
		if err := a.Store.Q.ServerAppCreate(t.Context(), db.ServerAppCreateParams{ID: id, Title: id, State: "running"}); err != nil {
			t.Fatal(err)
		}
	}
	h := &household{t: t, a: a, h: a.Handler(), owner: apitest.SetUp(t, a.Store)}
	if err := a.Settings.Set(t.Context(), serverapps.Setting, "true"); err != nil {
		t.Fatal(err)
	}
	return h
}

type lateService struct{ people.Service }

func (h *household) ask(method, path, body string, cookies ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://localhost/api/v1"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set(api.CSRFHeader, "1")
	for i := 0; i < len(cookies); i += 2 {
		r.AddCookie(&http.Cookie{Name: cookies[i], Value: cookies[i+1]})
	}
	w := httptest.NewRecorder()
	h.h.ServeHTTP(w, r)
	return w
}

// askIn reads as a session, a member or, under the name "Bearer", a key.
func (h *household) askIn(ctx context.Context, path string, as ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(ctx, http.MethodGet, "http://localhost/api/v1"+path, nil)
	if as[0] == "Bearer" {
		r.Header.Set("Authorization", "Bearer "+as[1])
	} else {
		r.AddCookie(&http.Cookie{Name: as[0], Value: as[1]})
	}
	w := httptest.NewRecorder()
	h.h.ServeHTTP(w, r)
	return w
}

func (h *household) want(w *httptest.ResponseRecorder, code int, into any) {
	h.t.Helper()
	if w.Code != code {
		h.t.Fatalf("%d, want %d: %s", w.Code, code, w.Body)
	}
	if into != nil {
		if err := json.Unmarshal(w.Body.Bytes(), into); err != nil {
			h.t.Fatal(err)
		}
	}
}

func (h *household) asOwner(method, path, body string) *httptest.ResponseRecorder {
	return h.ask(method, path, body, api.SessionCookie, h.owner)
}

func (h *household) join(name string, apps string) (id, cookie string, key *peopletest.Key) {
	h.t.Helper()
	var inv people.PersonInvitation
	h.want(h.asOwner(http.MethodPost, "/people", `{"name":"`+name+`","apps":`+apps+`}`), http.StatusOK, &inv)
	var c people.PersonCeremony
	h.want(h.ask(http.MethodPost, "/me/invitation/begin", `{"token":"`+inv.Token+`"}`), http.StatusOK, &c)
	key = peopletest.NewKey(h.t)
	w := h.ask(http.MethodPost, "/me/invitation/finish", `{"ceremony":"`+c.Ceremony+`","response":`+string(key.Make(h.t, auth.RP{ID: "localhost", Origin: "http://localhost"}, c.Options))+`}`)
	h.want(w, http.StatusOK, nil)
	return inv.Person.ID, w.Result().Cookies()[0].Value, key
}

func TestAMemberNeverHasARightOfTheOwner(t *testing.T) {
	t.Parallel()
	h := newHousehold(t)
	mara, hers, _ := h.join("Mara", `["films"]`)
	theo, his, _ := h.join("Theo", `["films","notes"]`)
	h.want(h.asOwner(http.MethodPut, "/people/"+theo+"/logins/films", `{"login":"theo","password":"his own"}`), http.StatusNoContent, nil)
	stash, err := h.a.Surfaces.Stash.List(t.Context(), "", "", "", "", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range stash.Items {
		if strings.Contains(e.Name, "Theo") {
			t.Error("the owner's Stash lists the sign-in of a member")
		}
	}

	params := strings.NewReplacer("{id}", theo, "{app}", "films", "{name}", "x")
	tried := 0
	for path, item := range h.a.API.API.OpenAPI().Paths {
		ops := map[string]bool{http.MethodGet: item.Get != nil, http.MethodPost: item.Post != nil, http.MethodPut: item.Put != nil, http.MethodPatch: item.Patch != nil, http.MethodDelete: item.Delete != nil}
		for method, there := range ops {
			route := method + " " + path
			if !there || slices.Contains(memberRoutes, route) {
				continue
			}
			tried++
			at := strings.TrimPrefix(pathParam.ReplaceAllString(params.Replace(path), theo), "/api/v1")
			stranger, member := h.ask(method, at, "{}"), h.ask(method, at, "{}", api.MemberCookie, hers)
			if member.Code != stranger.Code || member.Code < 300 && !strings.HasSuffix(path, "/begin") && member.Body.String() != stranger.Body.String() {
				t.Errorf("%s: a member gets %d, a stranger %d", route, member.Code, stranger.Code)
			}
		}
	}
	if tried < 300 {
		t.Errorf("only %d tried", tried)
	}
	var left []people.Person
	h.want(h.asOwner(http.MethodGet, "/people", ""), http.StatusOK, &left)
	if len(left) != 2 || left[0].Passkeys != 1 || left[1].Passkeys != 1 {
		t.Fatalf("%+v", left)
	}

	h.want(h.ask(http.MethodPost, "/me/apps/films/login", "", api.MemberCookie, hers), http.StatusNotFound, nil)
	var card people.PersonLogin
	h.want(h.ask(http.MethodPost, "/me/apps/films/login", "", api.MemberCookie, his), http.StatusOK, &card)
	if card.Password != "his own" {
		t.Errorf("%+v", card)
	}
	var keys []people.MyPasskey
	h.want(h.ask(http.MethodGet, "/me/passkeys", "", api.MemberCookie, his), http.StatusOK, &keys)
	h.want(h.ask(http.MethodDelete, "/me/passkeys/"+keys[0].ID, "", api.MemberCookie, hers), http.StatusNotFound, nil)
	h.want(h.ask(http.MethodPatch, "/me/passkeys/"+keys[0].ID, `{"name":"x"}`, api.MemberCookie, hers), http.StatusNotFound, nil)
	var me people.Me
	h.want(h.ask(http.MethodGet, "/me", "", api.MemberCookie, hers), http.StatusOK, &me)
	if me.Person != mara || me.Host != "Owner" {
		t.Errorf("%+v", me)
	}
	h.want(h.ask(http.MethodGet, "/me", "", api.MemberCookie, hers, api.SessionCookie, h.owner), http.StatusForbidden, nil)
	h.want(h.ask(http.MethodGet, "/people", "", api.MemberCookie, hers, api.SessionCookie, hers), http.StatusUnauthorized, nil)

	h.want(h.asOwner(http.MethodDelete, "/people/"+mara, ""), http.StatusNoContent, nil)
	h.want(h.ask(http.MethodGet, "/me", "", api.MemberCookie, hers), http.StatusUnauthorized, nil)
	h.want(h.ask(http.MethodGet, "/me", "", api.MemberCookie, his), http.StatusOK, nil)
}

func TestTheSwitchClosesAMemberToo(t *testing.T) {
	t.Parallel()
	h := newHousehold(t)
	_, hers, key := h.join("Mara", `["films"]`)
	if err := h.a.Settings.Set(context.Background(), serverapps.Setting, "false"); err != nil {
		t.Fatal(err)
	}
	h.want(h.ask(http.MethodGet, "/me", "", api.MemberCookie, hers), http.StatusConflict, nil)
	h.want(h.ask(http.MethodPost, "/me/sign-in/begin", ""), http.StatusConflict, nil)
	h.want(h.ask(http.MethodPost, "/me/sign-in/finish", `{"ceremony":"","response":{}}`), http.StatusConflict, nil)
	if err := h.a.Settings.Set(context.Background(), serverapps.Setting, "true"); err != nil {
		t.Fatal(err)
	}
	var c people.PersonCeremony
	h.want(h.ask(http.MethodPost, "/me/sign-in/begin", ""), http.StatusOK, &c)
	in := h.ask(http.MethodPost, "/me/sign-in/finish", `{"ceremony":"`+c.Ceremony+`","response":`+string(key.Sign(t, auth.RP{ID: "localhost", Origin: "http://localhost"}, c.Options))+`}`)
	h.want(in, http.StatusOK, nil)
	if got := in.Result().Cookies(); len(got) != 1 || got[0].Name != api.MemberCookie || !strings.HasPrefix(got[0].Value, auth.MemberPrefix) {
		t.Fatalf("%+v", got)
	}
}

func TestASignInReplacesTheOneOfThisBrowser(t *testing.T) {
	t.Parallel()
	h := newHousehold(t)
	mara, before, key := h.join("Mara", `["films"]`)
	if err := h.a.Store.Q.DoorSessionCreate(t.Context(), db.DoorSessionCreateParams{Hash: "d", App: "films", MemberSession: sql.NullString{String: auth.HashToken(before), Valid: true}, Now: 1}); err != nil {
		t.Fatal(err)
	}
	signIn := func(cookies ...string) string {
		var c people.PersonCeremony
		h.want(h.ask(http.MethodPost, "/me/sign-in/begin", ""), http.StatusOK, &c)
		w := h.ask(http.MethodPost, "/me/sign-in/finish", `{"ceremony":"`+c.Ceremony+`","response":`+string(key.Sign(t, auth.RP{ID: "localhost", Origin: "http://localhost"}, c.Options))+`}`, cookies...)
		h.want(w, http.StatusOK, nil)
		return w.Result().Cookies()[0].Value
	}
	other := signIn()
	h.want(h.ask(http.MethodGet, "/me", "", api.MemberCookie, before), http.StatusOK, nil)
	after := signIn(api.MemberCookie, before)
	h.want(h.ask(http.MethodGet, "/me", "", api.MemberCookie, before), http.StatusUnauthorized, nil)
	if _, err := h.a.Store.Q.DoorSessionGet(t.Context(), db.DoorSessionGetParams{Hash: "d", App: "films"}); err == nil {
		t.Error("an app stays open for a sign-in that is over")
	}
	for _, token := range []string{other, after} {
		var me people.Me
		h.want(h.ask(http.MethodGet, "/me", "", api.MemberCookie, token), http.StatusOK, &me)
		if me.Person != mara {
			t.Errorf("%+v", me)
		}
	}
}

func TestTheSignInPageKnowsOfMembers(t *testing.T) {
	t.Parallel()
	h := newHousehold(t)
	members := func() bool {
		var state struct {
			Members bool `json:"members"`
		}
		h.want(h.ask(http.MethodGet, "/session", ""), http.StatusOK, &state)
		return state.Members
	}
	if members() {
		t.Error("nobody came yet")
	}
	_, hers, _ := h.join("Mara", `["films"]`)
	if !members() {
		t.Error("Mara needs a way in")
	}
	h.want(h.ask(http.MethodPost, "/me/passkeys/begin", `{"name":""}`, api.MemberCookie, hers), http.StatusOK, nil)
	if _, err := h.a.Store.DB.ExecContext(t.Context(), "UPDATE people_sessions SET created_at = created_at - 3600"); err != nil {
		t.Fatal(err)
	}
	h.want(h.ask(http.MethodPost, "/me/passkeys/begin", `{"name":""}`, api.MemberCookie, hers), http.StatusPreconditionRequired, nil)
	if err := h.a.Settings.Set(context.Background(), serverapps.Setting, "false"); err != nil {
		t.Fatal(err)
	}
	if members() {
		t.Error("the part is off")
	}
}
