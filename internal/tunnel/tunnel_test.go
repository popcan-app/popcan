package tunnel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

const (
	goodToken = "good_token-for-the-tests"
	weakToken = "weak_token-for-the-tests"
	// strangeToken belongs to another account.
	strangeToken = "strange_token-for-the-tests"
	tunnelKey    = "eyJ0dW5uZWwiOiJrZXkifQ=="
	zoneID       = "11111111111111111111111111111111"
	accountID    = "22222222222222222222222222222222"
	tunnelID     = "33333333-3333-3333-3333-333333333333"
)

type entry struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Comment string `json:"comment"`
	Proxied bool   `json:"proxied"`
}

// cloud is Cloudflare's API as its documentation describes it.
type cloud struct {
	mu      sync.Mutex
	records []entry
	tunnel  string
	ingress string
	linked  bool
	breaks  string
	next    int
	calls   []string
}

func (c *cloud) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, "/client/v4")
	call := r.Method + " " + path
	c.calls = append(c.calls, call)
	say := func(status int, code int, result any) {
		errs := []map[string]any{}
		if code != 0 {
			errs = append(errs, map[string]any{"code": code, "message": "words with " + r.Header.Get("Authorization")})
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"success": status < 300, "errors": errs, "result": result, "result_info": map[string]int{"total_pages": 1}})
	}
	if r.Header.Get("Authorization") == "Bearer "+strangeToken {
		say(404, 7003, nil)
		return
	}
	if auth := r.Header.Get("Authorization"); auth != "Bearer "+goodToken && auth != "Bearer "+weakToken {
		say(403, 9109, nil)
		return
	} else if auth == "Bearer "+weakToken && r.Method != http.MethodGet {
		say(403, 10000, nil)
		return
	}
	if c.breaks != "" && strings.HasPrefix(call, c.breaks) {
		say(500, 1, nil)
		return
	}
	acc := "/accounts/" + accountID + "/cfd_tunnel"
	zone := "/zones/" + zoneID + "/dns_records"
	switch {
	case call == "GET /zones":
		say(200, 0, []map[string]any{
			{"id": zoneID, "name": "example.com", "type": "full", "account": map[string]string{"id": accountID}},
			{"id": strings.Repeat("4", 32), "name": "half.example", "type": "partial", "account": map[string]string{"id": accountID}},
			{"id": "../../user", "name": "bad.example", "type": "full", "account": map[string]string{"id": accountID}},
		})
	case call == "GET "+zone:
		list := []entry{}
		for _, e := range c.records {
			if e.Name == r.URL.Query().Get("name.exact") {
				list = append(list, e)
			}
		}
		say(200, 0, list)
	case call == "POST "+zone:
		var e entry
		_ = json.NewDecoder(r.Body).Decode(&e)
		c.next++
		e.ID = strings.Repeat("0", 30) + strconv.Itoa(10+c.next)
		c.records = append(c.records, e)
		say(200, 0, e)
	case strings.HasPrefix(call, "DELETE "+zone+"/"):
		n := len(c.records)
		c.records = slices.DeleteFunc(c.records, func(e entry) bool { return e.ID == path[len(zone)+1:] })
		if len(c.records) == n {
			say(404, 81044, nil)
			return
		}
		say(200, 0, map[string]string{})
	case call == "POST "+acc:
		var in struct {
			Name   string `json:"name"`
			Config string `json:"config_src"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in.Config != "cloudflare" {
			say(400, 1, nil)
			return
		}
		c.tunnel, c.linked = in.Name, true
		say(200, 0, map[string]any{"id": tunnelID, "name": in.Name, "token": tunnelKey})
	case c.tunnel == "":
		if call == "GET "+acc {
			say(200, 0, []any{})
			return
		}
		say(404, 1003, nil)
	case call == "GET "+acc:
		say(200, 0, []map[string]string{{"id": tunnelID, "name": c.tunnel}})
	case call == "PUT "+acc+"/"+tunnelID+"/configurations":
		b, _ := io.ReadAll(r.Body)
		c.ingress = string(b)
		say(200, 0, map[string]string{})
	case call == "GET "+acc+"/"+tunnelID+"/token":
		say(200, 0, tunnelKey)
	case call == "DELETE "+acc+"/"+tunnelID+"/connections":
		c.linked = false
		say(200, 0, nil)
	case call == "DELETE "+acc+"/"+tunnelID:
		if c.linked {
			say(400, 1022, nil)
			return
		}
		c.tunnel = ""
		say(200, 0, map[string]string{})
	default:
		say(405, 1, nil)
	}
}

func (c *cloud) see(f func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f()
}

type settingsMap struct {
	mu     sync.Mutex
	m      map[string]string
	refuse string
}

func (s *settingsMap) Get(_ context.Context, key string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[key]
}

func (s *settingsMap) Set(_ context.Context, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if value != "" && value == s.refuse {
		return errors.New("refused")
	}
	s.m[key] = value
	return nil
}

type runtime struct {
	keys    chan string
	fail    bool
	missing bool
	left    chan struct{}
}

func (r *runtime) Prepare(context.Context) error {
	if r.missing {
		return errors.New("no image")
	}
	return nil
}
func (*runtime) Sweep(context.Context) error { return nil }
func (r *runtime) Run(ctx context.Context, key string, _ func(context.Context, io.ReadWriteCloser) error) error {
	r.keys <- key
	if r.fail {
		return errors.New("does not start")
	}
	<-ctx.Done()
	r.left <- struct{}{}
	return ctx.Err()
}

type rig struct {
	*Service
	cloud    *cloud
	settings *settingsMap
	runtime  *runtime
	log      *bytes.Buffer
	db       string
}

func setUp(t *testing.T) *rig {
	t.Helper()
	path := storetest.File(t)
	st, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	r := &rig{
		cloud: &cloud{}, settings: &settingsMap{m: map[string]string{"server.origin": "http://192.0.2.7:8080"}},
		runtime: &runtime{keys: make(chan string, 8), left: make(chan struct{}, 8)}, log: &bytes.Buffer{}, db: path,
	}
	hs := httptest.NewServer(r.cloud)
	t.Cleanup(hs.Close)
	r.Service = New(Deps{Q: st.Q, Secrets: memory.New(), Settings: r.settings, Runtime: r.runtime, Now: time.Now, Log: slog.New(slog.NewTextHandler(r.log, nil))})
	r.base, r.hc = hs.URL+"/client/v4", hs.Client()
	return r
}

func (r *rig) state(t *testing.T) Status {
	t.Helper()
	st, err := r.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return st
}

var choice = Choice{Token: goodToken, Zone: zoneID, Panel: "popcan", Pages: "pages"}

func TestConnectAndDisconnectLeaveNothingBehind(t *testing.T) {
	t.Parallel()
	r := setUp(t)
	theirs := entry{ID: strings.Repeat("9", 32), Type: "A", Name: "www.example.com", Content: "192.0.2.1"}
	r.cloud.records = []entry{theirs}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	if err := r.Connect(t.Context(), choice); err != nil {
		t.Fatal(err)
	}
	if key := <-r.runtime.keys; key != tunnelKey {
		t.Fatalf("the helper got %q", key)
	}
	r.cloud.see(func() {
		if len(r.cloud.records) != 3 || r.cloud.records[1].Content != tunnelID+".cfargotunnel.com" || !r.cloud.records[1].Proxied || r.cloud.records[1].Type != "CNAME" {
			t.Fatalf("%+v", r.cloud.records)
		}
		want := `{"config":{"ingress":[{"hostname":"popcan.example.com","service":"http://127.0.0.1:8080"},{"hostname":"pages.example.com","service":"http://127.0.0.1:8081"},{"service":"http_status:404"}]}}`
		if r.cloud.ingress != want {
			t.Fatal(r.cloud.ingress)
		}
	})
	if r.settings.Get(ctx, "server.origin") != "https://popcan.example.com" || r.settings.Get(ctx, "server.pagesOrigin") != "https://pages.example.com" {
		t.Fatal(r.settings.m)
	}
	if st := r.state(t); st.State != StateConnecting || st.Panel != "popcan.example.com" || st.Zone != "example.com" {
		t.Fatalf("%+v", st)
	}
	r.set(func() { r.ready = 2 })
	if st := r.state(t); st.State != StateConnected {
		t.Fatalf("%+v", st)
	}
	if err := r.Connect(t.Context(), choice); !errors.Is(err, ErrExists) {
		t.Fatal(err)
	}
	added := entry{ID: strings.Repeat("8", 32), Type: "CNAME", Name: "popcan.example.com", Content: tunnelID + ".cfargotunnel.com"}
	r.cloud.see(func() { r.cloud.records = append(r.cloud.records, added) })
	if err := r.Disconnect(t.Context(), "", false); err != nil {
		t.Fatal(err)
	}
	<-r.runtime.left
	if !slices.Equal(r.cloud.records, []entry{theirs, added}) || r.cloud.tunnel != "" {
		t.Fatalf("%+v %q", r.cloud.records, r.cloud.tunnel)
	}
	if r.settings.Get(ctx, "server.origin") != "http://192.0.2.7:8080" || r.settings.Get(ctx, "server.pagesOrigin") != "" || r.state(t).State != StateOff {
		t.Fatal(r.settings.m)
	}
	if err := r.Disconnect(t.Context(), "", false); !errors.Is(err, ErrNone) {
		t.Fatal(err)
	}
	cancel()
	<-done
}

func TestAResetEndsTheHelper(t *testing.T) {
	t.Parallel()
	r := setUp(t)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	if err := r.Connect(t.Context(), choice); err != nil {
		t.Fatal(err)
	}
	<-r.runtime.keys
	if err := r.d.Q.TunnelDrop(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.Forget()
	<-r.runtime.left
	if st := r.state(t); st.State != StateOff {
		t.Fatalf("%+v", st)
	}
	cancel()
	<-done
}

func TestARecordThatIsThereIsNeverTouched(t *testing.T) {
	t.Parallel()
	for _, host := range []string{"popcan.example.com", "pages.example.com"} {
		r := setUp(t)
		there := []entry{{ID: strings.Repeat("9", 32), Type: "A", Name: host, Content: "192.0.2.1"}}
		r.cloud.records = slices.Clone(there)
		if err := r.Connect(t.Context(), choice); !errors.Is(err, ErrTaken) {
			t.Fatal(err)
		}
		if !slices.Equal(r.cloud.records, there) || slices.ContainsFunc(r.cloud.calls, func(c string) bool { return !strings.HasPrefix(c, "GET ") }) || r.On(t.Context()) {
			t.Fatal(r.cloud.calls)
		}
	}
}

func TestARecordTheOwnerChangedStays(t *testing.T) {
	t.Parallel()
	r := setUp(t)
	if err := r.Connect(t.Context(), choice); err != nil {
		t.Fatal(err)
	}
	r.cloud.records[0].Content = "elsewhere.example.com"
	_ = r.settings.Set(t.Context(), "server.origin", "https://other.example.com")
	if err := r.Disconnect(t.Context(), "", false); err != nil {
		t.Fatal(err)
	}
	if len(r.cloud.records) != 1 || r.settings.Get(t.Context(), "server.origin") != "https://other.example.com" {
		t.Fatalf("%+v %v", r.cloud.records, r.settings.m)
	}
}

func TestAStepThatFailsIsTakenBack(t *testing.T) {
	t.Parallel()
	for _, breaks := range []string{"POST /accounts/", "PUT /accounts/", "GET /accounts/" + accountID + "/cfd_tunnel/" + tunnelID + "/token", "POST /zones/"} {
		r := setUp(t)
		r.cloud.breaks = breaks
		if err := r.Connect(t.Context(), choice); !errors.Is(err, ErrUnreachable) {
			t.Fatal(breaks, err)
		}
		if len(r.cloud.records) != 0 || r.cloud.tunnel != "" || r.state(t).State != StateOff || r.settings.Get(t.Context(), "server.origin") != "http://192.0.2.7:8080" {
			t.Fatalf("%s: %+v %q", breaks, r.cloud.records, r.cloud.tunnel)
		}
	}
	r := setUp(t)
	r.settings.refuse = "https://pages.example.com"
	if err := r.Connect(t.Context(), choice); !errors.Is(err, ErrSettings) || len(r.cloud.records) != 0 || r.settings.Get(t.Context(), "server.origin") != "http://192.0.2.7:8080" {
		t.Fatal(err, r.settings.m)
	}
	r = setUp(t)
	r.runtime.missing = true
	if err := r.Connect(t.Context(), choice); !errors.Is(err, ErrHelper) || r.cloud.tunnel != "" {
		t.Fatal(err)
	}
}

func TestDisconnectThatFailsCanBeFinished(t *testing.T) {
	t.Parallel()
	r := setUp(t)
	if err := r.Connect(t.Context(), choice); err != nil {
		t.Fatal(err)
	}
	r.cloud.breaks = "DELETE /accounts/"
	if err := r.Disconnect(t.Context(), "", false); !errors.Is(err, ErrUnreachable) {
		t.Fatal(err)
	}
	if st := r.state(t); st.State != StateUnfinished {
		t.Fatalf("%+v", st)
	}
	if _, ok := r.key(t.Context()); ok {
		t.Fatal("the helper would start again")
	}
	r.cloud.breaks = ""
	if err := r.Disconnect(t.Context(), weakToken, false); !errors.Is(err, ErrRights) {
		t.Fatal(err)
	}
	if err := r.Disconnect(t.Context(), goodToken, false); err != nil || r.cloud.tunnel != "" {
		t.Fatal(err)
	}

	r = setUp(t)
	if err := r.Connect(t.Context(), choice); err != nil {
		t.Fatal(err)
	}
	n := len(r.cloud.calls)
	if err := r.Disconnect(t.Context(), "", true); err != nil || len(r.cloud.calls) != n || r.state(t).State != StateOff {
		t.Fatal(err)
	}
}

func TestATokenOfAnotherAccountTakesNothingBack(t *testing.T) {
	t.Parallel()
	r := setUp(t)
	if err := r.Connect(t.Context(), choice); err != nil {
		t.Fatal(err)
	}
	if err := r.Disconnect(t.Context(), strangeToken, false); !errors.Is(err, ErrZone) {
		t.Fatalf("%v", err)
	}
	if _, ready := r.key(t.Context()); !ready || len(r.cloud.records) != 2 || r.cloud.tunnel == "" {
		t.Fatalf("%+v", r.cloud.records)
	}
	r.cloud.records, r.cloud.tunnel = nil, ""
	if err := r.Disconnect(t.Context(), goodToken, false); err != nil || r.state(t).State != StateOff {
		t.Fatalf("what the owner deleted at Cloudflare: %v", err)
	}
}

func TestATunnelWhoseIdWasLostIsFound(t *testing.T) {
	t.Parallel()
	r := setUp(t)
	if err := r.Connect(t.Context(), choice); err != nil {
		t.Fatal(err)
	}
	row, _, _ := r.row(t.Context())
	row.Tunnel, row.PanelRecord, row.PagesRecord = "", "", ""
	if err := r.d.Q.TunnelDrop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := r.d.Q.TunnelAdd(t.Context(), addParams(row)); err != nil {
		t.Fatal(err)
	}
	if err := r.Disconnect(t.Context(), "", false); err != nil || r.cloud.tunnel != "" || len(r.cloud.records) != 0 {
		t.Fatal(err, r.cloud.records)
	}
}

func TestTokensAndNames(t *testing.T) {
	t.Parallel()
	r := setUp(t)
	for token, want := range map[string]error{"": ErrToken, "short": ErrToken, "has a space in the middle of it": ErrToken, strings.Repeat("a", 600): ErrToken, "unknown_token-for-the-tests": ErrToken, "line\r\nbreak-in-the-token-xx": ErrToken} {
		if _, err := r.Zones(t.Context(), token); !errors.Is(err, want) {
			t.Errorf("%.20q: %v", token, err)
		}
	}
	zones, err := r.Zones(t.Context(), " "+goodToken+"\n")
	if err != nil || len(zones) != 1 || zones[0].Name != "example.com" {
		t.Fatal(zones, err)
	}
	for _, c := range []Choice{{Panel: ""}, {Panel: "a.b"}, {Panel: "same", Pages: "same"}, {Panel: "UP"}, {Panel: "-a"}, {Panel: "a", Pages: "*"}, {Panel: "a@b"}} {
		c.Token, c.Zone = goodToken, zoneID
		if err := r.Connect(t.Context(), c); !errors.Is(err, ErrNames) {
			t.Errorf("%q %q: %v", c.Panel, c.Pages, err)
		}
	}
	if err := r.Connect(t.Context(), Choice{Token: goodToken, Zone: "../x", Panel: "a"}); !errors.Is(err, ErrZone) {
		t.Error(err)
	}
	if err := r.Connect(t.Context(), Choice{Token: weakToken, Zone: zoneID, Panel: "a"}); !errors.Is(err, ErrRights) || r.On(t.Context()) {
		t.Error(err)
	}
	r.d.Runtime = nil
	if err := r.Connect(t.Context(), choice); !errors.Is(err, ErrNoHost) || r.state(t).State != StateUnavailable {
		t.Error(err)
	}
}

func TestTheTokenIsNowhereButInSecrets(t *testing.T) {
	t.Parallel()
	r := setUp(t)
	r.runtime.fail = true
	if err := r.Connect(t.Context(), choice); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	<-r.runtime.keys
	for r.state(t).Problem == "" && t.Context().Err() == nil {
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done
	r.cloud.breaks = "DELETE "
	err := r.Disconnect(t.Context(), "", false)
	if err == nil {
		t.Fatal("no error")
	}
	st, _ := json.Marshal(r.state(t))
	texts := map[string]string{"error": err.Error(), "log": r.log.String(), "status": string(st)}
	for _, f := range []string{"", "-wal"} {
		b, _ := os.ReadFile(r.db + f)
		texts["database"+f] = string(b)
	}
	for where, text := range texts {
		if strings.Contains(text, goodToken) || strings.Contains(text, tunnelKey) {
			t.Errorf("a secret is in the %s", where)
		}
	}
}

func TestPlainHTTPGoesToHTTPS(t *testing.T) {
	t.Parallel()
	r := setUp(t)
	if err := r.Connect(t.Context(), choice); err != nil {
		t.Fatal(err)
	}
	h := r.HTTPS(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	ask := func(host, proto, from string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/a%2Fb?c=d", nil)
		req.Host, req.RemoteAddr = host, from
		req.Header.Set("X-Forwarded-Proto", proto)
		req.Header.Set("Cf-Ray", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	for _, host := range []string{"popcan.example.com", "pages.example.com"} {
		if w := ask(host, "http", "127.0.0.1:5"); w.Code != 308 || w.Header().Get("Location") != "https://"+host+"/a%2Fb?c=d" {
			t.Errorf("%s: %d %s", host, w.Code, w.Header().Get("Location"))
		}
	}
	for _, c := range [][3]string{{"popcan.example.com", "https", "127.0.0.1:5"}, {"other.example.com", "http", "127.0.0.1:5"}, {"popcan.example.com", "http", "192.0.2.9:5"}} {
		if w := ask(c[0], c[1], c[2]); w.Code != http.StatusNoContent {
			t.Errorf("%v: %d", c, w.Code)
		}
	}
}

func TestTheTokenLinkAsksForThreeRights(t *testing.T) {
	t.Parallel()
	u, err := url.Parse(TokenURL)
	if err != nil {
		t.Fatal(err)
	}
	var rights []struct{ Key, Type string }
	if err := json.Unmarshal([]byte(u.Query().Get("permissionGroupKeys")), &rights); err != nil || len(rights) != 3 || rights[2].Type != "read" || u.Query().Get("accountId") != "*" {
		t.Fatal(rights, err)
	}
}

func FuzzAnswer(f *testing.F) {
	f.Add([]byte(`{"success":true,"result":[{"id":"x","name":"a.b"}],"result_info":{"total_pages":9999}}`))
	f.Add([]byte(`null`))
	f.Fuzz(func(t *testing.T, b []byte) {
		n := 0
		c := client{base: "http://cloudflare.test", token: goodToken, hc: &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
			n++
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(b))}, nil
		})}}
		zones, _ := c.zones(t.Context())
		for _, z := range zones {
			if !idText.MatchString(z.ID) || !hostText.MatchString(z.Name) {
				t.Fatalf("%+v", z)
			}
		}
		if n > zonePages {
			t.Fatalf("%d requests", n)
		}
		_, _ = c.records(t.Context(), zoneID, "a.b")
		_, _ = c.key(t.Context(), accountID, tunnelID)
	})
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func addParams(t db.Tunnel) db.TunnelAddParams {
	return db.TunnelAddParams{
		Account: t.Account, Zone: t.Zone, ZoneName: t.ZoneName, Name: t.Name, Panel: t.Panel, Pages: t.Pages, TokenSecret: t.TokenSecret,
		OldOrigin: t.OldOrigin, OldPagesOrigin: t.OldPagesOrigin, CreatedAt: t.CreatedAt,
	}
}
