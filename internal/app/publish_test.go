package app

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/publish"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestAVisitorGetsAPageAndNothingOfThePanel(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	at := "http://192.0.2.10:8080"
	c := d.setUp(at, nil).Cookies()[0]
	own := map[string]string{"X-Popcan": "1"}
	if code := d.set(c, at, "server.pagesOrigin", "https://pages.example"); code != http.StatusNoContent {
		t.Fatal(code)
	}
	if err := d.a.Store.Q.PutPublicPage(t.Context(), db.PutPublicPageParams{Name: "poll", Version: "v1", Title: "Which day?", Functions: "[]", Bookings: "{}", Hosts: "[]", Shared: "[]", Browser: "script", Server: "SERVER HALF"}); err != nil {
		t.Fatal(err)
	}
	body := `{"version":"v1","understood":true,"link":{"kind":"readable","path":"poll"}}`
	if code := d.ask(http.MethodPost, at+"/api/v1/shared-pages/poll/publish", body, own, c).StatusCode; code != http.StatusConflict {
		t.Fatalf("published without a look: %d", code)
	}
	look := d.ask(http.MethodPost, at+"/api/v1/shared-pages/poll/preview", "", own, c)
	var preview struct{ URL string }
	if err := json.NewDecoder(look.Body).Decode(&preview); err != nil || look.StatusCode != http.StatusOK {
		t.Fatal(look.StatusCode, err)
	}
	if code := d.ask(http.MethodPost, at+"/api/v1/shared-pages/poll/publish", body, own, c).StatusCode; code != http.StatusConflict {
		t.Fatalf("published with a preview nobody opened: %d", code)
	}
	if code := (&door{t: t, a: d.a, h: d.a.PagesHandler()}).ask(http.MethodGet, preview.URL, "", nil).StatusCode; code != http.StatusOK {
		t.Fatal(code)
	}
	_, token, err := d.a.Auth.CreateAPIToken(t.Context(), "client", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"GET ", "POST /poll/publish", "POST /poll/preview", "POST /poll/links", "DELETE /poll", "DELETE /poll/links/pl_1"} {
		method, path, _ := strings.Cut(route, " ")
		sent := map[string]string{"/poll/publish": body, "/poll/links": `{"kind":"secret"}`}[path]
		if code := d.ask(method, at+"/api/v1/shared-pages"+path, sent, map[string]string{"Authorization": "Bearer " + token}).StatusCode; code != http.StatusForbidden {
			t.Errorf("a token at %s: %d", route, code)
		}
	}
	res := d.ask(http.MethodPost, at+"/api/v1/shared-pages/poll/publish", body, own, c)
	var out struct{ Link publish.SharedLink }
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil || res.StatusCode != http.StatusOK || out.Link.URL != "https://pages.example/poll" {
		t.Fatalf("%d %+v %v", res.StatusCode, out, err)
	}
	pages := &door{t: t, a: d.a, h: d.a.PagesHandler()}
	head := map[string]string{"X-Popcan": "1", "Cookie": c.Name + "=" + c.Value + "; __Host-" + c.Name + "=" + c.Value, "Authorization": "Bearer " + token}
	read := func(head map[string]string) string {
		res := pages.ask(http.MethodGet, "https://pages.example/poll/", "", head)
		b, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != http.StatusOK || len(res.Header.Values("Set-Cookie")) != 0 {
			t.Fatalf("%d %v %v", res.StatusCode, res.Header, err)
		}
		return string(b)
	}
	if stranger, owner := read(nil), read(head); stranger != owner || strings.Contains(stranger, "SERVER HALF") || strings.Contains(stranger, "192.0.2.10") {
		t.Errorf("%q\n%q", stranger, owner)
	}
	for _, path := range []string{"/api/v1/session", "/api/v1/shared-pages", "/poll/api/v1/session", "/poll/../api/v1/session", "/poll/%2e%2e/api/v1/session", "/poll/call/vote", "/mcp", "/poll/mcp", "/settings"} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			res := pages.ask(method, "https://pages.example"+path, "", head)
			if res.StatusCode != http.StatusNotFound || len(res.Header.Values("Set-Cookie")) != 0 {
				t.Errorf("%s %s: %d", method, path, res.StatusCode)
			}
		}
	}
	if code := d.ask(http.MethodGet, "https://pages.example/poll/", "", nil, c).StatusCode; code != http.StatusMisdirectedRequest {
		t.Errorf("the panel's port: %d", code)
	}
	if code := d.ask(http.MethodDelete, at+"/api/v1/shared-pages/poll", "", own, c).StatusCode; code != http.StatusNoContent {
		t.Fatal(code)
	}
	if code := pages.ask(http.MethodGet, "https://pages.example/poll/", "", nil).StatusCode; code != http.StatusNotFound {
		t.Errorf("after it was withdrawn: %d", code)
	}
}
