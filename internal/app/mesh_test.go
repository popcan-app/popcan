package app

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/contracts/join"
	"github.com/popcan-app/contracts/relay"

	"github.com/popcan-app/popcan/internal/api/peersapi"
	"github.com/popcan-app/popcan/internal/audit"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/link/iroh"
	"github.com/popcan-app/popcan/internal/link/iroh/irohtest"
	"github.com/popcan-app/popcan/internal/mesh"
	"github.com/popcan-app/popcan/internal/peers"
	"github.com/popcan-app/popcan/internal/settings"
	"github.com/popcan-app/popcan/internal/store"
)

func TestMain(m *testing.M) {
	if code, ok := irohtest.Helper(); ok {
		os.Exit(code)
	}
	os.Exit(m.Run())
}

type testPortal struct {
	real    iroh.Portal
	url     string
	issuer  ed25519.PrivateKey
	tickets atomic.Int64

	mu      sync.Mutex
	held    string
	heldFor string
}

func (p *testPortal) RelayOn(ctx context.Context) bool { return p.real.RelayOn(ctx) }

func (p *testPortal) Relays(ctx context.Context) []string {
	if !p.real.RelayOn(ctx) {
		return nil
	}
	return []string{p.url}
}

func (p *testPortal) RelayTicket(_ context.Context, key ed25519.PrivateKey) (relay.TicketResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	defer p.tickets.Add(1)
	if p.held != "" && p.heldFor == string(key.Public().(ed25519.PublicKey)) {
		return relay.NewTicketResponse(p.held)
	}
	now := time.Now().UTC().Truncate(time.Second)
	tk, err := relay.Issue(p.issuer, relay.Claims{EndpointID: relay.EndpointID(key.Public().(ed25519.PublicKey)), IssuedAt: now, ExpiresAt: now.Add(relay.Lifetime)})
	if err != nil {
		return relay.TicketResponse{}, err
	}
	p.held, p.heldFor = tk, string(key.Public().(ed25519.PublicKey))
	return relay.NewTicketResponse(tk)
}

type server struct {
	t      *testing.T
	a      *App
	portal *testPortal
	http   *httptest.Server
	token  string
	stop   func()
}

type serverConfig struct {
	name   string
	url    string
	helper string
	probe  func(context.Context, string) bool
	seed   byte
	relay  bool
}

