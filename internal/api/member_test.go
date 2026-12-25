package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/auth"
)

type members map[string]auth.Principal

func (m members) Member(_ context.Context, token string) (auth.Principal, error) {
	p, ok := m[token]
	if !ok {
		return auth.Principal{}, auth.ErrUnauthorized
	}
	return p, nil
}

type whoOut struct {
	Body struct {
		Kind    string `json:"kind"`
		Person  string `json:"person"`
		Session string `json:"session"`
	}
}

func TestOnlyAMarkedOperationKnowsMembers(t *testing.T) {
	e := apitest.New(t)
	on := true
	who := func(ctx context.Context, _ *struct{}) (*whoOut, error) {
		p, _ := api.PrincipalFrom(ctx)
		out := &whoOut{}
		out.Body.Kind, out.Body.Person, out.Body.Session = p.Kind, p.Person, api.RequestFrom(ctx).Session
		return out, nil
	}
	op := func(id string) huma.Operation {
		return huma.Operation{OperationID: id, Method: http.MethodPost, Path: "/api/v1/" + id}
	}
	isOn := func(context.Context) bool { return on }
	api.Register(e.API, op("closed"), who)
	api.Register(e.API, api.Public(op("public")), who)
	api.Register(e.API, api.Scoped(op("scoped"), "wallet.read"), who)
	api.Register(e.API, api.Switched(api.Members(op("open")), isOn), who)
	api.Register(e.API, api.Switched(api.Public(op("switched")), isOn), who)
	owner := e.Owner()
	const anna, odd = auth.MemberPrefix + "anna", auth.MemberPrefix + "odd"
	ask := func(id string, secure bool, head bool, cookies map[string]string) (int, string) {
		scheme := "http"
		if secure {
			scheme = "https"
		}
		r := httptest.NewRequest(http.MethodPost, scheme+"://localhost/api/v1/"+id, nil)
		if head {
			r.Header.Set(api.CSRFHeader, "1")
		}
		for k, v := range cookies {
			r.AddCookie(&http.Cookie{Name: api.CookieName(k, secure), Value: v})
		}
		w := httptest.NewRecorder()
		e.API.Mux.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	member := map[string]string{api.MemberCookie: anna}
	if code, _ := ask("open", false, true, member); code != http.StatusUnauthorized {
		t.Fatalf("before anybody knows members: %d", code)
	}
	e.API.SetMembers(members{anna: {Kind: auth.KindMember, Person: "anna"}, odd: {Kind: "owner"}})
	for _, secure := range []bool{false, true} {
		if code, b := ask("open", secure, true, member); code != http.StatusOK || !strings.Contains(b, `"kind":"member","person":"anna","session":"`+anna) {
			t.Errorf("https %v: %d %s", secure, code, b)
		}
	}
	if code, _ := ask("open", false, false, member); code != http.StatusForbidden {
		t.Errorf("without the panel's header: %d", code)
	}
	if code, _ := ask("open", false, true, map[string]string{api.MemberCookie: odd}); code != http.StatusUnauthorized {
		t.Errorf("a member's token made somebody else: %d", code)
	}
	if code, b := ask("open", false, true, map[string]string{api.MemberCookie: anna, api.SessionCookie: owner}); code != http.StatusOK || !strings.Contains(b, `"kind":"owner","person":""`) {
		t.Errorf("with both cookies the owner counts: %d %s", code, b)
	}
	if code, b := ask("open", false, true, map[string]string{api.MemberCookie: anna, api.SessionCookie: "pcs_old"}); code != http.StatusOK || !strings.Contains(b, `"person":"anna"`) {
		t.Errorf("beside an old session of the owner: %d %s", code, b)
	}
	for _, id := range []string{"closed", "scoped"} {
		if code, _ := ask(id, false, true, member); code != http.StatusUnauthorized {
			t.Errorf("%s: %d", id, code)
		}
	}
	if code, b := ask("public", false, true, member); code != http.StatusOK || !strings.Contains(b, `"kind":""`) {
		t.Errorf("a member is nobody on a public operation: %d %s", code, b)
	}

	on = false
	for _, x := range []struct {
		id      string
		cookies map[string]string
	}{{"open", member}, {"open", map[string]string{api.SessionCookie: owner}}, {"switched", nil}} {
		if code, b := ask(x.id, false, true, x.cookies); code != http.StatusConflict || !strings.Contains(b, `"code":"off"`) {
			t.Errorf("%s while it is off: %d %s", x.id, code, b)
		}
	}
	if code, _ := ask("open", false, true, nil); code != http.StatusUnauthorized {
		t.Errorf("a stranger is told that it is off: %d", code)
	}
}
