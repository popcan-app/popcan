package mesh

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/contracts/id"
	"github.com/popcan-app/contracts/relay"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/auth"
)

func peer(seed byte, main bool) Peer {
	key := relay.EndpointID(ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, ed25519.SeedSize)).Public().(ed25519.PublicKey))
	v, _ := id.EncodeID(key[:])
	return Peer{ID: v, Key: key, Name: "Office", Main: main}
}

type roster struct {
	mu   sync.Mutex
	list []Peer
	err  error
}

func (r *roster) get(context.Context) ([]Peer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Peer(nil), r.list...), r.err
}

func (r *roster) set(list ...Peer) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.list = list
}

type stream struct {
	net.Conn
	remote relay.EndpointID
}

func (s stream) RemoteID() relay.EndpointID { return s.remote }

type pipeListener struct {
	conns chan net.Conn
	once  sync.Once
	done  chan struct{}
}

func newListener() *pipeListener {
	return &pipeListener{conns: make(chan net.Conn), done: make(chan struct{})}
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}
func (l *pipeListener) Close() error   { l.once.Do(func() { close(l.done) }); return nil }
func (l *pipeListener) Addr() net.Addr { return &net.UnixAddr{} }

func (l *pipeListener) dial(as relay.EndpointID) (net.Conn, error) {
	near, far := net.Pipe()
	select {
	case l.conns <- stream{far, as}:
		return near, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func newNode(t *testing.T, r *roster) (*Node, *pipeListener) {
	t.Helper()
	ln := newListener()
	n := NewNode(NodeOptions{Roster: r.get, Listen: func([]relay.EndpointID) (net.Listener, error) { return ln, nil }})
	t.Cleanup(func() { _ = n.Close() })
	return n, ln
}

func ask(t *testing.T, c net.Conn, request string) (int, string) {
	t.Helper()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(c, request); err != nil {
		return 0, ""
	}
	res, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		return 0, ""
	}
	b, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	return res.StatusCode, string(b)
}

const listRequest = "GET /api/v1/devices HTTP/1.1\r\nHost: mesh\r\n\r\n"

func TestNodeAnswersOnlyItsMainServer(t *testing.T) {
	main, stranger, member := peer(1, true), peer(2, false), peer(3, false)
	r := &roster{}
	n, ln := newNode(t, r)
	n.Sync(t.Context())
	if n.Listening() {
		t.Fatal("listening without a main server")
	}
	r.set(main, member)
	var seen http.Header
	var who auth.Principal
	n.API.Mux.Handle("GET /api/v1/devices", n.API.Raw(scopeRead, func(w http.ResponseWriter, req *http.Request) {
		seen = req.Header
		who, _ = api.PrincipalFrom(req.Context())
		_, _ = io.WriteString(w, "[]")
	}))
	n.Sync(t.Context())
	c, err := ln.dial(main.Key)
	if err != nil {
		t.Fatal(err)
	}
	forged := strings.Replace(listRequest, "\r\n\r\n", "\r\nAuthorization: Bearer x\r\nCookie: popcan_session=x\r\nX-Forwarded-Proto: https\r\n\r\n", 1)
	if code, body := ask(t, c, forged); code != http.StatusOK || body != "[]" {
		t.Fatalf("main server: %d %q", code, body)
	}
	if seen.Get("Cookie") != "" || seen.Get("X-Forwarded-Proto") != "" || who.Kind != "server" || who.TokenID != main.ID || who.Can("settings.read") || who.Can("servers.read") {
		t.Fatalf("headers %v, principal %+v", seen, who)
	}
	for _, p := range []Peer{stranger, member} {
		c, err := ln.dial(p.Key)
		if err != nil {
			t.Fatal(err)
		}
		if code, _ := ask(t, c, listRequest); code != 0 {
			t.Fatalf("a key that is not the main server got %d", code)
		}
	}
	r.set(member)
	if code, _ := ask(t, c, listRequest); code != http.StatusForbidden {
		t.Fatalf("a removed main server on an open stream got %d", code)
	}
	r.set(main)
	c2, _ := ln.dial(main.Key)
	if code, _ := ask(t, c2, listRequest); code != http.StatusOK {
		t.Fatalf("again: %d", code)
	}
	r.set()
	n.Sync(t.Context())
	if _, err := c2.Read(make([]byte, 1)); err == nil || n.Listening() {
		t.Fatal("the stream outlived the removal")
	}
}

func TestNodeRosterErrorsRefuse(t *testing.T) {
	main := peer(1, true)
	r := &roster{list: []Peer{main}}
	n, ln := newNode(t, r)
	n.Sync(t.Context())
	r.mu.Lock()
	r.err = errors.New("database is locked")
	r.mu.Unlock()
	c, err := ln.dial(main.Key)
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := ask(t, c, listRequest); code != 0 {
		t.Fatalf("got %d", code)
	}
}

func TestNodeLimits(t *testing.T) {
	main := peer(1, true)
	r := &roster{list: []Peer{main}}
	n, ln := newNode(t, r)
	n.Sync(t.Context())
	open := make([]net.Conn, 0, maxNodeConns)
	for range maxNodeConns {
		c, err := ln.dial(main.Key)
		if err != nil {
			t.Fatal(err)
		}
		open = append(open, c)
	}
	extra, err := ln.dial(main.Key)
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := ask(t, extra, listRequest); code != 0 || n.conns.count() != maxNodeConns {
		t.Fatalf("over the cap: %d, %d open", code, n.conns.count())
	}
	code, _ := ask(t, open[0], "GET /api/v1/devices HTTP/1.1\r\nHost: mesh\r\n\r\n")
	if code != http.StatusNotFound {
		t.Fatalf("within the cap: %d", code)
	}
	for _, path := range []string{"/api/v1/settings", "/api/v1/servers", "/api/v1/devices/dabc/files", "/api/openapi.json", "/mcp"} {
		if code, _ := ask(t, open[1], "GET "+path+" HTTP/1.1\r\nHost: mesh\r\n\r\n"); code != http.StatusNotFound {
			t.Fatalf("%s: %d", path, code)
		}
	}
	go func() {
		_, _ = io.WriteString(open[2], "GET /api/v1/devices HTTP/1.1\r\nHost: mesh\r\nX: "+strings.Repeat("a", 64<<10)+"\r\n\r\n")
	}()
	_ = open[2].SetDeadline(time.Now().Add(5 * time.Second))
	res, err := http.ReadResponse(bufio.NewReader(open[2]), nil)
	if err != nil || res.StatusCode != http.StatusRequestHeaderFieldsTooLarge {
		t.Fatalf("huge headers: %v", err)
	}
}

type hubRig struct {
	*apitest.Env
	h     *Hub
	r     *roster
	on    bool
	dials int
	mu    sync.Mutex
}

func newHub(t *testing.T, node Peer, serve func(net.Conn)) *hubRig {
	t.Helper()
	e := &hubRig{Env: apitest.New(t), r: &roster{list: []Peer{node}}, on: true}
	e.h = NewHub(e.API, HubOptions{
		Roster: e.r.get,
		On: func(context.Context) bool {
			e.mu.Lock()
			defer e.mu.Unlock()
			return e.on
		},
		Dial: func(_ context.Context, key relay.EndpointID) (net.Conn, error) {
			e.mu.Lock()
			e.dials++
			e.mu.Unlock()
			if key != node.Key || serve == nil {
				return nil, errors.New("unreachable")
			}
			near, far := net.Pipe()
			go func() { defer far.Close(); serve(far) }()
			return near, nil
		},
	})
	t.Cleanup(func() { _ = e.h.Close() })
	e.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if Remote(r.URL.Path) {
			e.h.ServeHTTP(w, r)
			return
		}
		e.API.Mux.ServeHTTP(w, r)
	}))
	e.Owner()
	return e
}

