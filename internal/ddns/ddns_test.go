package ddns

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/contracts/contractstest"
	"github.com/popcan-app/contracts/dns"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

var (
	pub4 = netip.MustParseAddr("1.2.3.4")
	pub6 = netip.MustParseAddr("2a00::1")
)

type world struct {
	t    *testing.T
	edge *contractstest.Edge
	ca   *fakeCA
	svc  *Service
	dir  string
	logs bytes.Buffer

	mu     sync.Mutex
	at     time.Time
	cfg    Config
	key    ed25519.PrivateKey
	reqs   []string
	tamper func(*http.Request, *http.Response) *http.Response
	settle func()
	ln     net.Listener
	bind   error
	local  http.RoundTripper
}

func dnsKey(t *testing.T, n int) ed25519.PrivateKey {
	t.Helper()
	ident, err := contractstest.Identity(n)
	if err != nil {
		t.Fatal(err)
	}
	k, err := dns.DeriveKey(ident.Mnemonic())
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func (w *world) now() time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.at
}

func (w *world) add(d time.Duration) {
	w.mu.Lock()
	w.at = w.at.Add(d)
	w.mu.Unlock()
}

func (w *world) set(f func(*Config)) {
	w.mu.Lock()
	f(&w.cfg)
	w.mu.Unlock()
}

func (w *world) RoundTrip(r *http.Request) (*http.Response, error) {
	w.mu.Lock()
	w.reqs = append(w.reqs, r.Method+" "+r.URL.Host+r.URL.Path)
	tamper := w.tamper
	w.mu.Unlock()
	rec := httptest.NewRecorder()
	in := r.Clone(r.Context())
	if in.Body == nil {
		in.Body = http.NoBody
	}
	in.Host = r.URL.Host
	switch r.URL.Host {
	case "ca.test":
		w.ca.ServeHTTP(rec, in)
	case "portal.test", "ip4.cans.page", "ip6.cans.page":
		w.edge.ServeHTTP(rec, in)
	default:
		if w.local != nil {
			return w.local.RoundTrip(r)
		}
		return nil, errors.New("unexpected host")
	}
	res := rec.Result()
	res.Request = r
	if tamper != nil {
		if res = tamper(r, res); res == nil {
			return nil, errors.New("connection refused")
		}
	}
	return res, nil
}