func startServer(t *testing.T, c serverConfig) *server {
	t.Helper()
	ctx := t.Context()
	dir, err := os.MkdirTemp("", "pc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "popcan.db")
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	seed := settings.New(st.Q, time.Now, settings.Builtin)
	for k, v := range map[string]string{
		"devices.provider": "fake", "server.name": c.name, "link.relay": strconv.FormatBool(c.relay), "link.joinListen": "127.0.0.1:0",
		"link.news": "false", "link.achievements": "false", "link.hosting": "false",
	} {
		if err := seed.Set(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	_ = st.Close()
	s := &server{t: t}
	s.a, err = build(ctx, config.Config{DataDir: dir, Listen: ":0"}, path, store.NopLogger(), func(o *iroh.Options) {
		s.portal = &testPortal{real: o.Portal, url: c.url, issuer: ed25519.NewKeyFromSeed(bytes.Repeat([]byte{c.seed}, ed25519.SeedSize))}
		o.Portal, o.Binary, o.Probe, o.Poll, o.Bind = s.portal, c.helper, c.probe, 50*time.Millisecond, "127.0.0.1:0"
	})
	if err != nil {
		t.Fatal(err)
	}
	run, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); s.a.Iroh.Run(run) }()
	s.http = httptest.NewServer(s.a.Handler())
	s.stop = func() {
		s.http.CloseClientConnections()
		cancel()
		<-done
		_ = s.a.Close()
		s.http.Close()
	}
	t.Cleanup(func() {
		if s.stop != nil {
			s.stop()
		}
	})
	setup, err := s.a.Auth.NewSetupToken(ctx, auth.PurposeSetup, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if s.token, err = s.a.Auth.Setup(ctx, setup, "Owner", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	return s
}

func (s *server) do(method, path, body string, out any) int {
	s.t.Helper()
	req, _ := http.NewRequestWithContext(s.t.Context(), method, s.http.URL+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+s.token)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := s.http.Client().Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	if out != nil && res.StatusCode < 300 {
		if err := json.Unmarshal(b, out); err != nil {
			s.t.Fatalf("%s %s: %s", method, path, b)
		}
	}
	return res.StatusCode
}

func until(t *testing.T, what string, f func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatalf("%s: timed out", what)
}

func (s *server) relayOn() {
	s.t.Helper()
	until(s.t, "relay", func() bool { return s.a.Peers.RelayState(s.t.Context()) == peers.RelayOn })
}

func (s *server) attempt(a peers.Attempt, state string) peers.Attempt {
	s.t.Helper()
	until(s.t, "join "+state, func() bool {
		s.do(http.MethodGet, "/api/v1/servers/join/"+a.ID, "", &a)
		return a.State == state || a.State == "failed"
	})
	if a.State != state {
		s.t.Fatalf("join %s: %s", a.State, a.Reason)
	}
	return a
}

func (s *server) pending() peers.Pending {
	s.t.Helper()
	var list []peers.Pending
	until(s.t, "pending join", func() bool {
		s.do(http.MethodGet, "/api/v1/servers/pending", "", &list)
		return len(list) == 1
	})
	return list[0]
}

func joinToken(text string) string {
	b, _ := json.Marshal(map[string]string{"token": text})
	return string(b)
}

func pair(t *testing.T, main, node *server) {
	t.Helper()
	var tok peers.Token
	if c := main.do(http.MethodPost, "/api/v1/servers/tokens", "", &tok); c != http.StatusOK {
		t.Fatalf("token: %d", c)
	}
	var a peers.Attempt
	if c := node.do(http.MethodPost, "/api/v1/servers/join", joinToken(tok.Text), &a); c != http.StatusOK {
		t.Fatalf("join: %d", c)
	}
	a = node.attempt(a, "compare")
	p := main.pending()
	if a.Fingerprint != p.Fingerprint || !slices.Equal(a.Emoji, p.Emoji) || len(p.Emoji) != 4 {
		t.Fatal("the two servers show different codes")
	}
	accept := fmt.Sprintf(`{"accept":true,"fingerprint":%q}`, p.Fingerprint)
	if c := main.do(http.MethodPost, "/api/v1/servers/pending/"+p.ID, accept, nil); c != http.StatusNoContent {
		t.Fatalf("approve: %d", c)
	}
	node.attempt(a, "joined")
	until(t, "node listening", node.a.Node.Listening)
}

func (s *server) devices(want string) []mesh.ServerDevices {
	s.t.Helper()
	var list []mesh.ServerDevices
	until(s.t, "server "+want, func() bool {
		list = nil
		s.do(http.MethodGet, "/api/v1/servers/devices", "", &list)
		return len(list) == 1 && list[0].State == want
	})
	return list
}

func fakeRelay(t *testing.T) (*irohtest.Relay, func(name string, seed byte, on bool) *server) {
	t.Helper()
	r, err := irohtest.NewRelay()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	return r, func(name string, seed byte, on bool) *server {
		return startServer(t, serverConfig{name: name, url: r.URL(), helper: os.Args[0], seed: seed, relay: on, probe: func(context.Context, string) bool { return true }})
	}
}

func useDevices(t *testing.T, main, node *server) string {
	t.Helper()
	var d fleet.Device
	if c := node.do(http.MethodPost, "/api/v1/devices", `{"name":"Pixel","kind":"phone","start":true}`, &d); c != http.StatusOK {
		t.Fatalf("create: %d", c)
	}
	var remote fleet.Device
	until(t, "remote device connected", func() bool {
		list := main.devices(mesh.StateOnline)
		if len(list[0].Devices) != 1 {
			return false
		}
		remote = list[0].Devices[0]
		return remote.Connected
	})
	if remote.ID != mesh.FormatID(d.ID, node.a.Peers.ID()) || remote.Name != "Pixel" {
		t.Fatalf("remote device %s %s", remote.ID, remote.Name)
	}
	base := "/api/v1/devices/" + remote.ID
	var screen struct {
		ID int `json:"id"`
	}
	if c := main.do(http.MethodPost, base+"/displays", `{}`, &screen); c != http.StatusOK {
		t.Fatalf("display: %d", c)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	ws, res, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(main.http.URL, "http")+fmt.Sprintf("%s/displays/%d/stream?fps=10", base, screen.ID), &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + main.token}}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Body != nil {
		_ = res.Body.Close()
	}
	defer func() { _ = ws.CloseNow() }()
	ws.SetReadLimit(8 << 20)
	typ, b, err := ws.Read(ctx)
	if err != nil || typ != websocket.MessageText || !strings.Contains(string(b), `"size"`) {
		t.Fatalf("size notice: %v %s", err, b)
	}
	for range 3 {
		if typ, b, err = ws.Read(ctx); err != nil || typ != websocket.MessageBinary || !bytes.HasPrefix(b, []byte{0xff, 0xd8}) {
			t.Fatalf("frame: %v %d bytes", err, len(b))
		}
	}
	before := auditCount(t, node, "devices-input-tap")
	if err := ws.Write(ctx, websocket.MessageText, []byte(`{"type":"tap","x":5,"y":5}`)); err != nil {
		t.Fatal(err)
	}
	if c := main.do(http.MethodPost, fmt.Sprintf("%s/displays/%d/tap", base, screen.ID), `{"x":10,"y":20}`, nil); c != http.StatusNoContent {
		t.Fatalf("tap: %d", c)
	}
	if auditCount(t, node, "devices-input-tap") != before+1 || auditCount(t, main, "devices-input-tap") == 0 {
		t.Fatal("the tap is not in both logs")
	}
	return remote.ID
}

func auditCount(t *testing.T, s *server, action string) int {
	t.Helper()
	var page struct {
		Entries []audit.AuditEntry `json:"entries"`
	}
	s.do(http.MethodGet, "/api/v1/audit", "", &page)
	n := 0
	for _, e := range page.Entries {
		if e.Action == action {
			n++
		}
	}
	return n
}

func TestJoinAndUseDevicesOverTheRelay(t *testing.T) {
	r, start := fakeRelay(t)
	main, node := start("Home", 1, true), start("Office", 2, true)
	main.relayOn()
	node.relayOn()
	pair(t, main, node)
	ms, ns := roster(t, main), roster(t, node)
	if len(ms) != 1 || ms[0].Role != peers.RoleMember || ms[0].ID != node.a.Peers.ID() || ms[0].Address != "" {
		t.Fatalf("main roster %+v", ms)
	}
	if len(ns) != 1 || ns[0].Role != peers.RoleMain || ns[0].ID != main.a.Peers.ID() {
		t.Fatalf("node roster %+v", ns)
	}
	if r.Dials() == 0 {
		t.Fatal("the join did not use the relay")
	}
	dev := useDevices(t, main, node)

	t.Run("routes of the device's own server", func(t *testing.T) {
		for _, c := range []struct {
			method, path, body string
			want               int
		}{
			{http.MethodGet, "/snapshots", "", http.StatusOK},
			{http.MethodGet, "/ui", "", http.StatusOK},
			{http.MethodGet, "/files?path=/", "", http.StatusOK},
			{http.MethodGet, "/traffic/ca", "", http.StatusOK},
			{http.MethodGet, "/camera", "", http.StatusOK},
			{http.MethodGet, "/traffic/flows", "", http.StatusOK},
			{http.MethodPost, "/files/transfer", "{}", http.StatusNotFound},
		} {
			if got := main.do(c.method, "/api/v1/devices/"+dev+c.path, c.body, nil); got != c.want {
				t.Errorf("%s %s: %d", c.method, c.path, got)
			}
		}
	})
	t.Run("both keys rotate", func(t *testing.T) {
		var r peersapi.Rotated
		if c := main.do(http.MethodPost, "/api/v1/servers/rotate-key", `{}`, &r); c != http.StatusOK || r.State != "done" || len(r.Unreached) != 0 {
			t.Fatalf("main rotation: %d %+v", c, r)
		}
		until(t, "the helper uses the new key", func() bool { return main.a.Iroh.ID() == relay.EndpointID(main.a.Peers.PublicKey()) })
		main.relayOn()
		oldNode := node.a.Peers.ID()
		if c := node.do(http.MethodPost, "/api/v1/servers/rotate-key", `{}`, &r); c != http.StatusOK || r.State != "waiting" {
			t.Fatalf("node rotation: %d %+v", c, r)
		}
		until(t, "the main server pins the node's new key", func() bool {
			main.do(http.MethodGet, "/api/v1/servers/devices", "", nil)
			return node.a.Peers.ID() != oldNode && roster(t, main)[0].ID == node.a.Peers.ID()
		})
		until(t, "the node's helper uses the new key", func() bool { return node.a.Iroh.ID() == relay.EndpointID(node.a.Peers.PublicKey()) })
		dev = mesh.FormatID(strings.SplitN(dev, ".", 2)[0], node.a.Peers.ID())
		until(t, "the device over the relay again", func() bool {
			return main.do(http.MethodGet, "/api/v1/devices/"+dev+"/state", "", nil) == http.StatusOK
		})
	})
	t.Run("the node does not reach its main server", func(t *testing.T) {
		own := mesh.FormatID("dabc", main.a.Peers.ID())
		if got := node.do(http.MethodGet, "/api/v1/devices/"+own+"/state", "", nil); got != http.StatusNotFound {
			t.Fatalf("node to main: %d", got)
		}
		c, err := node.a.Iroh.DialPeer(t.Context(), main.a.Iroh.ID(), iroh.ALPNMesh)
		if err == nil {
			_ = c.Close()
			t.Fatal("the main server accepts mesh streams")
		}
	})
	t.Run("a stranger cannot call the node", func(t *testing.T) {
		evil := start("Evil", 3, true)
		evil.relayOn()
		if got := meshGet(t, evil, node.a.Iroh.ID()); got != 0 {
			t.Fatalf("a server that never joined got %d", got)
		}
	})
	t.Run("removal cuts open streams", func(t *testing.T) {
		ws := openStream(t, main, dev)
		if got := main.do(http.MethodDelete, "/api/v1/servers/"+node.a.Peers.ID(), "", nil); got != http.StatusNoContent {
			t.Fatalf("remove: %d", got)
		}
		drained(t, ws)
		if got := main.do(http.MethodGet, "/api/v1/devices/"+dev+"/state", "", nil); got != http.StatusNotFound {
			t.Fatalf("after removal: %d", got)
		}
	})
	t.Run("the node forgets its main server", func(t *testing.T) {
		if got := node.do(http.MethodDelete, "/api/v1/servers/"+main.a.Peers.ID(), "", nil); got != http.StatusNoContent {
			t.Fatalf("remove: %d", got)
		}
		if node.a.Node.Listening() {
			t.Fatal("still listening")
		}
		if got := meshGet(t, main, node.a.Iroh.ID()); got != 0 {
			t.Fatalf("the old main server got %d", got)
		}
	})
}

func meshGet(t *testing.T, from *server, to relay.EndpointID) int {
	t.Helper()
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return from.a.Iroh.DialPeer(ctx, to, iroh.ALPNMesh)
	}}
	defer tr.CloseIdleConnections()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://mesh/api/v1/devices", nil)
	req.Header.Set("Authorization", "Bearer "+from.token)
	res, err := tr.RoundTrip(req)
	if err != nil {
		return 0
	}
	_ = res.Body.Close()
	return res.StatusCode
}