func (e *hubRig) count() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.dials
}

func answers(requests chan<- *http.Request, reply func(*http.Request) string) func(net.Conn) {
	return func(c net.Conn) {
		br := bufio.NewReader(c)
		for {
			req, err := http.ReadRequest(br)
			if err != nil {
				return
			}
			_, _ = io.Copy(io.Discard, req.Body)
			if requests != nil {
				requests <- req
			}
			if _, err := io.WriteString(c, reply(req)); err != nil {
				return
			}
		}
	}
}

func httpAnswer(status, headers, body string) string {
	return fmt.Sprintf("HTTP/1.1 %s\r\nContent-Length: %d\r\n%s\r\n%s", status, len(body), headers, body)
}

func (e *hubRig) raw(t *testing.T, method, path string, h http.Header) *http.Response {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), method, e.Server.URL+path, nil)
	maps.Copy(req.Header, h)
	res, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	return res
}

func TestHubHidesTheOwnersCredentials(t *testing.T) {
	node := peer(5, false)
	requests := make(chan *http.Request, 1)
	e := newHub(t, node, answers(requests, func(*http.Request) string { return httpAnswer("200 OK", "Content-Type: application/json\r\n", "{}") }))
	path := "/api/v1/devices/" + FormatID("dabc", node.ID) + "/notifications/a%2Fb"
	res := e.raw(t, http.MethodDelete, path+"?x=1", http.Header{"Cookie": {"popcan_session=" + e.Token}, "X-Popcan": {"1"}, "X-Evil": {"1"}})
	if res.StatusCode != http.StatusOK {
		t.Fatal(res.Status)
	}
	got := <-requests
	if got.RequestURI != "/api/v1/devices/dabc/notifications/a%2Fb?x=1" || got.Method != http.MethodDelete {
		t.Fatalf("%s %s", got.Method, got.RequestURI)
	}
	for _, h := range []string{"Cookie", "Authorization", "X-Popcan", "X-Evil", "Origin", "X-Forwarded-For"} {
		if got.Header.Get(h) != "" {
			t.Errorf("%s reached the other server", h)
		}
	}
}