func (w *world) requests() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := w.reqs
	w.reqs = nil
	return out
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{
		t: t, at: contractstest.Epoch(), dir: filepath.Join(t.TempDir(), "ddns"), key: dnsKey(t, 1),
		cfg: Config{Enabled: true, DDNS: true, Portal: "https://portal.test", Mode: "ddns", Listen: ":443", ACME: caBase + "/directory"},
	}
	w.edge = contractstest.NewEdge(contractstest.Config{Now: w.now})
	w.edge.SetDNSEcho(pub4, pub6)
	w.ca = newCA(t, w.now, w.edge.LookupTXT)
	st, err := store.Open(t.Context(), storetest.File(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	w.svc = New(Options{
		Q: st.Q, Root: contractstest.Public(contractstest.RootKey()), Dir: w.dir, Transport: w, Now: w.now,
		Key: func(context.Context) (ed25519.PrivateKey, error) {
			w.mu.Lock()
			defer w.mu.Unlock()
			if w.key == nil {
				return nil, ErrNoIdentity
			}
			return w.key, nil
		},
		Config: func(context.Context) Config {
			w.mu.Lock()
			defer w.mu.Unlock()
			return w.cfg
		},
		SetName: func(_ context.Context, name string) error {
			w.set(func(c *Config) { c.Name = name })
			return nil
		},
		Listen: func(ctx context.Context, _, _ string) (net.Listener, error) {
			if w.bind != nil {
				return nil, w.bind
			}
			ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
			w.ln = ln
			return ln, err
		},
		Settle: func(ctx context.Context, _ time.Duration) error {
			if w.settle != nil {
				w.settle()
			}
			return ctx.Err()
		},
		Log: slog.New(slog.NewTextHandler(&w.logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	w.svc.handler = http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(rw, "panel") })
	t.Cleanup(w.svc.stop)
	return w
}

func (w *world) step() time.Duration {
	w.t.Helper()
	return w.svc.Step(w.t.Context())
}

func (w *world) ready() string {
	w.t.Helper()
	w.step()
	w.add(time.Minute)
	w.step()
	st := w.svc.Status(w.t.Context())
	if st.Name == "" || st.CertNotAfter == 0 {
		w.t.Fatalf("not ready: %+v", st)
	}
	return st.Name
}

func (w *world) dial(ctx context.Context, network, _ string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, network, w.ln.Addr().String())
}

func (w *world) browser(sni string) *http.Client {
	return &http.Client{Transport: &http.Transport{DialContext: w.dial, DisableKeepAlives: true, TLSClientConfig: &tls.Config{RootCAs: w.ca.pool(), ServerName: sni, Time: w.now}}}
}

func (w *world) updates() []dns.Update {
	w.t.Helper()
	var out []dns.Update
	for _, raw := range w.edge.DNSUpdates() {
		u, err := dns.DecodeUpdate(raw)
		if err != nil {
			w.t.Fatal(err)
		}
		out = append(out, u)
	}
	return out
}

func TestClaimCertificateAndPublish(t *testing.T) {
	w := newWorld(t)
	if next := w.step(); next != time.Minute || len(w.edge.DNSClaims()) != 1 {
		t.Fatalf("first claim: next %v", next)
	}
	if st := w.svc.Status(t.Context()); st.Name != "" || !st.Identity || !st.On {
		t.Fatalf("waiting status: %+v", st)
	}
	w.add(time.Minute)
	if next := w.step(); next != quickEvery {
		t.Fatalf("next %v", next)
	}
	st := w.svc.Status(t.Context())
	if !dns.IsGenerated(st.Name) || st.Host != st.Name+".cans.page" || st.Mode != "ddns" || !st.Listening || len(st.Addresses) != 2 || st.LastError != "" || st.CertError != "" {
		t.Fatalf("status: %+v", st)
	}
	ups := w.updates()
	if len(ups) != 3 || ups[0].Mode != dns.ModeCert || ups[0].TXT == nil || len(*ups[0].TXT) != 1 || ups[1].Mode != dns.ModeCert || len(*ups[1].TXT) != 0 || ups[2].Mode != dns.ModeDDNS {
		t.Fatalf("updates: %+v", ups)
	}
	for i := 1; i < len(ups); i++ {
		if ups[i].Seq <= ups[i-1].Seq {
			t.Fatal("sequence numbers do not grow")
		}
	}
	for _, a := range []netip.Addr{pub4, pub6} {
		if got := w.edge.ProbeDNS(t.Context(), st.Name, a, w.dial, w.ca.pool()); got != contractstest.ProbeVerified {
			t.Fatalf("probe: %s", got)
		}
	}
	w.add(time.Minute)
	w.step()
	for _, a := range w.svc.Status(t.Context()).Addresses {
		if a.State != "published" {
			t.Fatalf("address: %+v", a)
		}
	}
	res, err := w.browser(st.Host).Get("https://" + st.Host + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if string(body) != "panel" {
		t.Fatalf("panel: %q", body)
	}
	for _, f := range []string{accountFile, st.Name + certExt} {
		fi, err := os.Stat(filepath.Join(w.dir, f))
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s: %v", f, err)
		}
	}
	logs := w.logs.String()
	for _, secret := range []string{st.Name, keyText(w.key), pub4.String(), pub6.String()} {
		if strings.Contains(logs, secret) {
			t.Fatal("logs carry a name, key or address")
		}
	}
}

func TestNothingLeavesWhileOff(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(*world)
	}{
		{"both off", func(w *world) { w.cfg.Enabled, w.cfg.DDNS = false, false }},
		{"ddns off", func(w *world) { w.cfg.DDNS = false }},
		{"link off", func(w *world) { w.cfg.Enabled = false }},
		{"no identity", func(w *world) { w.key = nil }},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			c.set(w)
			for range 3 {
				w.step()
				w.add(time.Hour)
			}
			w.svc.Kick()
			w.step()
			_ = w.svc.Status(t.Context())
			_ = w.svc.Choose(t.Context(), "kitchen", strings.Repeat("v", 16))
			rec := httptest.NewRecorder()
			w.svc.Wrap(http.NotFoundHandler()).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, dns.PathProbe, nil))
			if got := w.requests(); len(got) != 0 || w.ln != nil || rec.Code != http.StatusNotFound {
				t.Fatalf("requests %v, listener %v, probe %d", got, w.ln, rec.Code)
			}
		})
	}
}

