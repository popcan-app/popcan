package appposts_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/auth"
)

const anna = auth.MemberPrefix + "anna"

type member struct{}

func (member) Member(_ context.Context, token string) (auth.Principal, error) {
	if token != anna {
		return auth.Principal{}, auth.ErrUnauthorized
	}
	return auth.Principal{Kind: auth.KindMember, Person: "p1"}, nil
}

type asked struct {
	appposts.Unbuilt
	err   error
	query appposts.Query
	in    appposts.ServerAppMessagesChange
	mine  []string
	app   string
	whose []string
}

func (a *asked) Whose(_ context.Context, id, person string) (appposts.AppPost, error) {
	a.whose = []string{id, person}
	return appposts.AppPost{}, a.err
}

func (a *asked) List(_ context.Context, q appposts.Query) (appposts.AppPostList, error) {
	a.query = q
	return appposts.AppPostList{Items: []appposts.AppPost{}}, a.err
}

func (a *asked) Change(_ context.Context, app string, in appposts.ServerAppMessagesChange) (appposts.ServerAppMessages, error) {
	a.app, a.in = app, in
	return appposts.ServerAppMessages{Place: in.Place, People: []appposts.AppPostReader{}}, a.err
}

func (a *asked) DeleteMine(_ context.Context, person, id string) error {
	a.mine = []string{person, id}
	return a.err
}

var (
	ownersCalls = []string{
		"GET /server-apps/shelf/messages", "PATCH /server-apps/shelf/messages", "POST /server-apps/shelf/messages/setup", "POST /server-apps/shelf/messages/try",
		"GET /app-posts", "GET /app-posts/a", "POST /app-posts/a/read", "DELETE /app-posts/a", "POST /app-posts/a/show", "POST /app-posts/a/whose",
	}
	membersCalls = []string{"GET /me/messages", "GET /me/messages/a", "POST /me/messages/a/read", "DELETE /me/messages/a"}
)

func TestTheOwnerAndAMemberEachReachTheirOwn(t *testing.T) {
	t.Parallel()
	e, on := apitest.New(t), true
	svc := &asked{}
	appposts.Register(e.API, svc, func(context.Context) bool { return on })
	e.API.SetMembers(member{})
	owner := e.Owner()
	ask := func(call, body, cookie, token string) *httptest.ResponseRecorder {
		method, path, _ := strings.Cut(call, " ")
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
	body := func(call string) string {
		if strings.HasSuffix(call, "/whose") {
			return `{"person":"p1"}`
		}
		return "{}"
	}
	svc.err = appposts.ErrNotBuilt
	for _, call := range slices.Concat(ownersCalls, membersCalls) {
		mine := slices.Contains(membersCalls, call)
		byOwner, byMember := http.StatusNotImplemented, http.StatusUnauthorized
		if mine {
			byOwner, byMember = http.StatusForbidden, http.StatusNotImplemented
		}
		for who, c := range map[string]struct {
			cookie, token string
			want          int
		}{"nobody": {"", "", http.StatusUnauthorized}, "the owner": {api.SessionCookie, owner, byOwner}, "a member": {api.MemberCookie, anna, byMember}} {
			if got := ask(call, body(call), c.cookie, c.token); got.Code != c.want {
				t.Errorf("%s as %s: %d, want %d: %s", call, who, got.Code, c.want, got.Body)
			}
		}
	}

	svc.err = nil
	if w := ask("GET /app-posts?app=shelf&day=2027-01-01&kind=mail&cursor=5:a", "", api.SessionCookie, owner); w.Code != http.StatusOK || svc.query != (appposts.Query{App: "shelf", Kind: appposts.Mail, Day: "2027-01-01", Cursor: "5:a", Limit: 50}) {
		t.Errorf("%d %+v", w.Code, svc.query)
	}
	if w := ask("GET /app-posts?day=today", "", api.SessionCookie, owner); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("a day in words: %d", w.Code)
	}
	if w := ask("PATCH /server-apps/shelf/messages", `{"place":"off"}`, api.SessionCookie, owner); w.Code != http.StatusOK || svc.app != "shelf" || svc.in.Place != appposts.Off || svc.in.People != nil {
		t.Errorf("%d %+v", w.Code, svc.in)
	}
	if w := ask("PATCH /server-apps/shelf/messages", `{"people":[]}`, api.SessionCookie, owner); w.Code != http.StatusOK || svc.in.People == nil || svc.in.Place != "" {
		t.Errorf("nobody at all: %d %+v", w.Code, svc.in)
	}
	if w := ask("POST /app-posts/a/whose", `{"person":"p1"}`, api.SessionCookie, owner); w.Code != http.StatusOK || !slices.Equal(svc.whose, []string{"a", "p1"}) {
		t.Errorf("%d %q", w.Code, svc.whose)
	}
	if w := ask("DELETE /me/messages/a", "", api.MemberCookie, anna); w.Code/100 != 2 || !slices.Equal(svc.mine, []string{"p1", "a"}) {
		t.Errorf("%d %v", w.Code, svc.mine)
	}
	for err, want := range map[error]int{
		appposts.ErrNotFound: http.StatusNotFound, appposts.ErrNoApp: http.StatusNotFound, appposts.ErrInvalid: http.StatusUnprocessableEntity,
		appposts.ErrNothing: http.StatusConflict, appposts.ErrElsewhere: http.StatusConflict, appposts.ErrBusy: http.StatusConflict,
		appposts.ErrDiskAway: http.StatusConflict, appposts.ErrNoData: http.StatusConflict,
	} {
		svc.err = err
		if w := ask("DELETE /me/messages/a", "", api.MemberCookie, anna); w.Code != want {
			t.Errorf("%v: %d", err, w.Code)
		}
	}
	on = false
	if w := ask("GET /app-posts", "", api.SessionCookie, owner); w.Code != http.StatusConflict {
		t.Errorf("while server apps are off: %d", w.Code)
	}
}