func TestHubKeepsOwnerFields(t *testing.T) {
	node := peer(5, false)
	requests := make(chan *http.Request, 4)
	e := newHub(t, node, answers(requests, func(*http.Request) string { return httpAnswer("200 OK", "Content-Type: application/json\r\n", "{}") }))
	path := "/api/v1/devices/" + FormatID("dabc", node.ID) + "/prefs"
	_, writer, err := e.Auth.CreateAPIToken(t.Context(), "w", []string{"devices.read", "devices.write"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, token, body string
		want              int
	}{
		{"owner", e.Token, `{"grantPermissions":"all"}`, http.StatusOK},
		{"token", writer, `{"grantPermissions":"all"}`, http.StatusForbidden},
		{"token, other case", writer, `{"GrantPermissions":"all"}`, http.StatusForbidden},
		{"token, other field", writer, `{"idleMinutes":20}`, http.StatusOK},
	} {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPatch, e.Server.URL+path, strings.NewReader(c.body))
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != c.want {
			t.Errorf("%s: %d, want %d", c.name, res.StatusCode, c.want)
		}
		if c.want == http.StatusOK {
			<-requests
		}
	}
}

func TestHubProxiesTrafficCapture(t *testing.T) {
	node := peer(5, false)
	requests := make(chan *http.Request, 2)
	e := newHub(t, node, answers(requests, func(*http.Request) string {
		return httpAnswer("200 OK", "Content-Type: application/json\r\n", `{"state":"on"}`)
	}))
	for _, rest := range []string{"/traffic/capture", "/traffic/capture/com.example.shop"} {
		res := e.raw(t, http.MethodGet, "/api/v1/devices/"+FormatID("dabc", node.ID)+rest, http.Header{"Cookie": {"popcan_session=" + e.Token}})
		if res.StatusCode != http.StatusOK {
			t.Fatal(rest, res.Status)
		}
		if got := <-requests; got.RequestURI != "/api/v1/devices/dabc"+rest {
			t.Fatal(got.RequestURI)
		}
	}
}

