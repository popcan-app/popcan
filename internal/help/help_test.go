package help_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/help"
	"github.com/popcan-app/popcan/internal/store"
)

type screen struct {
	mu      sync.Mutex
	display int
	control bool
}

func (s *screen) Helper(ctx context.Context, w http.ResponseWriter, r *http.Request, display int, control bool, acted func()) {
	s.mu.Lock()
	s.display, s.control = display, control
	s.mu.Unlock()
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = ws.CloseNow() }()
	if control {
		acted()
	}
	_ = ws.Write(ctx, websocket.MessageText, []byte(`{"type":"size"}`))
	<-ctx.Done()
	_ = ws.Close(websocket.StatusNormalClosure, "ended")
}

type audit struct {
	mu      sync.Mutex
	actions []string
}

func (a *audit) Record(_ context.Context, actor, action, target string, _ int) error {
	a.mu.Lock()
	a.actions = append(a.actions, actor+" "+action)
	a.mu.Unlock()
	return nil
}

func (a *audit) has(action string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, x := range a.actions {
		if strings.HasSuffix(x, " "+action) {
			return true
		}
	}
	return false
}

func TestALinkOpensOnceAndEnds(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	a := &audit{}
	h := help.New(help.Deps{Screen: &screen{}, Audit: a, Now: clock})
	if _, _, err := h.Create("both", 5, 0); err == nil {
		t.Fatal("an unknown mode")
	}
	if _, _, err := h.Create(help.ModeView, 61, 0); err == nil {
		t.Fatal("more than an hour")
	}
	l, tok, err := h.Create("", 0, 0)
	if err != nil || l.Mode != help.ModeView || l.Expires-l.Created != 15*60 || l.State != help.StateWaiting {
		t.Fatalf("%+v %v", l, err)
	}
	if _, _, err := h.Claim("wrong"); err == nil {
		t.Fatal("a wrong secret opened it")
	}
	got, key, err := h.Claim(tok)
	if err != nil || got.State != help.StateOpen || key == "" {
		t.Fatal(err)
	}
	if _, _, err := h.Claim(tok); err == nil {
		t.Fatal("a second visitor opened it")
	}
	if _, ok := h.Helper(key); !ok {
		t.Fatal("the helper's key")
	}
	mu.Lock()
	now = now.Add(16 * time.Minute)
	mu.Unlock()
	if _, ok := h.Helper(key); ok {
		t.Fatal("an expired link")
	}
	l2, _, _ := h.Create(help.ModeControl, 10, 0)
	if _, _, err := h.Create(help.ModeView, 10, 0); err != nil {
		t.Fatal(err)
	}
	cur, recent := h.Links()
	if cur == nil || cur.ID == l2.ID || len(recent) != 2 || recent[0].ID != l2.ID || recent[0].Ended != "replaced" || recent[1].Ended != "expired" {
		t.Fatalf("%+v %+v", cur, recent)
	}
	if err := h.Revoke(cur.ID); err != nil {
		t.Fatal(err)
	}
	if cur, _ := h.Links(); cur != nil {
		t.Fatal("a revoked link stayed")
	}
	if !a.has("help-opened") || !a.has("help-revoked") || !a.has("help-replaced") || !a.has("help-expired") {
		t.Fatal(a.actions)
	}
}

func TestTheHelperSeesTheScreenUntilTheOwnerTakesItBack(t *testing.T) {
	e := apitest.New(t)
	sc := &screen{}
	a := &audit{}
	private := false
	var pmu sync.Mutex
	h := help.New(help.Deps{Screen: sc, Audit: a, Private: func(int) bool { pmu.Lock(); defer pmu.Unlock(); return private }})
	help.Register(e.API, h)
	e.Start()
	e.Owner()
	code, body := e.Do(http.MethodPost, "/api/v1/help", `{"mode":"control","minutes":5}`)
	if code != http.StatusOK {
		t.Fatal(code, body)
	}
	var made help.Created
	if err := json.Unmarshal([]byte(body), &made); err != nil || !strings.HasPrefix(made.Path, "/help/") {
		t.Fatal(body)
	}
	tok := strings.TrimPrefix(made.Path, "/help/")
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	post := func() int {
		r, err := c.Post(e.Server.URL+"/api/v1/help/claim", "application/json", strings.NewReader(`{"token":"`+tok+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		_ = r.Body.Close()
		return r.StatusCode
	}
	if post() != http.StatusOK {
		t.Fatal("claim")
	}
	if post() != http.StatusGone {
		t.Fatal("claimed twice")
	}
	for _, hidden := range []bool{true, false} {
		pmu.Lock()
		private = hidden
		pmu.Unlock()
		r, err := c.Get(e.Server.URL + "/api/v1/help/visit")
		if err != nil || r.StatusCode != http.StatusOK {
			t.Fatal(err, r.StatusCode)
		}
		var v help.Visit
		if err := json.NewDecoder(r.Body).Decode(&v); err != nil || v.Private != hidden || v.Mode != help.ModeControl {
			t.Fatalf("%+v %v", v, err)
		}
		_ = r.Body.Close()
	}
	u, _ := url.Parse(e.Server.URL)
	ws, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(e.Server.URL, "http")+"/api/v1/help/screen", &websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {jar.Cookies(&url.URL{Scheme: "http", Host: u.Host, Path: "/api/v1/help"})[0].String()}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ws.Read(t.Context()); err != nil {
		t.Fatal(err)
	}
	if h.Helping() != help.ModeControl || !sc.control || !a.has("help-input") {
		t.Fatal(h.Helping(), a.actions)
	}
	if _, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(e.Server.URL, "http")+"/api/v1/help/screen", &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {"https://evil.example"}, "Cookie": {"popcan_help=x"}}}); err == nil {
		t.Fatal("a page elsewhere opened the screen")
	}
	cur, _ := h.Links()
	if code, b := e.Do(http.MethodDelete, "/api/v1/help/"+cur.ID, ""); code >= 300 {
		t.Fatal(code, b)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, _, err := ws.Read(ctx); err == nil {
		t.Fatal("the screen stayed open")
	}
	r, _ := c.Get(e.Server.URL + "/api/v1/help/visit")
	if r.StatusCode != http.StatusGone {
		t.Fatal(r.StatusCode)
	}
	_ = r.Body.Close()
}