func TestSwitchingOffWithdrawsOnce(t *testing.T) {
	w := newWorld(t)
	name := w.ready()
	w.requests()
	w.set(func(c *Config) { c.DDNS = false })
	w.step()
	if got := w.requests(); len(got) != 1 || got[0] != "PUT portal.test/v2/dns/records" {
		t.Fatalf("requests: %v", got)
	}
	if n, _ := w.edge.DNSName(name); n.Mode != dns.ModeOff || len(n.A)+len(n.AAAA) != 0 {
		t.Fatalf("not withdrawn: %+v", n)
	}
	if _, err := w.dial(t.Context(), "tcp", ""); err == nil {
		t.Fatal("the listener is still open")
	}
	for range 3 {
		w.add(time.Hour)
		w.step()
	}
	if got := w.requests(); len(got) != 0 {
		t.Fatalf("requests after the withdrawal: %v", got)
	}
}

func TestMasterSwitchOffIsSilentAndClosesConnections(t *testing.T) {
	w := newWorld(t)
	name := w.ready()
	c, err := tls.Dial("tcp", w.ln.Addr().String(), &tls.Config{RootCAs: w.ca.pool(), ServerName: hostOf(name), Time: w.now})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	w.requests()
	w.set(func(c *Config) { c.Enabled = false })
	w.step()
	if got := w.requests(); len(got) != 0 {
		t.Fatalf("requests: %v", got)
	}
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("connection survived: %v", err)
	}
}

func TestSwitchedOffWhileIssuing(t *testing.T) {
	w := newWorld(t)
	w.step()
	w.add(time.Minute)
	var before int
	w.settle = func() {
		w.set(func(c *Config) { c.Enabled = false })
		before = len(w.requests())
	}
	w.step()
	if got := w.requests(); before == 0 || len(got) != 0 {
		t.Fatalf("requests after the switch: %v", got)
	}
	if _, err := os.Stat(filepath.Join(w.dir, accountFile)); err != nil {
		t.Fatal(err)
	}
	if st := w.svc.Status(t.Context()); st.CertNotAfter != 0 {
		t.Fatal("a certificate appeared")
	}
}

func TestCertMode(t *testing.T) {
	w := newWorld(t)
	w.cfg.Mode = "cert"
	name := w.ready()
	for _, r := range w.requests() {
		if strings.Contains(r, "ip4.") || strings.Contains(r, "ip6.") {
			t.Fatal("cert mode asked for the address")
		}
	}
	n, _ := w.edge.DNSName(name)
	if n.Mode != dns.ModeCert || len(n.A)+len(n.AAAA) != 0 {
		t.Fatalf("edge: %+v", n)
	}
	res, err := w.browser(hostOf(name)).Get("https://" + hostOf(name) + dns.PathProbe)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("probe in cert mode: %d", res.StatusCode)
	}
	w.add(23 * time.Hour)
	w.step()
	if got := w.requests(); len(got) != 0 {
		t.Fatalf("early keepalive: %v", got)
	}
	w.add(2 * time.Hour)
	w.step()
	if got := w.requests(); len(got) != 1 {
		t.Fatalf("keepalive: %v", got)
	}
}