func TestHubNeedsTheOwner(t *testing.T) {
	node := peer(5, false)
	e := newHub(t, node, nil)
	base := "/api/v1/devices/" + FormatID("dabc", node.ID)
	_, reader, err := e.Auth.CreateAPIToken(t.Context(), "r", []string{"devices.read"})
	if err != nil {
		t.Fatal(err)
	}
	_, writer, err := e.Auth.CreateAPIToken(t.Context(), "w", []string{"devices.read", "devices.write"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		method, path string
		h            http.Header
		want         int
	}{
		{http.MethodGet, "/state", nil, 401},
		{http.MethodPost, "/stop", http.Header{"Cookie": {"popcan_session=" + e.Token}}, 403},
		{http.MethodGet, "/state", http.Header{"Cookie": {"popcan_session=" + e.Token}, "Origin": {"https://evil.example"}}, 403},
		{http.MethodPost, "/stop", http.Header{"Authorization": {"Bearer " + reader}}, 403},
		{http.MethodGet, "/displays/0/video", http.Header{"Authorization": {"Bearer " + reader}}, 403},
		{http.MethodGet, "/displays/0/video", http.Header{"Authorization": {"Bearer " + e.Token}}, 426},
		{http.MethodPost, "/extras/microg", http.Header{"Authorization": {"Bearer " + writer}}, 403},
		{http.MethodDelete, "/extras/aurora", http.Header{"Authorization": {"Bearer " + writer}}, 403},
		{http.MethodGet, "/state", http.Header{"Authorization": {"Bearer " + reader}}, 503},
	} {
		if res := e.raw(t, c.method, base+c.path, c.h); res.StatusCode != c.want {
			t.Errorf("%s %s: %d, want %d", c.method, c.path, res.StatusCode, c.want)
		}
	}
	if e.count() != 1 {
		t.Fatalf("%d dials for one allowed request", e.count())
	}
	owner := http.Header{"Authorization": {"Bearer " + e.Token}}
	for _, v := range []string{"dabc." + peer(6, false).ID, "dabc.pop1nope", "d-b." + node.ID, "dabc." + strings.ToUpper(node.ID)} {
		if res := e.raw(t, http.MethodGet, "/api/v1/devices/"+v+"/state", owner); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", v[:8], res.StatusCode)
		}
	}
	main := node
	main.Main = true
	e.r.set(main)
	if res := e.raw(t, http.MethodGet, base+"/state", owner); res.StatusCode != http.StatusNotFound {
		t.Fatalf("a main server is no node: %d", res.StatusCode)
	}
	if e.count() != 1 {
		t.Fatal("dialed a server outside the roster")
	}
}

func TestHostileNodeAnswers(t *testing.T) {
	node := peer(5, false)
	html := "<script>fetch('/api/v1/settings')</script>"
	for name, c := range map[string]struct {
		reply string
		want  int
		typ   string
	}{
		"html":          {httpAnswer("200 OK", "Content-Type: text/html\r\nSet-Cookie: popcan_session=evil\r\nContent-Security-Policy: default-src *\r\nAccess-Control-Allow-Origin: *\r\nServiceWorker-Allowed: /\r\n", html), 200, "application/octet-stream"},
		"svg":           {httpAnswer("200 OK", "Content-Type: image/svg+xml\r\n", html), 200, "application/octet-stream"},
		"error page":    {httpAnswer("500 Oops", "Content-Type: text/html; charset=utf-8\r\n", html), 500, "application/octet-stream"},
		"redirect":      {httpAnswer("302 Found", "Location: https://evil.example/\r\n", ""), 502, "application/problem+json"},
		"signed out":    {httpAnswer("401 Unauthorized", "", ""), 502, "application/problem+json"},
		"upgrade":       {"HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n", 502, "application/problem+json"},
		"early hints":   {"HTTP/1.1 103 Early Hints\r\nLink: </evil>; rel=preload\r\nSet-Cookie: a=b\r\n\r\n" + httpAnswer("200 OK", "Content-Type: application/json\r\n", "{}"), 200, "application/json"},
		"no framing":    {"HTTP/1.1 200 OK\r\nConnection: close\r\nContent-Type: application/json\r\n\r\n{}", 502, "application/problem+json"},
		"garbage":       {"not http at all\r\n\r\n", 503, "application/problem+json"},
		"huge headers":  {"HTTP/1.1 200 OK\r\nX: " + strings.Repeat("a", 1<<20) + "\r\n\r\n", 503, "application/problem+json"},
		"plain trailer": {"HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nTransfer-Encoding: chunked\r\nTrailer: Set-Cookie\r\n\r\n2\r\n{}\r\n0\r\nSet-Cookie: a=b\r\n\r\n", 200, "application/json"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newHub(t, node, func(conn net.Conn) {
				if _, err := http.ReadRequest(bufio.NewReader(conn)); err == nil {
					_, _ = io.WriteString(conn, c.reply)
				}
			})
			res := e.raw(t, http.MethodGet, "/api/v1/devices/"+FormatID("dabc", node.ID)+"/state", http.Header{"Authorization": {"Bearer " + e.Token}})
			_, _ = io.Copy(io.Discard, res.Body)
			if res.StatusCode != c.want || res.Header.Get("Content-Type") != c.typ {
				t.Fatalf("%d %s", res.StatusCode, res.Header.Get("Content-Type"))
			}
			for _, h := range []string{"Set-Cookie", "Access-Control-Allow-Origin", "ServiceWorker-Allowed", "Location", "Link", "Trailer"} {
				if res.Header.Get(h) != "" || res.Trailer.Get(h) != "" {
					t.Errorf("%s reached the browser", h)
				}
			}
			if res.StatusCode != http.StatusBadGateway && res.StatusCode != http.StatusServiceUnavailable &&
				(res.Header.Get("Content-Security-Policy") != "default-src 'none'; sandbox" || res.Header.Get("X-Content-Type-Options") != "nosniff") {
				t.Error("the answer could run in the panel's origin")
			}
		})
	}
}