func TestALinkOutlivesARestartAndKeepsOnlyHashes(t *testing.T) {
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Unix(1_800_000_000, 0)
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	a := &audit{}
	h := help.New(help.Deps{Screen: &screen{}, Audit: a, Now: clock, Q: st.Q})
	l, tok, err := h.Create(help.ModeControl, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, key, err := h.Claim(tok)
	if err != nil {
		t.Fatal(err)
	}
	rows, _ := st.Q.ListHelpLinks(t.Context())
	if len(rows) != 1 || strings.Contains(string(rows[0].TokenHash), tok) || strings.Contains(string(rows[0].HelperHash), key) {
		t.Fatalf("%+v", rows)
	}

	again := help.New(help.Deps{Screen: &screen{}, Audit: a, Now: clock, Q: st.Q})
	if err := again.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, ok := again.Helper(key); !ok || got.ID != l.ID || got.State != help.StateOpen {
		t.Fatalf("the helper lost the link: %+v", got)
	}
	if _, _, err := again.Claim(tok); err == nil {
		t.Fatal("a used link opened again after a restart")
	}
	if err := again.Revoke(l.ID); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	now = now.Add(time.Minute)
	mu.Unlock()
	next, _, _ := again.Create(help.ModeView, 5, 0)
	mu.Lock()
	now = now.Add(6 * time.Minute)
	mu.Unlock()
	third := help.New(help.Deps{Screen: &screen{}, Audit: a, Now: clock, Q: st.Q})
	if err := third.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	cur, recent := third.Links()
	if cur != nil || len(recent) != 2 || recent[0].ID != next.ID || recent[0].Ended != "expired" || recent[1].Ended != "revoked" {
		t.Fatalf("%+v %+v", cur, recent)
	}
	rows, _ = st.Q.ListHelpLinks(t.Context())
	for _, r := range rows {
		if len(r.TokenHash) != 0 || len(r.HelperHash) != 0 {
			t.Fatalf("an ended link kept its hashes: %+v", r)
		}
	}
}

func TestAnEndThatIsNotStoredIsSaidAndStoredLater(t *testing.T) {
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	h := help.New(help.Deps{Screen: &screen{}, Audit: &audit{}, Q: st.Q})
	l, tok, err := h.Create(help.ModeControl, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, key, err := h.Claim(tok)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"CREATE TRIGGER full_ins BEFORE INSERT ON help_links BEGIN SELECT RAISE(FAIL, 'full'); END",
		"CREATE TRIGGER full_upd BEFORE UPDATE ON help_links BEGIN SELECT RAISE(FAIL, 'full'); END",
	} {
		if _, err := st.DB.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.Revoke(l.ID); !errors.Is(err, help.ErrStore) {
		t.Fatalf("the owner did not hear of it: %v", err)
	}
	if _, ok := h.Helper(key); ok {
		t.Fatal("the helper stayed")
	}
	h.Links()
	for _, q := range []string{"DROP TRIGGER full_ins", "DROP TRIGGER full_upd"} {
		if _, err := st.DB.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	h.Links()
	again := help.New(help.Deps{Screen: &screen{}, Audit: &audit{}, Q: st.Q})
	if err := again.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, ok := again.Helper(key); ok {
		t.Fatal("the link came back after a restart")
	}
}

func TestOverHTTPSTheHelpersKeyCannotBePlanted(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	h := help.New(help.Deps{Screen: &screen{}, Audit: &audit{}, Now: time.Now, Q: e.Store.Q})
	help.Register(e.API, h)
	_, tok, err := h.Create(help.ModeView, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	ask := func(method, address, body string, c *http.Cookie) *http.Response {
		r := httptest.NewRequest(method, address, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if c != nil {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		e.API.Mux.ServeHTTP(w, r)
		return w.Result()
	}
	res := ask(http.MethodPost, "https://panel.example/api/v1/help/claim", `{"token":"`+tok+`"}`, nil)
	if len(res.Cookies()) != 1 {
		t.Fatal(res.StatusCode)
	}
	c := res.Cookies()[0]
	if c.Name != "__Host-popcan_help" || c.Path != "/" || !c.Secure || !c.HttpOnly {
		t.Fatalf("%s %s", c.Name, c.Path)
	}
	planted := &http.Cookie{Name: help.Cookie, Value: c.Value}
	for _, path := range []string{"/api/v1/help/visit", "/api/v1/help/screen"} {
		if code := ask(http.MethodGet, "https://panel.example"+path, "", planted).StatusCode; code != http.StatusGone {
			t.Errorf("%s takes a cookie any neighbour can set: %d", path, code)
		}
	}
	if code := ask(http.MethodGet, "https://panel.example/api/v1/help/visit", "", c).StatusCode; code != http.StatusOK {
		t.Errorf("the helper's own cookie: %d", code)
	}
}