func TestRefreshKeepsTheLease(t *testing.T) {
	w := newWorld(t)
	name := w.ready()
	for range quickRounds {
		w.add(quickEvery)
		w.step()
	}
	n := len(w.updates())
	w.add(refreshEvery - time.Second)
	w.step()
	if len(w.updates()) != n {
		t.Fatal("refreshed too early")
	}
	w.edge.SetDNSEcho(netip.MustParseAddr("1.2.3.5"), pub6)
	w.add(time.Second)
	w.step()
	if e, _ := w.edge.DNSName(name); len(w.updates()) != n+1 || e.A[0] != netip.MustParseAddr("1.2.3.5") {
		t.Fatalf("address change: %+v", e)
	}
}

func TestOneFamilyOnly(t *testing.T) {
	w := newWorld(t)
	w.tamper = func(r *http.Request, res *http.Response) *http.Response {
		if r.URL.Host == "ip6.cans.page" {
			return nil
		}
		return res
	}
	name := w.ready()
	ups := w.updates()
	last := ups[len(ups)-1]
	if last.AAAA != nil || last.A == nil {
		t.Fatalf("update: %+v", last)
	}
	if e, _ := w.edge.DNSName(name); len(e.A) != 1 || len(e.AAAA) != 0 {
		t.Fatalf("edge: %+v", e)
	}
}

func TestPrivateAddressesAreNeverDeclared(t *testing.T) {
	for _, set := range []func(*world){
		func(w *world) { w.edge.SetDNSEcho(netip.MustParseAddr("192.168.1.2"), netip.MustParseAddr("fd00::1")) },
		func(w *world) { w.cfg.Addresses = "10.0.0.1" },
		func(w *world) { w.cfg.Addresses = "1.2.3.4, nonsense" },
	} {
		w := newWorld(t)
		set(w)
		w.ready()
		for _, u := range w.updates() {
			if u.Mode == dns.ModeDDNS {
				t.Fatalf("declared: %+v", u)
			}
		}
		if st := w.svc.Status(t.Context()); st.LastError != "address" {
			t.Fatalf("status: %+v", st)
		}
	}
}

func TestOwnAddresses(t *testing.T) {
	w := newWorld(t)
	w.cfg.Addresses = "1.2.3.9, 1.2.3.8"
	name := w.ready()
	if e, _ := w.edge.DNSName(name); len(e.A) != 2 || len(e.AAAA) != 0 {
		t.Fatalf("edge: %+v", e)
	}
	for _, r := range w.requests() {
		if strings.Contains(r, "ip4.") {
			t.Fatal("asked for the address although the owner set it")
		}
	}
}

func TestNewerSequenceElsewhere(t *testing.T) {
	w := newWorld(t)
	name := w.ready()
	body, err := dns.SignUpdate(w.key, dns.Update{Name: name, Seq: uint64(w.now().Unix()) + 1_000_000, Time: w.now(), Mode: dns.ModeCert})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	w.edge.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, dns.PathRecords, bytes.NewReader(body)))
	if rec.Code != http.StatusAccepted {
		t.Fatal(rec.Code)
	}
	w.add(refreshEvery)
	w.step()
	if e, _ := w.edge.DNSName(name); e.Mode != dns.ModeDDNS {
		t.Fatalf("not recovered: %+v", e)
	}
}