func TestHubLists(t *testing.T) {
	node := peer(5, false)
	var mu sync.Mutex
	body := `[{"id":"dabc","name":"Pixel","kind":"phone","state":"running","connected":true}]`
	e := newHub(t, node, answers(nil, func(*http.Request) string {
		mu.Lock()
		defer mu.Unlock()
		return httpAnswer("200 OK", "Content-Type: application/json\r\n", body)
	}))
	now := time.Unix(1_800_000_000, 0)
	e.h.opt.Now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	pass := func(d time.Duration, next string) {
		mu.Lock()
		defer mu.Unlock()
		now, body = now.Add(d), next
	}
	get := func() ServerDevices {
		t.Helper()
		l, err := e.h.Devices(t.Context())
		if err != nil || len(l) != 1 {
			t.Fatalf("%v %d", err, len(l))
		}
		return l[0]
	}
	if v := get(); v.State != StateOnline || len(v.Devices) != 1 || v.Devices[0].ID != FormatID("dabc", node.ID) || v.Name != "Office" {
		t.Fatalf("%+v", v)
	}
	pass(time.Second, "nonsense")
	if v := get(); v.State != StateOnline {
		t.Fatal("asked again at once")
	}
	pass(freshFor, "nonsense")
	if v := get(); v.State != StateOffline || len(v.Devices) != 0 {
		t.Fatalf("%+v", v)
	}
	pass(retryAfter/2, "[]")
	if v := get(); v.State != StateOffline {
		t.Fatal("asked an unreachable server again too soon")
	}
	pass(retryAfter, "[]")
	if v := get(); v.State != StateOnline {
		t.Fatalf("%+v", v)
	}
	dials := e.count()
	e.mu.Lock()
	e.on = false
	e.mu.Unlock()
	pass(time.Hour, "[]")
	if v := get(); v.State != StateOff || e.count() != dials {
		t.Fatalf("%+v", v)
	}
	e.r.set()
	e.h.Sync(t.Context())
	if e.h.conns.count() != 0 {
		t.Fatal("connections to a removed server")
	}
}