func openStream(t *testing.T, s *server, dev string) *websocket.Conn {
	t.Helper()
	var ds []struct {
		ID     int  `json:"id"`
		Popcan bool `json:"popcan"`
	}
	s.do(http.MethodGet, "/api/v1/devices/"+dev+"/displays", "", &ds)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	ws, res, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(s.http.URL, "http")+fmt.Sprintf("/api/v1/devices/%s/displays/%d/stream", dev, ds[len(ds)-1].ID), &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + s.token}}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Body != nil {
		_ = res.Body.Close()
	}
	t.Cleanup(func() { _ = ws.CloseNow() })
	ws.SetReadLimit(8 << 20)
	if _, _, err := ws.Read(ctx); err != nil {
		t.Fatal(err)
	}
	return ws
}

func drained(t *testing.T, ws *websocket.Conn) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	for {
		if _, _, err := ws.Read(ctx); err != nil {
			if ctx.Err() != nil {
				t.Fatal("the stream stayed open")
			}
			return
		}
	}
}

func TestRelayOffSendsNothing(t *testing.T) {
	r, start := fakeRelay(t)
	main, node := start("Home", 1, true), start("Office", 2, true)
	main.relayOn()
	node.relayOn()
	pair(t, main, node)
	dev := useDevices(t, main, node)
	for _, key := range []string{"link.relay", "link.enabled"} {
		t.Run(key, func(t *testing.T) {
			ws := openStream(t, main, dev)
			if c := main.do(http.MethodPut, "/api/v1/settings/"+key, `{"value":"false"}`, nil); c >= 300 {
				t.Fatalf("switch: %d", c)
			}
			drained(t, ws)
			until(t, "helper stopped", func() bool { _, up := main.a.Iroh.Status(); return !up })
			tickets := main.portal.tickets.Load()
			var tok peers.Token
			if c := main.do(http.MethodPost, "/api/v1/servers/tokens", "", &tok); c != http.StatusOK || tok.Relay {
				t.Fatalf("token while off: %d relay=%v", c, tok.Relay)
			}
			dials := r.Dials()
			if l := main.devices(mesh.StateOff); len(l[0].Devices) != 0 {
				t.Fatal("devices of another server while off")
			}
			if c := main.do(http.MethodGet, "/api/v1/devices/"+dev+"/state", "", nil); c != http.StatusConflict {
				t.Fatalf("call while off: %d", c)
			}
			var a peers.Attempt
			if c := main.do(http.MethodPost, "/api/v1/servers/join", joinToken(relayToken(t, r.URL())), &a); c != http.StatusUnprocessableEntity {
				t.Fatalf("join through the relay while off: %d", c)
			}
			time.Sleep(200 * time.Millisecond)
			if r.Dials() != dials || main.portal.tickets.Load() != tickets {
				t.Fatal("something left the server")
			}
			if c := main.do(http.MethodPut, "/api/v1/settings/"+key, `{"value":"true"}`, nil); c >= 300 {
				t.Fatalf("switch: %d", c)
			}
			main.relayOn()
			until(t, "device back", func() bool {
				return main.do(http.MethodGet, "/api/v1/devices/"+dev+"/state", "", nil) == http.StatusOK
			})
		})
	}
}