func TestHostileAnswersChangeNothing(t *testing.T) {
	status := func(key ed25519.PrivateKey, root ed25519.PrivateKey, name string, rev uint64) []byte {
		cert, _ := contractstest.Cert(contractstest.BundleKey(), "bundle")
		raw, err := dns.SealStatus(root, cert, dns.StatusDoc{V: dns.Version, Key: keyText(key), Name: name, Revision: rev, IssuedAt: contractstest.Epoch(), Status: &dns.Status{V: dns.Version, Name: name, State: dns.NameParked, Mode: dns.ModeOff, Addresses: []dns.Address{}}})
		if err != nil {
			return []byte("{}")
		}
		return raw
	}
	for _, c := range []struct {
		name string
		body func(w *world, name string) []byte
	}{
		{"garbage", func(*world, string) []byte { return []byte("<html>") }},
		{"oversized", func(*world, string) []byte { return bytes.Repeat([]byte("a"), 64<<10) }},
		{"another key's status", func(w *world, name string) []byte {
			return status(dnsKey(w.t, 2), contractstest.BundleKey(), name, 1000)
		}},
		{"signed by a stranger", func(w *world, name string) []byte { return status(w.key, contractstest.CoreKey(), name, 1000) }},
		{"older revision", func(w *world, name string) []byte { return status(w.key, contractstest.BundleKey(), name, 1) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			name := w.ready()
			before := w.svc.Status(t.Context())
			w.tamper = func(r *http.Request, res *http.Response) *http.Response {
				if r.URL.Path == dns.PathRecords {
					res.Body = io.NopCloser(bytes.NewReader(c.body(w, name)))
				}
				return res
			}
			w.add(refreshEvery)
			w.step()
			after := w.svc.Status(t.Context())
			if after.Name != name || after.State != before.State || after.State != "active" {
				t.Fatalf("state changed: %+v", after)
			}
		})
	}
}

func TestBusyIsHonoured(t *testing.T) {
	w := newWorld(t)
	w.ready()
	w.edge.RefuseDNS(1)
	w.add(refreshEvery)
	if next := w.step(); next != time.Minute {
		t.Fatalf("next %v", next)
	}
	w.requests()
	w.svc.Kick()
	w.step()
	if got := w.requests(); len(got) != 0 {
		t.Fatalf("asked again before the wait: %v", got)
	}
	w.add(time.Minute)
	w.step()
	if st := w.svc.Status(t.Context()); st.LastError != "" {
		t.Fatalf("status: %+v", st)
	}
}

func TestLostNameIsClaimedAgain(t *testing.T) {
	w := newWorld(t)
	name := w.ready()
	refuse := true
	w.tamper = func(r *http.Request, res *http.Response) *http.Response {
		if refuse && r.URL.Path == dns.PathRecords {
			res.StatusCode, res.Body = http.StatusUnauthorized, http.NoBody
		}
		return res
	}
	for range refusedRounds {
		w.add(time.Hour)
		w.step()
	}
	if st := w.svc.Status(t.Context()); st.Name != "" || st.LastError != "refused" {
		t.Fatalf("status: %+v", st)
	}
	refuse = false
	w.add(time.Hour)
	w.step()
	if st := w.svc.Status(t.Context()); st.Name != name {
		t.Fatalf("not claimed again: %+v", st)
	}
}

func TestCertificateRefusedBacksOff(t *testing.T) {
	w := newWorld(t)
	w.ca.refuse = "/finalize"
	w.step()
	w.add(time.Minute)
	w.step()
	st := w.svc.Status(t.Context())
	if st.CertError != "refused" || st.Mode != "cert" || st.Listening {
		t.Fatalf("status: %+v", st)
	}
	w.ca.refuse = ""
	orders := w.ca.orders
	w.add(certRetry - time.Minute)
	w.step()
	if w.ca.orders != orders {
		t.Fatal("ordered again before the wait")
	}
	w.add(time.Minute)
	w.step()
	if st := w.svc.Status(t.Context()); st.CertError != "" || st.Mode != "ddns" {
		t.Fatalf("status: %+v", st)
	}
}

func TestChallengeNeedsThePublishedRecord(t *testing.T) {
	w := newWorld(t)
	w.ca.lookup = func(string) []string { return nil }
	w.step()
	w.add(time.Minute)
	w.step()
	if st := w.svc.Status(t.Context()); st.CertError != "refused" || st.CertNotAfter != 0 {
		t.Fatalf("status: %+v", st)
	}
	for _, u := range w.updates() {
		if u.Mode != dns.ModeCert {
			t.Fatalf("update without a certificate: %+v", u)
		}
	}
}

