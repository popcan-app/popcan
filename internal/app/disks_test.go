package app

import (
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestOnlyTheOwnerOrdersSomethingForADisk(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	_, token, err := e.a.Auth.CreateAPIToken(t.Context(), "Claude", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	const at, id = "/api/v1/disks", "/0b1e7a52-3c4d-4e5f-8a9b-0c1d2e3f4a5b"
	print := strings.Repeat("a", 64)
	type call struct{ method, body string }
	recent := map[string]call{
		"/erase":       {http.MethodPost, `{"name":"Big","print":"` + print + `","expect":"files","typed":"1234"}`},
		id + "/use":    {http.MethodPost, `{"name":"Big"}`},
		id + "/close":  {http.MethodPost, `{}`},
		id + "/forget": {http.MethodPost, ``},
	}
	all := map[string]call{
		"/orders": {http.MethodGet, ``}, "/look": {http.MethodPost, `{}`}, "/guest": {http.MethodPost, `{"print":"` + print + `"}`}, "/guest/close": {http.MethodPost, `{}`},
		id: {http.MethodPut, `{"name":"Big"}`}, id + "/check": {http.MethodPost, ``},
	}
	maps.Copy(all, recent)
	// What the document has and nobody tries here would be a way in that was not looked at.
	n := 0
	for path, item := range e.a.API.API.OpenAPI().Paths {
		if !strings.HasPrefix(path, at+"/") {
			continue
		}
		n++
		if want := strings.Replace(strings.TrimPrefix(path, at), "/{id}", id, 1); all[want].method == "" || item.Delete != nil || item.Patch != nil {
			t.Errorf("%s is not tried", path)
		}
	}
	if n != len(all) {
		t.Errorf("%d paths, %d tried", n, len(all))
	}
	for path, c := range all {
		if code, body := e.ask(token, c.method, at+path, c.body); code != http.StatusForbidden {
			t.Errorf("a token at %s: %d %s", path, code, body)
		}
		if code, body := e.ask(e.owner, c.method, at+path, c.body); code == http.StatusForbidden || code == http.StatusPreconditionRequired || code == http.StatusUnprocessableEntity {
			t.Errorf("the owner at %s: %d %s", path, code, body)
		}
	}
	if _, err := e.a.Store.DB.ExecContext(t.Context(), "UPDATE sessions SET created_at = created_at - 86400"); err != nil {
		t.Fatal(err)
	}
	for _, path := range slices.Sorted(maps.Keys(recent)) {
		if code, body := e.ask(e.owner, recent[path].method, at+path, recent[path].body); code != http.StatusPreconditionRequired {
			t.Errorf("an old session at %s: %d %s", path, code, body)
		}
	}
}
