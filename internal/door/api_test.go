package door_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/door/doortest"
)

const anna = auth.MemberPrefix + "anna"

type fakeService struct {
	names  doortest.Names
	rights *doortest.Rights
	last   door.Visitor
	page   string
}

func (f *fakeService) Enter(ctx context.Context, v door.Visitor, app, nonce string) (string, error) {
	f.last = v
	if err := f.rights.May(ctx, v, app); err != nil {
		return "", err
	}
	at, ok := f.names.Address(ctx, app)
	if !ok {
		return "", door.ErrNoAddress
	}
	return at + "/" + nonce, nil
}

func (f *fakeService) Open(ctx context.Context, v door.Visitor, app string, _, _ bool) (door.Opening, error) {
	f.last = v
	return door.Opening{}, f.rights.May(ctx, v, app)
}

func (f *fakeService) Member(_ context.Context, token string) (auth.Principal, error) {
	if token != anna {
		return auth.Principal{}, auth.ErrUnauthorized
	}
	return auth.Principal{Kind: auth.KindMember, Person: "p1"}, nil
}

func TestWhoGetsATicket(t *testing.T) {
	e := apitest.New(t)
	f := &fakeService{names: doortest.Names{Zone: "example.com"}, rights: &doortest.Rights{}}
	f.rights.Allow("p1", "notes", true)
	door.Register(e.API, f, func(context.Context) bool { return true })
	e.API.SetMembers(f)
	owner := e.Owner()
	nonce := strings.Repeat("n", 43)
	ask := func(cookie, token, app, nonce string) (int, string) {
		r := httptest.NewRequest(http.MethodPost, "http://localhost/api/v1/door/"+app+"/enter"+f.page, strings.NewReader(`{"nonce":"`+nonce+`"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(api.CSRFHeader, "1")
		r.AddCookie(&http.Cookie{Name: cookie, Value: token})
		w := httptest.NewRecorder()
		e.API.Mux.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	if code, b := ask(api.MemberCookie, anna, "notes", nonce); code != http.StatusOK || !strings.Contains(b, "https://notes.example.com/"+nonce) {
		t.Error(code, b)
	}
	if want := (door.Visitor{Session: auth.HashToken(anna), Person: "p1"}); f.last != want {
		t.Errorf("%+v", f.last)
	}
	if code, b := ask(api.MemberCookie, anna, "photos", nonce); code != http.StatusForbidden || !strings.Contains(b, `"code":"closed"`) {
		t.Error(code, b)
	}
	if code, b := ask(api.SessionCookie, owner, "photos", nonce); code != http.StatusOK {
		t.Error(code, b)
	}
	if want := (door.Visitor{Session: auth.HashToken(owner)}); f.last != want {
		t.Errorf("%+v", f.last)
	}
	if code, b := ask(api.SessionCookie, owner, "photos", nonce); code != http.StatusOK || !strings.Contains(b, "https://photos.example.com/") {
		t.Error(code, b)
	}
	f.page = "?page=more"
	if code, b := ask(api.SessionCookie, owner, "photos", nonce); code != http.StatusOK || !strings.Contains(b, "https://photos--more.example.com/") {
		t.Error("another page of the app", code, b)
	}
	f.page = ""
	f.names.Zone = ""
	if code, b := ask(api.SessionCookie, owner, "photos", nonce); code != http.StatusConflict || !strings.Contains(b, `"code":"address"`) {
		t.Error(code, b)
	}
	if code, _ := ask(api.SessionCookie, owner, "photos", "short"); code != http.StatusUnprocessableEntity {
		t.Error(code)
	}
}