func TestBadDirectory(t *testing.T) {
	for _, u := range []string{"", "http://ca.example/directory", "https://user@ca.test/directory", "file:///etc/passwd"} {
		w := newWorld(t)
		w.cfg.ACME = u
		w.step()
		w.add(time.Minute)
		w.step()
		if st := w.svc.Status(t.Context()); st.CertError != "directory" || w.ca.orders != 0 {
			t.Fatalf("%q: %+v", u, st)
		}
	}
}

func TestRenewsBeforeExpiry(t *testing.T) {
	w := newWorld(t)
	name := w.ready()
	first := w.svc.Status(t.Context()).CertNotAfter
	w.add(59 * 24 * time.Hour)
	w.step()
	if w.ca.orders != 1 {
		t.Fatal("renewed too early")
	}
	w.add(2 * 24 * time.Hour)
	w.step()
	st := w.svc.Status(t.Context())
	if w.ca.orders != 2 || st.CertNotAfter <= first || st.Mode != "ddns" {
		t.Fatalf("not renewed: %+v", st)
	}
	if e, _ := w.edge.DNSName(name); len(e.TXT) != 0 || len(e.A) != 1 {
		t.Fatalf("edge: %+v", e)
	}
	res, err := w.browser(hostOf(name)).Get("https://" + hostOf(name) + "/")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if got := res.TLS.PeerCertificates[0].NotAfter.Unix(); got != st.CertNotAfter {
		t.Fatal("the old certificate is still served")
	}
}