func roster(t *testing.T, s *server) []peers.Server {
	t.Helper()
	var v struct{ Servers []peers.Server }
	if c := s.do(http.MethodGet, "/api/v1/servers", "", &v); c != http.StatusOK {
		t.Fatalf("servers: %d", c)
	}
	return v.Servers
}

func relayToken(t *testing.T, url string) string {
	t.Helper()
	key := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{9}, ed25519.SeedSize)).Public().(ed25519.PublicKey)
	tok, err := join.NewToken(key, strings.NewReader(strings.Repeat("s", 64)), time.Now(), peers.TokenTTL, []join.Hint{{Relay: url}})
	if err != nil {
		t.Fatal(err)
	}
	text, err := join.EncodeToken(tok)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func TestRelaySwitches(t *testing.T) {
	_, start := fakeRelay(t)
	s := start("Home", 1, false)
	ctx := t.Context()
	state := func(want string) {
		t.Helper()
		until(t, "relay "+want, func() bool { return s.a.Peers.RelayState(ctx) == want })
	}
	state(peers.RelayOff)
	if s.portal.tickets.Load() != 0 {
		t.Fatal("a ticket while off")
	}
	_ = s.a.Settings.Set(ctx, "link.ddns", "true")
	state(peers.RelayOn)
	_ = s.a.Settings.Set(ctx, "link.ddns", "false")
	state(peers.RelayOff)
	_ = s.a.Settings.Set(ctx, "link.relay", "true")
	state(peers.RelayOn)
	_, tok, err := s.a.Auth.CreateAPIToken(ctx, "bot", []string{"settings.*"})
	if err != nil {
		t.Fatal(err)
	}
	s.token = tok
	if c := s.do(http.MethodPut, "/api/v1/settings/link.relay", `{"value":"false"}`, nil); c != http.StatusForbidden {
		t.Fatalf("an API token changed the relay switch: %d", c)
	}
}

