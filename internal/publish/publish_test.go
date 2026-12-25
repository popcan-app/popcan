package publish_test

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/publicpage"
	"github.com/popcan-app/popcan/internal/publish"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

const origin = "https://pages.example"

type env struct {
	t      *testing.T
	q      *db.Queries
	pages  *publicpage.Service
	svc    *publish.Service
	now    time.Time
	origin string
	desk   *desk
	close  func() error
}

func newEnv(t *testing.T) *env {
	t.Helper()
	st, err := store.Open(t.Context(), storetest.File(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := &env{t: t, q: st.Q, pages: publicpage.New(publicpage.Options{Q: st.Q}), now: time.Unix(1_800_000_000, 0), origin: origin, desk: &desk{}, close: st.Close}
	e.svc = publish.New(publish.Deps{Q: st.Q, Store: st, Pages: e.pages, Origin: func(context.Context) string { return e.origin }, Now: func() time.Time { return e.now }, Desk: e.desk})
	return e
}

func (e *env) build(name, version string) {
	e.t.Helper()
	err := e.q.PutPublicPage(e.t.Context(), db.PutPublicPageParams{
		Name: name, Version: version, Title: "Title " + version, Description: "About <it>", Functions: `[{"name":"vote","needs":["db"]}]`,
		Bookings: "{}", Hosts: "[]", Shared: `["days"]`, Browser: "script " + version, Server: "SERVER HALF", BuiltAt: 1,
	})
	if err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) publish(name, version string, in *publish.SharedLinkInput) *publish.SharedLink {
	e.t.Helper()
	e.look(name)
	l, err := e.svc.Publish(e.t.Context(), name, version, true, nil, in)
	if err != nil {
		e.t.Fatal(err)
	}
	return l
}

// look opens the preview of a page as the owner's browser does.
func (e *env) look(name string) {
	e.t.Helper()
	at, err := e.svc.Preview(e.t.Context(), name)
	if err != nil {
		e.t.Fatal(err)
	}
	if code, _ := e.get(at); code != http.StatusOK {
		e.t.Fatal(code)
	}
}

func (e *env) ask(method, address string, head map[string]string) *http.Response {
	r := httptest.NewRequestWithContext(e.t.Context(), method, address, nil)
	for k, v := range head {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	e.svc.Handler().ServeHTTP(w, r)
	return w.Result()
}

func (e *env) get(address string) (int, string) {
	e.t.Helper()
	res := e.ask(http.MethodGet, address, nil)
	b, err := io.ReadAll(res.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	return res.StatusCode, string(b)
}

func (e *env) shows(address, version string) {
	e.t.Helper()
	code, body := e.get(address)
	if code != http.StatusOK || !strings.Contains(body, "<title>Title "+version+"</title>") || !strings.Contains(body, "About &lt;it&gt;") {
		e.t.Fatalf("%d %s", code, body)
	}
	if code, body := e.get(address + "page-" + version + ".js"); code != http.StatusOK || body != "script "+version {
		e.t.Fatalf("the script: %d %s", code, body)
	}
}

func (e *env) gone(address string) {
	e.t.Helper()
	_, never := e.get(origin + "/never-there/")
	if code, body := e.get(address); code != http.StatusNotFound || body != never {
		e.t.Fatalf("%s: %d %q", address, code, body)
	}
}

func readable(path string) *publish.SharedLinkInput {
	return &publish.SharedLinkInput{Kind: publish.KindReadable, Path: path}
}

func TestBothKindsOfLinkOpenAPage(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.build("poll", "v1")
	e.gone(origin + "/which-day/")
	named := e.publish("poll", "v1", readable("which-day"))
	if named.URL != origin+"/which-day" || named.Expires != 0 {
		t.Fatalf("%+v", named)
	}
	secret, err := e.svc.Link(t.Context(), "poll", publish.SharedLinkInput{Kind: publish.KindSecret})
	if err != nil {
		t.Fatal(err)
	}
	key, ok := strings.CutPrefix(secret.URL, origin+"/s/")
	if !ok || len(key) != 43 || secret.Expires != e.now.Add(publish.SecretLife).Unix() {
		t.Fatalf("%+v", secret)
	}
	for _, l := range []string{named.URL, secret.URL} {
		res := e.ask(http.MethodGet, l, nil)
		if at := res.Header.Get("Location"); res.StatusCode != http.StatusFound || at != l[strings.LastIndex(l, "/")+1:]+"/" {
			t.Fatalf("%d to %q", res.StatusCode, at)
		}
		e.shows(l+"/", "v1")
	}
	for _, bad := range []string{"/", "/s", "/s/", "/s//", "/s/x/", "/s/" + key[1:] + "/", "/p/" + key + "/", "/" + key + "/", "/poll/", "/which-day/index.html", "/which-day/page-v2.js", "/which-day/call/vote", "/which-day//", "/WHICH-DAY/", "/s/" + strings.Repeat("a", 5000)} {
		e.gone(origin + bad)
	}
	rows, err := e.q.ListPageLinks(t.Context())
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	for _, r := range rows {
		if strings.Contains(r.KeyHash+r.Path+r.ID, key) {
			t.Error("the key is kept")
		}
	}
	list, err := e.svc.List(t.Context())
	if err != nil || len(list.Pages) != 1 || len(list.Pages[0].Links) != 2 || list.Pages[0].Shared[0] != "days" || list.Pages[0].Functions[0].Name != "vote" {
		t.Fatalf("%+v %v", list, err)
	}
	for _, l := range list.Pages[0].Links {
		if (l.URL == "") != (l.Kind == publish.KindSecret) {
			t.Errorf("%+v", l)
		}
	}
}

func TestLinksEnd(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.build("poll", "v1")
	day := 1
	secret := e.publish("poll", "v1", &publish.SharedLinkInput{Kind: publish.KindSecret})
	named, err := e.svc.Link(t.Context(), "poll", publish.SharedLinkInput{Kind: publish.KindReadable, Path: "poll", Days: &day})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Link(t.Context(), "poll", *readable("poll")); !errors.Is(err, publish.ErrTaken) {
		t.Fatal(err)
	}
	e.now = e.now.Add(24 * time.Hour)
	e.gone(named.URL + "/")
	e.gone(named.URL)
	e.shows(secret.URL+"/", "v1")
	if l, err := e.svc.List(t.Context()); err != nil || len(l.Pages[0].Links) != 2 {
		t.Fatal(l, err)
	}
	e.publish("poll", "v1", readable("poll"))
	e.shows(named.URL+"/", "v1")
	e.now = e.now.Add(publish.SecretLife)
	e.gone(secret.URL + "/")
}

func TestStoppingWorksAtOnce(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.build("poll", "v1")
	a := e.publish("poll", "v1", readable("poll"))
	b, err := e.svc.Link(t.Context(), "poll", publish.SharedLinkInput{Kind: publish.KindSecret})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Unlink(t.Context(), "other", a.ID); !errors.Is(err, publish.ErrNoLink) {
		t.Fatal(err)
	}
	if err := e.svc.Unlink(t.Context(), "poll", a.ID); err != nil {
		t.Fatal(err)
	}
	e.gone(a.URL + "/")
	res := e.ask(http.MethodGet, b.URL+"/page-v1.js", nil)
	draft, err := e.svc.Preview(t.Context(), "poll")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Withdraw(t.Context(), "poll"); err != nil {
		t.Fatal(err)
	}
	e.gone(b.URL + "/")
	e.gone(draft)
	if again := e.ask(http.MethodGet, b.URL+"/page-v1.js", map[string]string{"If-None-Match": res.Header.Get("ETag")}); again.StatusCode != http.StatusNotFound {
		t.Error("a browser may go on with its copy")
	}
	if err := e.svc.Withdraw(t.Context(), "poll"); !errors.Is(err, publish.ErrPrivate) {
		t.Error(err)
	}
	if _, err := e.svc.Link(t.Context(), "poll", *readable("poll")); !errors.Is(err, publish.ErrPrivate) {
		t.Error(err)
	}
}

func TestVisitorsKeepThePublishedVersionUntilTheOwnerPublishesAgain(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.build("poll", "v1")
	l := e.publish("poll", "v1", readable("poll"))
	e.build("poll", "v2")
	e.shows(l.URL+"/", "v1")
	list, err := e.svc.List(t.Context())
	if err != nil || !list.Pages[0].Changed || list.Pages[0].Version != "v2" {
		t.Fatalf("%+v %v", list, err)
	}
	if _, err := e.svc.Publish(t.Context(), "poll", "v1", true, nil, nil); !errors.Is(err, publish.ErrChanged) {
		t.Fatalf("a version the owner did not see: %v", err)
	}
	e.shows(l.URL+"/", "v1")
	e.publish("poll", "v2", nil)
	e.shows(l.URL+"/", "v2")
	e.build("poll", "v1")
	e.shows(l.URL+"/", "v2")
}

func TestADeletedPageIsWithdrawnAndComesBackPrivate(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.build("poll", "v1")
	l := e.publish("poll", "v1", readable("poll"))
	if err := e.pages.Keep(t.Context(), map[string]string{}); err != nil {
		t.Fatal(err)
	}
	e.gone(l.URL + "/")
	e.build("poll", "v1")
	e.gone(l.URL + "/")
	if list, err := e.svc.List(t.Context()); err != nil || list.Pages[0].Published != 0 || len(list.Pages[0].Links) != 0 {
		t.Fatalf("%+v %v", list, err)
	}
}

func TestPublishingNeedsTheWarningAnAddressAndAGoodLink(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.build("poll", "v1")
	if _, err := e.svc.Publish(t.Context(), "poll", "v1", false, nil, readable("poll")); !errors.Is(err, publish.ErrWarning) {
		t.Error(err)
	}
	if _, err := e.svc.Publish(t.Context(), "none", "v1", true, nil, nil); !errors.Is(err, publish.ErrNotFound) {
		t.Error(err)
	}
	e.look("poll")
	long := 4000
	for _, in := range []publish.SharedLinkInput{
		{},
		{Kind: "other"},
		{Kind: publish.KindReadable},
		{Kind: publish.KindSecret, Path: "poll"},
		{Kind: publish.KindSecret, Days: &long},
		*readable("s"), *readable("p"), *readable("A-b"), *readable("a/b"), *readable(".well-known"), *readable("../x"), *readable(strings.Repeat("a", 49)),
	} {
		if _, err := e.svc.Publish(t.Context(), "poll", "v1", true, nil, &in); !errors.Is(err, publish.ErrInvalid) {
			t.Errorf("%+v: %v", in, err)
		}
	}
	if list, err := e.svc.List(t.Context()); err != nil || list.Pages[0].Published != 0 {
		t.Errorf("a bad link published the page: %+v %v", list, err)
	}
	e.publish("poll", "v1", nil)
	for range publish.MaxLinks {
		if _, err := e.svc.Link(t.Context(), "poll", publish.SharedLinkInput{Kind: publish.KindSecret}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.svc.Link(t.Context(), "poll", publish.SharedLinkInput{Kind: publish.KindSecret}); !errors.Is(err, publish.ErrTooMany) {
		t.Error(err)
	}
	e.origin = ""
	if _, err := e.svc.Publish(t.Context(), "poll", "v1", true, nil, nil); !errors.Is(err, publish.ErrNoAddress) {
		t.Error(err)
	}
	if _, err := e.svc.Preview(t.Context(), "poll"); !errors.Is(err, publish.ErrNoAddress) {
		t.Error(err)
	}
}

func TestAPreviewKeepsItsVersionForAnHour(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.build("poll", "v1")
	at, err := e.svc.Preview(t.Context(), "poll")
	if err != nil {
		t.Fatal(err)
	}
	e.shows(at, "v1")
	e.build("poll", "v2")
	e.shows(at, "v1")
	e.now = e.now.Add(time.Hour)
	e.gone(at)
	if _, err := e.svc.Preview(t.Context(), "none"); !errors.Is(err, publish.ErrNotFound) {
		t.Error(err)
	}
}

func TestAPageLivesOnlyUnderItsOwnHostName(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.build("poll", "v1")
	e.publish("poll", "v1", readable("poll"))
	e.shows("https://PAGES.example:443/poll/", "v1")
	for _, host := range []string{"http://127.0.0.1:8081", "https://panel.example", "https://pages.example.org", "https://a.pages.example"} {
		if code, _ := e.get(host + "/poll/"); code != http.StatusNotFound {
			t.Errorf("%s: %d", host, code)
		}
	}
	e.origin = ""
	if code, _ := e.get(origin + "/poll/"); code != http.StatusNotFound {
		t.Error("shown without an address")
	}
}

func TestWhatAVisitorGets(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.build("poll", "v1")
	l := e.publish("poll", "v1", readable("poll"))
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodOptions, "PROPFIND"} {
		if res := e.ask(method, l.URL+"/", nil); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", method, res.StatusCode)
		}
	}
	if res := e.ask(http.MethodGet, l.URL+"/page-v1.js", map[string]string{"Service-Worker": "script"}); res.StatusCode != http.StatusNotFound {
		t.Error("a page can stay as a service worker")
	}
	res := e.ask(http.MethodHead, l.URL+"/", map[string]string{"Cookie": "popcan_session=x"})
	if h := res.Header; res.StatusCode != http.StatusOK || len(res.Cookies()) != 0 || h.Get("X-Robots-Tag") != "noindex, nofollow" || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Referrer-Policy") != "strict-origin" || strings.Contains(h.Get("Content-Security-Policy"), "default-src") {
		t.Errorf("%d %v", res.StatusCode, h)
	}
	res = e.ask(http.MethodGet, l.URL+"/page-v1.js", map[string]string{"Accept-Encoding": "gzip, br"})
	z, err := gzip.NewReader(res.Body)
	if err != nil || res.Header.Get("Content-Encoding") != "gzip" || res.Header.Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("%v %v", res.Header, err)
	}
	if b, err := io.ReadAll(z); err != nil || string(b) != "script v1" {
		t.Errorf("%q %v", b, err)
	}
	if res := e.ask(http.MethodGet, l.URL+"/page-v1.js", map[string]string{"Accept-Encoding": "gzip", "If-None-Match": res.Header.Get("ETag")}); res.StatusCode != http.StatusNotModified {
		t.Error(res.StatusCode)
	}
}