func TestChosenName(t *testing.T) {
	w := newWorld(t)
	generated := w.ready()
	voucher := "dm91Y2hlci0wMDAwMDAwMQ"
	for _, bad := range []string{"www", "xn--abc", "a b", "-kitchen", generated} {
		if err := w.svc.Choose(t.Context(), bad, voucher); !errors.Is(err, ErrInput) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	w.edge.AddDNSVoucher(voucher)
	if err := w.svc.Choose(t.Context(), "Kitchen", voucher); err != nil {
		t.Fatal(err)
	}
	if st := w.svc.Status(t.Context()); st.Waiting != "kitchen" || st.Name != generated {
		t.Fatalf("waiting: %+v", st)
	}
	w.add(time.Minute)
	w.step()
	st := w.svc.Status(t.Context())
	if st.Name != "kitchen" || st.Waiting != "" || st.Mode != "ddns" || len(st.Names) != 2 {
		t.Fatalf("chosen: %+v", st)
	}
	if e, _ := w.edge.DNSName(generated); e.Mode != dns.ModeOff || len(e.A) != 0 {
		t.Fatalf("the other name still points here: %+v", e)
	}
	if strings.Contains(w.logs.String(), voucher) {
		t.Fatal("voucher logged")
	}
}

func TestRefusedChosenNameKeepsTheGeneratedOne(t *testing.T) {
	w := newWorld(t)
	name := w.ready()
	w.set(func(c *Config) { c.Name = "kitchen" })
	for range 12 {
		w.add(refreshEvery)
		w.step()
	}
	if e, _ := w.edge.DNSName(name); e.Mode != dns.ModeDDNS || len(e.A) != 1 {
		t.Fatalf("edge: %+v", e)
	}
	if claims := len(w.edge.DNSClaims()); claims > 8 {
		t.Fatalf("%d claims in an hour", claims)
	}
}

func TestAnotherIDDropsTheOldName(t *testing.T) {
	w := newWorld(t)
	old := w.ready()
	w.mu.Lock()
	w.key = dnsKey(t, 2)
	w.mu.Unlock()
	w.add(refreshEvery)
	w.step()
	w.add(time.Minute)
	w.step()
	st := w.svc.Status(t.Context())
	if st.Name == old || st.Name == "" {
		t.Fatalf("status: %+v", st)
	}
	if _, err := os.Stat(filepath.Join(w.dir, old+certExt)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the old name's key stayed on disk")
	}
}

func TestListenerThatCannotOpenPublishesNothing(t *testing.T) {
	w := newWorld(t)
	w.bind = errors.New("in use")
	w.ready()
	st := w.svc.Status(t.Context())
	if !st.ListenFailed || st.Listening || st.Mode != "cert" {
		t.Fatalf("status: %+v", st)
	}
	w.bind = nil
	w.add(refreshEvery)
	w.step()
	if st := w.svc.Status(t.Context()); st.ListenFailed || st.Mode != "ddns" {
		t.Fatalf("status: %+v", st)
	}
}

func TestBehindAProxy(t *testing.T) {
	w := newWorld(t)
	w.cfg.Listen = ""
	name := w.ready()
	if w.ln != nil {
		t.Fatal("opened a listener")
	}
	q, _ := dns.EncodeProbeQuery(dns.Probe{Name: name, Addr: pub4, Port: dns.ProbePort})
	r := httptest.NewRequest(http.MethodGet, dns.PathProbe+"?"+q, nil)
	r.Host = hostOf(name)
	rec := httptest.NewRecorder()
	w.svc.Wrap(http.NotFoundHandler()).ServeHTTP(rec, r)
	pub, _ := w.key.Public().(ed25519.PublicKey)
	if rec.Code != http.StatusOK || dns.VerifyProbe(rec.Body.Bytes(), pub, dns.Probe{Name: name, Addr: pub4, Port: dns.ProbePort}) != nil {
		t.Fatalf("probe: %d", rec.Code)
	}
}

func TestProbeSignsOnlyWhatWasDeclared(t *testing.T) {
	w := newWorld(t)
	name := w.ready()
	query := func(p dns.Probe) string {
		q, err := dns.EncodeProbeQuery(p)
		if err != nil {
			t.Fatal(err)
		}
		return q
	}
	good := query(dns.Probe{Name: name, Addr: pub4, Port: dns.ProbePort})
	for _, c := range []struct {
		name, method, host, query string
		add                       time.Duration
	}{
		{"address never declared", http.MethodGet, hostOf(name), query(dns.Probe{Name: name, Addr: netip.MustParseAddr("1.2.3.5"), Port: dns.ProbePort}), 0},
		{"another name", http.MethodGet, "kitchen.cans.page", good, 0},
		{"not a name", http.MethodGet, "localhost:8080", good, 0},
		{"a write", http.MethodPost, hostOf(name), good, 0},
		{"another port", http.MethodGet, hostOf(name), strings.Replace(good, "port=443", "port=22", 1), 0},
		{"extra field", http.MethodGet, hostOf(name), good + "&x=1", 0},
		{"empty", http.MethodGet, hostOf(name), "", 0},
		{"lease over", http.MethodGet, hostOf(name), good, leaseTTL + time.Second},
	} {
		w.add(c.add)
		r := httptest.NewRequest(c.method, dns.PathProbe+"?"+c.query, nil)
		r.Host = c.host
		rec := httptest.NewRecorder()
		w.svc.Wrap(http.NotFoundHandler()).ServeHTTP(rec, r)
		if rec.Code != http.StatusNotFound || rec.Body.Len() != 0 {
			t.Fatalf("%s: %d", c.name, rec.Code)
		}
	}
}

func TestListenerServesOnlyItsName(t *testing.T) {
	w := newWorld(t)
	name := w.ready()
	if _, err := w.browser("kitchen.cans.page").Get("https://kitchen.cans.page/"); err == nil {
		t.Fatal("another server name got a certificate")
	}
	req, _ := http.NewRequest(http.MethodGet, "https://"+hostOf(name)+"/", nil)
	req.Host = "attacker.example"
	res, err := w.browser(hostOf(name)).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusMisdirectedRequest {
		t.Fatalf("foreign host: %d", res.StatusCode)
	}
}

func TestRunFollowsKicks(t *testing.T) {
	w := newWorld(t)
	w.cfg.DDNS = false
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.svc.Run(ctx, http.NotFoundHandler())
	}()
	w.set(func(c *Config) { c.DDNS = true })
	w.svc.Kick()
	deadline := time.Now().Add(10 * time.Second)
	for len(w.edge.DNSClaims()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the switch did not start a claim")
		}
		<-time.After(time.Millisecond)
	}
	cancel()
	<-done
}

