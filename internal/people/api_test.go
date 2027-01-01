package people_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/people"
)

const anna = auth.MemberPrefix + "anna"

type fakeService struct {
	people.Service
	out string
}

func (f *fakeService) Member(_ context.Context, token string) (auth.Principal, error) {
	if token != anna {
		return auth.Principal{}, auth.ErrUnauthorized
	}
	return auth.Principal{Kind: auth.KindMember, Person: "p1"}, nil
}

func (f *fakeService) List(context.Context) ([]people.Person, error) { return []people.Person{}, nil }

func (f *fakeService) Invite(_ context.Context, in people.PersonInput, apps []string) (people.PersonInvitation, error) {
	return people.PersonInvitation{Person: people.Person{ID: "p1", Name: in.Name, Apps: apps, Accounts: []people.PersonAccount{}}, Token: "t"}, nil
}

func (f *fakeService) FinishInvite(context.Context, people.Visitor, string, json.RawMessage) (people.Signed, error) {
	return people.Signed{Token: anna, Expires: time.Now().Add(time.Hour)}, nil
}

func (f *fakeService) Login(_ context.Context, person, app string) (people.PersonLogin, error) {
	return people.PersonLogin{Login: person + "@" + app, Password: "x"}, nil
}

func (f *fakeService) Update(_ context.Context, id string, in people.PersonInput) (people.Person, error) {
	return people.Person{ID: id, Name: in.Name, Apps: []string{}, Accounts: []people.PersonAccount{}}, nil
}

func (f *fakeService) SetLogin(_ context.Context, id, app string, in people.PersonLogin) error {
	f.out = id + " " + app + " " + in.Login
	return nil
}

func (f *fakeService) RenamePasskey(_ context.Context, person, id, name string) error {
	f.out = person + " " + id + " " + name
	return nil
}

func (f *fakeService) DeletePasskey(context.Context, string, string, string) error {
	return people.ErrLast
}

func (f *fakeService) SignOutMe(_ context.Context, token string) error {
	f.out = token
	return nil
}

func TestTheOwnerAndTheMembersEachHaveTheirOwn(t *testing.T) {
	e, f := apitest.New(t), &fakeService{}
	recent := error(nil)
	people.Register(e.API, f, func(context.Context) bool { return true }, func(context.Context) error { return recent })
	e.API.SetMembers(f)
	owner := e.Owner()
	ask := func(cookie, token, method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://localhost/api/v1"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(api.CSRFHeader, "1")
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: cookie, Value: token})
		}
		w := httptest.NewRecorder()
		e.API.Mux.ServeHTTP(w, r)
		return w
	}
	want := func(w *httptest.ResponseRecorder, code int, says string) {
		t.Helper()
		if w.Code != code || !strings.Contains(w.Body.String(), says) {
			t.Errorf("%d %s, want %d %s", w.Code, w.Body, code, says)
		}
	}
	want(ask(api.SessionCookie, owner, http.MethodGet, "/people", ""), http.StatusOK, "[]")
	want(ask(api.MemberCookie, anna, http.MethodGet, "/people", ""), http.StatusUnauthorized, "")
	want(ask(api.SessionCookie, owner, http.MethodPost, "/people", `{"name":"Anna","apps":["notes"]}`), http.StatusOK, `"notes"`)
	want(ask(api.SessionCookie, owner, http.MethodPatch, "/people/p1", `{"name":"Ann"}`), http.StatusOK, `"id":"p1","name":"Ann"`)
	want(ask(api.SessionCookie, owner, http.MethodPut, "/people/p1/logins/notes", `{"login":"ann","password":"x"}`), http.StatusNoContent, "")
	if f.out != "p1 notes ann" {
		t.Error(f.out)
	}
	want(ask(api.MemberCookie, anna, http.MethodPatch, "/me/passkeys/k", `{"name":"Phone"}`), http.StatusNoContent, "")
	if f.out != "p1 k Phone" {
		t.Error(f.out)
	}
	recent = huma.NewError(http.StatusPreconditionRequired, "sign in again")
	for _, x := range [][2]string{{http.MethodPost, "/people"}, {http.MethodPost, "/people/p1/invitation"}, {http.MethodDelete, "/people/p1"}} {
		want(ask(api.SessionCookie, owner, x[0], x[1], `{"name":"Anna","apps":[]}`), http.StatusPreconditionRequired, "")
	}

	want(ask(api.MemberCookie, anna, http.MethodPost, "/me/apps/notes/login", ""), http.StatusOK, "p1@notes")
	want(ask(api.SessionCookie, owner, http.MethodPost, "/me/apps/notes/login", ""), http.StatusForbidden, `"code":"owner"`)
	want(ask(api.MemberCookie, anna, http.MethodDelete, "/me/passkeys/k", ""), http.StatusConflict, `"code":"last"`)

	in := ask("", "", http.MethodPost, "/me/invitation/finish", `{"ceremony":"c","response":{}}`)
	want(in, http.StatusOK, "true")
	if c := in.Result().Cookies(); len(c) != 1 || c[0].Name != api.MemberCookie || c[0].Value != anna || !c[0].HttpOnly || c[0].SameSite != http.SameSiteStrictMode || c[0].MaxAge < 3500 {
		t.Errorf("%+v", c)
	}
	if strings.Contains(in.Body.String(), anna) {
		t.Error("the token is in the answer")
	}
	out := ask(api.MemberCookie, anna, http.MethodDelete, "/me", "")
	want(out, http.StatusOK, "true")
	if c := out.Result().Cookies(); f.out != anna || len(c) != 1 || c[0].MaxAge >= 0 {
		t.Errorf("%s %+v", f.out, c)
	}
}
