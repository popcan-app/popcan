package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/store"
)

// memberRoutes are all a member of the household gets into. A new route starts closed: it stands in neither list and
// must answer a member as it answers a stranger.
var memberRoutes = []string{
	"DELETE /api/v1/me", "DELETE /api/v1/me/apps/{app}/keys/{id}", "DELETE /api/v1/me/messages/{id}", "DELETE /api/v1/me/passkeys/{id}", "DELETE /api/v1/me/sessions", "GET /api/v1/me", "GET /api/v1/me/apps", "GET /api/v1/me/apps/{app}/keys", "GET /api/v1/me/messages", "GET /api/v1/me/messages/{id}", "GET /api/v1/me/passkeys", "GET /api/v1/me/sessions",
	"PATCH /api/v1/me/passkeys/{id}", "POST /api/v1/door/{app}/enter", "POST /api/v1/door/{app}/open", "POST /api/v1/me/apps/{app}/keys", "POST /api/v1/me/apps/{app}/login",
	"POST /api/v1/me/messages/{id}/read", "POST /api/v1/me/passkeys/begin", "POST /api/v1/me/passkeys/finish",
}

type oneMember string

func (m oneMember) Member(_ context.Context, token string) (auth.Principal, error) {
	if token != string(m) {
		return auth.Principal{}, auth.ErrUnauthorized
	}
	return auth.Principal{Kind: auth.KindMember, Person: "p1"}, nil
}

func TestAMemberReachesOnlyWhatIsListed(t *testing.T) {
	t.Parallel()
	a, err := Build(t.Context(), config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	owner := apitest.SetUp(t, a.Store)
	token := auth.MemberPrefix + strings.Repeat("a", 43)
	a.API.SetMembers(oneMember(token))
	ask := func(route, host string, head map[string]string, cookies ...string) int {
		method, path, ok := strings.Cut(route, " ")
		if !ok {
			method, path = http.MethodPost, route
		}
		r := httptest.NewRequest(method, "http://"+host+pathParam.ReplaceAllString(path, "1"), strings.NewReader("{}"))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(api.CSRFHeader, "1")
		for k, v := range head {
			r.Header.Set(k, v)
		}
		for i := 0; i < len(cookies); i += 2 {
			r.AddCookie(&http.Cookie{Name: cookies[i], Value: cookies[i+1]})
		}
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, r)
		return w.Code
	}

	names := map[string]string{}
	for path, item := range a.API.API.OpenAPI().Paths {
		for method, op := range map[string]*huma.Operation{
			http.MethodGet: item.Get, http.MethodPost: item.Post, http.MethodPut: item.Put, http.MethodPatch: item.Patch, http.MethodDelete: item.Delete,
		} {
			if op != nil {
				names[method+" "+path] = op.OperationID
			}
		}
	}
	routes := a.API.Mux.Patterns()
	for route := range names {
		if !slices.Contains(routes, route) {
			t.Errorf("%s is an operation and no route", route)
		}
	}
	// Whoever asks gets these, and a member no more of them than a stranger.
	open := []string{
		"GET /api/openapi-3.0.json", "GET /api/openapi-3.0.yaml", "GET /api/openapi.json", "GET /api/openapi.yaml", "GET /api/schemas/{schema}",
		"GET /api/v1/help/screen", "GET /api/v1/hooks/numbers/{hook}", "GET /oauth/mcp-client.json", "POST /api/v1/hooks/numbers/{hook}",
	}
	var in []string
	raw := 0
	for _, route := range routes {
		name := names[route]
		if name == "" {
			raw++
		}
		stranger := ask(route, "localhost", nil)
		if !slices.Contains(openOperations, name) && !slices.Contains(open, route) && stranger != http.StatusUnauthorized {
			t.Errorf("%s answers a stranger %d", route, stranger)
		}
		if code := ask(route, "localhost", nil, api.MemberCookie, token); code != stranger {
			in = append(in, route)
		}
		for what, code := range map[string]int{
			"as a bearer":               ask(route, "localhost", map[string]string{"Authorization": "Bearer " + token}),
			"in the owner's cookie":     ask(route, "localhost", nil, api.SessionCookie, token),
			"of nobody":                 ask(route, "localhost", nil, api.MemberCookie, token+"x"),
			"of the owner as a member":  ask(route, "localhost", nil, api.MemberCookie, owner),
			"beside a bad bearer token": ask(route, "localhost", map[string]string{"Authorization": "Bearer pc_x"}, api.MemberCookie, token),
		} {
			if code != stranger {
				t.Errorf("%s, a token %s: %d, a stranger gets %d", route, what, code, stranger)
			}
		}
	}
	slices.Sort(in)
	if !slices.Equal(in, memberRoutes) {
		t.Errorf("a member gets into\n%s", strings.Join(in, "\n"))
	}
	if len(routes) < 300 || raw < 20 {
		t.Errorf("only %d routes, %d of them raw", len(routes), raw)
	}

	if code := ask("GET /api/v1/me", "panel.example", nil, api.MemberCookie, token); code != http.StatusMisdirectedRequest {
		t.Errorf("a member opens the panel under a foreign name: %d", code)
	}
	if code := ask("DELETE /api/v1/me", "localhost", map[string]string{api.CSRFHeader: ""}, api.MemberCookie, token); code != http.StatusForbidden {
		t.Errorf("a change without the panel's header: %d", code)
	}
}