func TestForget(t *testing.T) {
	w := newWorld(t)
	w.ready()
	if err := w.svc.Forget(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w.dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("keys stayed on disk")
	}
	if st := w.svc.Status(t.Context()); st.Name != "" || st.Listening {
		t.Fatalf("status: %+v", st)
	}
}

func TestAPI(t *testing.T) {
	w := newWorld(t)
	e := apitest.New(t)
	Register(e.API, w.svc, Auth{SignIns: e.Auth, Window: func(context.Context) time.Duration { return 100 * 365 * 24 * time.Hour }})
	e.Start()
	owner := e.Owner()
	if code, body := e.Do(http.MethodGet, "/api/v1/link/ddns", ""); code != http.StatusOK || !strings.Contains(body, `"identity":true`) {
		t.Fatalf("status: %d %s", code, body)
	}
	name := `{"name":"kitchen","voucher":"dm91Y2hlci0wMDAwMDAwMQ"}`
	if code, _ := e.Do(http.MethodPost, "/api/v1/link/ddns/name", name); code != http.StatusNoContent {
		t.Fatalf("name: %d", code)
	}
	if code, _ := e.Do(http.MethodPost, "/api/v1/link/ddns/name", `{"name":"www","voucher":"dm91Y2hlci0wMDAwMDAwMQ"}`); code != http.StatusUnprocessableEntity {
		t.Fatalf("reserved name: %d", code)
	}
	if code, _ := e.Do(http.MethodPost, "/api/v1/link/ddns/refresh", ""); code != http.StatusNoContent {
		t.Fatalf("refresh: %d", code)
	}
	_, tok, err := e.Auth.CreateAPIToken(t.Context(), "mcp", []string{"link.*"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = tok
	if code, _ := e.Do(http.MethodPost, "/api/v1/link/ddns/name", name); code != http.StatusForbidden {
		t.Fatalf("token chose a name: %d", code)
	}
	e.Token = owner
	w.set(func(c *Config) { c.DDNS = false })
	for _, p := range []string{"refresh", "name"} {
		body := ""
		if p == "name" {
			body = name
		}
		if code, _ := e.Do(http.MethodPost, "/api/v1/link/ddns/"+p, body); code != http.StatusConflict {
			t.Fatalf("%s while off: %d", p, code)
		}
	}
}

func FuzzParseEcho(f *testing.F) {
	f.Add([]byte(`{"address":"1.2.3.4"}`), true)
	f.Add([]byte(`{"address":"2a00::1"}`), false)
	f.Add([]byte(`{"address":"::ffff:1.2.3.4"}`), false)
	f.Add([]byte(`{"address":"fe80::1%eth0"}`), false)
	f.Fuzz(func(t *testing.T, raw []byte, v4 bool) {
		if a, err := ParseEcho(raw, v4); err == nil && (!dns.Public(a) || a.Is4() != v4) {
			t.Fatal("accepted an address the edge would refuse")
		}
	})
}

func FuzzParseAddresses(f *testing.F) {
	f.Add("1.2.3.4, 2a00::1")
	f.Add("1.2.3.4,1.2.3.4,1.2.3.5,1.2.3.6")
	f.Add(",")
	f.Fuzz(func(t *testing.T, v string) {
		v4, v6, err := ParseAddresses(v)
		if err != nil {
			return
		}
		if _, err := dns.SignUpdate(dnsKey(t, 1), dns.Update{Name: "kitchen", Seq: 1, Time: contractstest.Epoch(), Mode: dns.ModeDDNS, A: &v4, AAAA: &v6}); err != nil {
			t.Fatal("accepted a list the contract refuses")
		}
	})
}

func FuzzRequestName(f *testing.F) {
	for _, s := range []string{"kitchen.cans.page", "Kitchen.CANS.page:443", "[::1]:443", "a.b.cans.page", "kitchen.cans.page:x"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, host string) {
		if name, err := requestName(host); err == nil && dns.CheckName(name) != nil {
			t.Fatal("accepted an invalid name")
		}
	})
}