func TestParseID(t *testing.T) {
	s := peer(5, false).ID
	if d, v, ok := ParseID(FormatID("dabc", s)); !ok || d != "dabc" || v != s {
		t.Fatal("round trip")
	}
	for _, bad := range []string{"", "dabc", "dabc.", "." + s, "DABC." + s, "dabc." + s + "x", "dabc." + s[:61], "dabc." + strings.ToUpper(s), "dabc.x." + s} {
		if _, _, ok := ParseID(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
	for path, want := range map[string]bool{
		"/api/v1/devices/dabc." + s + "/state": true, "/api/v1/devices/dabc." + s: true, "/api/v1/devices/dabc/apps/com.example": false,
		"/api/v1/devices": false, "/api/v1/devices/../settings": false, "/api/v1/settings/link.relay": false,
		"/api/v1/apps-data/dabc." + s + "/com.example/tables": true, "/api/v1/apps-data/dabc/com.example/tables": false, "/api/v1/apps-data": false,
	} {
		if Remote(path) != want {
			t.Errorf("%s: %v", path, !want)
		}
	}
}

func TestDecodeDevices(t *testing.T) {
	s := peer(5, false).ID
	list, err := DecodeDevices([]byte(`[
		{"id":"da","name":"\u202eevil\u0000","kind":"phone","state":"stopped","desired":"x","connected":true,"ready":true,"image":"<evil>","identity":{"model":"x"},"features":["screen","<b>","`+strings.Repeat("a", 65)+`"],"created":"2026-01-02T03:04:05Z"},
		{"id":"da","name":"twice","kind":"phone","state":"running"},
		{"id":"../x","name":"path","kind":"phone","state":"running"},
		{"id":"db","name":"","kind":"tablet","state":"running","resources":{"cpuMillis":-1}},
		{"id":"dc","name":"car","kind":"car","state":"running"},
		{"id":7}, null, "x"]`), s)
	if err != nil || len(list) != 2 {
		t.Fatalf("%v %d", err, len(list))
	}
	a, b := list[0], list[1]
	if a.Name != "evil" || a.Connected || a.Ready || a.Image != "" || len(a.Identity) != 0 || a.Desired != "stopped" || len(a.Features) != 1 || b.Name != "db" {
		t.Fatalf("%+v %+v", a, b)
	}
	for _, bad := range []string{"", "null", "{}", "[", `"x"`, "[]" + strings.Repeat(" ", maxList)} {
		if _, err := DecodeDevices([]byte(bad), s); err == nil {
			t.Errorf("accepted %.10q", bad)
		}
	}
	var many strings.Builder
	many.WriteString("[" + strings.Repeat(`{"id":"dX"},`, 5))
	for i := range 100 {
		fmt.Fprintf(&many, `{"id":"d%d","name":"n","kind":"phone","state":"running"},`, i)
	}
	if list, err := DecodeDevices([]byte(strings.TrimSuffix(many.String(), ",")+"]"), s); err != nil || len(list) != maxDevices {
		t.Fatalf("%v %d", err, len(list))
	}
}

func TestNodeListensOnlyForItsMainServer(t *testing.T) {
	first, second, member := peer(1, true), peer(2, true), peer(3, false)
	r := &roster{}
	var mu sync.Mutex
	var opened [][]relay.EndpointID
	var lns []*pipeListener
	n := NewNode(NodeOptions{Roster: r.get, Listen: func(mains []relay.EndpointID) (net.Listener, error) {
		mu.Lock()
		defer mu.Unlock()
		opened = append(opened, mains)
		lns = append(lns, newListener())
		return lns[len(lns)-1], nil
	}})
	t.Cleanup(func() { _ = n.Close() })
	r.set(first, member)
	n.Sync(t.Context())
	n.Sync(t.Context())
	r.set(second, member)
	n.Sync(t.Context())
	mu.Lock()
	defer mu.Unlock()
	if len(opened) != 2 || len(opened[0]) != 1 || opened[0][0] != first.Key || len(opened[1]) != 1 || opened[1][0] != second.Key {
		t.Fatalf("listened for %v", opened)
	}
	select {
	case <-lns[0].done:
	default:
		t.Fatal("the listener of the old main server stayed open")
	}
}

func TestDecodeDevice(t *testing.T) {
	s := peer(5, false).ID
	d, err := DecodeDevice([]byte(`{"id":"dabc","name":"Pixel","kind":"phone","state":"running","image":"ghcr.io/popcan-app/device:16","imageId":"sha256:ab"}`), s)
	if err != nil || d.ID != FormatID("dabc", s) || d.Image != "ghcr.io/popcan-app/device:16" || d.ImageID != "sha256:ab" {
		t.Fatalf("%v %+v", err, d)
	}
	for _, bad := range []string{"", "[]", `{"id":"../x","kind":"phone","state":"running"}`, `{"id":"dabc","kind":"car","state":"running"}`, `{"id":"dabc"` + strings.Repeat(" ", maxList) + `}`} {
		if _, err := DecodeDevice([]byte(bad), s); err == nil {
			t.Errorf("accepted %.20q", bad)
		}
	}
}

func TestDecodeAppsData(t *testing.T) {
	s := peer(5, false).ID
	list, err := DecodeAppsData([]byte(`[
		{"id":"dabc","name":"Pixel","kind":"phone","online":true,"source":"live","error":"<b>","apps":[
			{"package":"com.example.notes","label":"\u202eNotes","copiedAt":-5,"databases":[
				{"path":"data/databases/notes.db","size":10,"copied":true},
				{"path":"data/databases/notes.db","size":10},
				{"path":"data/../../etc/passwd"},
				{"path":"/abs"},
				{"path":"cache/x.db"},
				{"path":"user_de/databases/a\u0000.db"}
			]},
			{"package":"../evil","databases":[]},
			{"package":"com.example.notes","databases":[]}
		]},
		{"id":"dabc","kind":"phone","source":"live","apps":[]},
		{"id":"dx","kind":"phone","source":"guess","apps":[]},
		null, 7]`), s)
	if err != nil || len(list) != 1 {
		t.Fatalf("%v %+v", err, list)
	}
	d := list[0]
	if d.ID != FormatID("dabc", s) || d.Error != "" || len(d.Apps) != 1 || d.Apps[0].Label != "Notes" || d.Apps[0].CopiedAt != 0 || len(d.Apps[0].Databases) != 1 {
		t.Fatalf("%+v", d)
	}
	for _, bad := range []string{"", "{}", "null", "[" + strings.Repeat(" ", maxList) + "]"} {
		if _, err := DecodeAppsData([]byte(bad), s); err == nil {
			t.Errorf("accepted %.20q", bad)
		}
	}
}

func TestSafeDisposition(t *testing.T) {
	for in, want := range map[string]string{
		`attachment; filename="notes.db"`:                       `attachment; filename=notes.db`,
		`attachment; filename*=UTF-8''%D1%84%D0%B0%D0%B9%D0%BB`: `attachment; filename*=utf-8''%D1%84%D0%B0%D0%B9%D0%BB`,
		`attachment; filename="../../etc/passwd"`:               `attachment; filename=.._.._etc_passwd`,
		`inline; filename="x.html"`:                             ``,
		`attachment`:                                            `attachment`,
		`attachment; filename="a\r\nSet-Cookie: x"`:             `attachment; filename="ar_nSet-Cookie: x"`,
		``: ``,
	} {
		got := safeDisposition(in)
		if strings.ContainsAny(got, "\r\n") || (want != "" && got == "") || (want == "" && got != "") {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestPoolHandsOutIdleConnections(t *testing.T) {
	now := time.Unix(1000, 0)
	p := newPool(func() time.Time { return now })
	key := peer(3, false).Key
	near, far := net.Pipe()
	if !p.offer(near, key) || !p.attached(key) {
		t.Fatal("offer")
	}
	got := make(chan byte, 1)
	go func() {
		var b [1]byte
		_, _ = far.Read(b[:])
		got <- b[0]
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	c, ok := p.take(ctx, key)
	if !ok || c != near || <-got != takeMarker {
		t.Fatal("take")
	}
	short, stop := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer stop()
	if _, ok := p.take(short, key); ok {
		t.Fatal("took a connection that was not offered")
	}
	now = now.Add(attachedFor)
	if p.attached(key) {
		t.Fatal("still attached long after the last offer")
	}
	_ = far.Close()
	_ = near.Close()
}

func TestPoolDropsDeadAndLimits(t *testing.T) {
	p := newPool(time.Now)
	key, other := peer(3, false).Key, peer(4, false).Key
	var fars []net.Conn
	for range maxIdlePerServer {
		near, far := net.Pipe()
		fars = append(fars, far)
		if !p.offer(near, key) {
			t.Fatal("offer")
		}
	}
	near, far := net.Pipe()
	if p.offer(near, key) {
		t.Fatal("more idle connections than the cap")
	}
	_, _ = near.Close(), far.Close()
	_ = fars[0].Close()
	deadline := time.Now().Add(5 * time.Second)
	for {
		p.mu.Lock()
		n := len(p.idle[key])
		p.mu.Unlock()
		if n == maxIdlePerServer-1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("a dead idle connection stayed in the pool")
		}
		time.Sleep(time.Millisecond)
	}
	p.drop(func(k relay.EndpointID) bool { return k == other })
	if p.attached(key) {
		t.Fatal("attached after drop")
	}
	p.close()
	n2, f2 := net.Pipe()
	defer func() { _, _ = n2.Close(), f2.Close() }()
	if p.offer(n2, other) {
		t.Fatal("offer after close")
	}
}