func TestStolenTokenCannotPassAsTheRealServer(t *testing.T) {
	_, start := fakeRelay(t)
	main, node, evil := start("Home", 1, true), start("Office", 2, true), start("Office", 3, true)
	for _, s := range []*server{main, node, evil} {
		s.relayOn()
	}
	var tok peers.Token
	main.do(http.MethodPost, "/api/v1/servers/tokens", "", &tok)
	if !tok.Relay {
		t.Fatal("the token does not name the relay")
	}
	var a, b peers.Attempt
	evil.do(http.MethodPost, "/api/v1/servers/join", joinToken(tok.Text), &a)
	a = evil.attempt(a, "compare")
	p := main.pending()
	node.do(http.MethodPost, "/api/v1/servers/join", joinToken(tok.Text), &b)
	until(t, "second join refused", func() bool {
		node.do(http.MethodGet, "/api/v1/servers/join/"+b.ID, "", &b)
		return b.State == "failed"
	})
	if b.Reason != string(join.ReasonBusy) {
		t.Fatalf("reason %s", b.Reason)
	}
	wrong := "0000-0000"
	for _, body := range []string{`{"accept":true}`, fmt.Sprintf(`{"accept":true,"fingerprint":%q}`, wrong)} {
		if c := main.do(http.MethodPost, "/api/v1/servers/pending/"+p.ID, body, nil); c != http.StatusConflict {
			t.Fatalf("approved with other codes: %d", c)
		}
	}
	if c := main.do(http.MethodPost, "/api/v1/servers/pending/"+p.ID, `{"accept":false}`, nil); c != http.StatusNoContent {
		t.Fatalf("decline: %d", c)
	}
	until(t, "declined", func() bool {
		evil.do(http.MethodGet, "/api/v1/servers/join/"+a.ID, "", &a)
		return a.State == "failed"
	})
	if a.Reason != string(join.ReasonDeclined) || len(roster(t, main)) != 0 || len(roster(t, evil)) != 0 {
		t.Fatalf("declined join: %s", a.Reason)
	}
}
