package traffic

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"slices"
	"sync"
	"testing"
	"time"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func newClock() *clock { return &clock{t: time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)} }

func newCA(t *testing.T, size int) *CA {
	t.Helper()
	cp, kp, err := NewCA("Popcan test", time.Now)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := LoadCA(cp, kp, time.Now, size)
	if err != nil {
		t.Fatal(err)
	}
	return ca
}

func TestLeafVerifiesAgainstCA(t *testing.T) {
	ca := newCA(t, 4)
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca.CertPEM()) {
		t.Fatal("pem")
	}
	for _, host := range []string{"api.example.com", "192.0.2.10"} {
		lf, err := ca.Leaf(host)
		if err != nil {
			t.Fatal(err)
		}
		c, err := x509.ParseCertificate(lf.Certificate[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Verify(x509.VerifyOptions{Roots: pool, DNSName: host}); err != nil {
			t.Fatalf("%s: %v", host, err)
		}
	}
	if len(ca.Fingerprint()) != 64 {
		t.Fatal("fingerprint")
	}
}

func TestLeafCacheEvicts(t *testing.T) {
	ca := newCA(t, 2)
	a, _ := ca.Leaf("a.example.com")
	again, _ := ca.Leaf("A.example.com.")
	if a != again {
		t.Fatal("cache miss on same host")
	}
	_, _ = ca.Leaf("b.example.com")
	_, _ = ca.Leaf("c.example.com")
	if n := ca.order.Len(); n != 2 {
		t.Fatalf("cache len %d", n)
	}
	if fresh, _ := ca.Leaf("a.example.com"); fresh == a {
		t.Fatal("expected eviction")
	}
}

func TestLeafRejectsJunk(t *testing.T) {
	ca := newCA(t, 2)
	for _, h := range []string{"", "a b", "évil.example.com", string(make([]byte, 300))} {
		if _, err := ca.Leaf(h); !errors.Is(err, ErrCA) {
			t.Fatalf("%q accepted", h)
		}
	}
	if _, err := LoadCA([]byte("x"), []byte("y"), time.Now, 0); !errors.Is(err, ErrCA) {
		t.Fatal("bad pem accepted")
	}
}

func hello(t *testing.T, sni string, alpn []string) []byte {
	t.Helper()
	a, b := net.Pipe()
	got := make(chan []byte, 1)
	go func() {
		buf := make([]byte, 0, 4096)
		tmp := make([]byte, 4096)
		for {
			n, err := b.Read(tmp)
			buf = append(buf, tmp[:n]...)
			if len(buf) >= 5 && len(buf) >= 5+int(buf[3])<<8|int(buf[4]) || err != nil {
				break
			}
		}
		got <- buf
		_ = b.Close()
	}()
	c := tls.Client(a, &tls.Config{ServerName: sni, NextProtos: alpn, InsecureSkipVerify: true}) //nolint:gosec // the test only captures the ClientHello
	_ = c.Handshake()
	_ = a.Close()
	return <-got
}

func TestParseClientHello(t *testing.T) {
	raw := hello(t, "shop.example.com", []string{"h2", "http/1.1"})
	h, err := ParseClientHello(raw)
	if err != nil {
		t.Fatal(err)
	}
	if h.SNI != "shop.example.com" || len(h.ALPN) != 2 || h.ALPN[0] != "h2" {
		t.Fatalf("%+v", h)
	}
	if _, err := ParseClientHello(raw[:20]); !errors.Is(err, ErrShort) {
		t.Fatalf("short: %v", err)
	}
	if _, err := ParseClientHello([]byte("GET / HTTP/1.1\r\n")); !errors.Is(err, ErrNotTLS) {
		t.Fatalf("http: %v", err)
	}
}

func FuzzParseClientHello(f *testing.F) {
	f.Add([]byte{0x16, 0x03, 0x01, 0x00, 0x04, 0x01, 0x00, 0x00, 0x00})
	f.Add([]byte("GET / HTTP/1.1\r\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		h, err := ParseClientHello(b)
		if err == nil && len(h.SNI) > 253 {
			t.Fatal("long sni")
		}
	})
}

func TestPolicyModes(t *testing.T) {
	c := newClock()
	pins := NewPinning(c.now)
	p := NewPolicies(c.now, pins)
	if d := p.Decide("app.a", "x.example.com"); d.Decrypt || d.Reason != "policy" {
		t.Fatalf("%+v", d)
	}
	if err := p.Set(AppPolicy{Package: "app.a", Mode: "sometimes"}); !errors.Is(err, ErrMode) {
		t.Fatal("bad mode accepted")
	}
	_ = p.Set(AppPolicy{Package: "app.a", Mode: Always})
	if d := p.Decide("app.a", "x.example.com"); d.Decrypt || d.Reason != "consent" {
		t.Fatalf("no consent: %+v", d)
	}
	_ = p.Set(AppPolicy{Package: "app.a", Mode: Always, Consent: true})
	if d := p.Decide("app.a", "x.example.com"); !d.Decrypt {
		t.Fatalf("always: %+v", d)
	}
	if d := p.Decide("app.a@10", "x.example.com"); !d.Decrypt {
		t.Fatalf("profile inherits base: %+v", d)
	}
	_ = p.Set(AppPolicy{Package: "app.a@10", Mode: Never, Consent: true})
	if d := p.Decide("app.a@10", "x.example.com"); d.Decrypt || d.Reason != "policy" {
		t.Fatalf("profile override: %+v", d)
	}
	pins.Alert("app.a", "x.example.com", 48)
	pins.Alert("app.a", "x.example.com", 48)
	if d := p.Decide("app.a", "x.example.com"); d.Decrypt || d.Reason != "pinned" {
		t.Fatalf("pinned: %+v", d)
	}
}

func TestPolicyDefault(t *testing.T) {
	c := newClock()
	p := NewPolicies(c.now, NewPinning(c.now))
	if got := p.Get("app.a"); got.Mode != Never || !got.Default || got.Consent {
		t.Fatalf("default off: %+v", got)
	}
	p.SetDefault(Always)
	if got := p.Get("app.a"); got.Mode != Always || !got.Default || !got.Consent {
		t.Fatalf("default on: %+v", got)
	}
	if d := p.Decide("app.a", "h"); !d.Decrypt || d.Reason != "always" {
		t.Fatalf("default decrypts: %+v", d)
	}
	if _, err := p.Open("app.a", "L1", time.Minute); err != nil {
		t.Fatalf("window under the default: %v", err)
	}
	_ = p.Set(AppPolicy{Package: "app.a", Mode: Never, Consent: true})
	if d := p.Decide("app.a", "h"); d.Decrypt || d.Reason != "policy" {
		t.Fatalf("owner's never must win: %+v", d)
	}
	if got := chosen(p); len(got) != 1 || got[0].Mode != Never || got[0].Consent || got[0].Default || len(p.Windows()) != 0 {
		t.Fatalf("never kept: %+v", got)
	}
	_ = p.Set(AppPolicy{Package: "app.b", Mode: Task})
	if d := p.Decide("app.b", "h"); d.Decrypt || d.Reason != "consent" {
		t.Fatalf("an explicit choice without consent wins over the default: %+v", d)
	}
	if err := p.Set(AppPolicy{Package: "app.a", Mode: Inherit}); err != nil || !p.Get("app.a").Default {
		t.Fatal("inherit drops the app's choice")
	}
	p.SetDefault("sometimes")
	if p.Default() != Never {
		t.Fatal("unknown default is never")
	}
}

func TestTaskWindows(t *testing.T) {
	c := newClock()
	p := NewPolicies(c.now, nil)
	if _, err := p.Open("app.b", "L1", time.Minute); !errors.Is(err, ErrMode) {
		t.Fatal("window without policy")
	}
	_ = p.Set(AppPolicy{Package: "app.b", Mode: Task})
	if _, err := p.Open("app.b", "L1", time.Minute); !errors.Is(err, ErrConsent) {
		t.Fatal("window without consent")
	}
	_ = p.Set(AppPolicy{Package: "app.b", Mode: Task, Consent: true})
	if d := p.Decide("app.b", "h"); d.Decrypt || d.Reason != "no-window" {
		t.Fatalf("%+v", d)
	}
	w, err := p.Open("app.b", "L1", 2*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if w.Until.Sub(c.now()) != MaxWindow {
		t.Fatal("ttl not capped")
	}
	_, _ = p.Open("app.b", "L2", time.Minute)
	if !p.Decide("app.b", "h").Decrypt {
		t.Fatal("window ignored")
	}
	if p.CloseLease("L1") != 1 {
		t.Fatal("close lease")
	}
	c.add(2 * time.Minute)
	if p.Decide("app.b", "h").Decrypt {
		t.Fatal("expired window still decrypts")
	}
	if len(p.Windows()) != 0 {
		t.Fatal("expired window listed")
	}
	w3, _ := p.Open("app.b", "L3", 0)
	if err := p.Close(w3.ID); err != nil || p.Close(w3.ID) == nil {
		t.Fatal("close")
	}
	_, _ = p.Open("app.b", "L4", 0)
	_ = p.Set(AppPolicy{Package: "app.b", Mode: Never})
	if l := chosen(p); len(p.Windows()) != 0 || len(l) != 1 || l[0].Mode != Never {
		t.Fatal("never must drop windows")
	}
}

func TestPinningNeedsTwoAlertsInWindow(t *testing.T) {
	c := newClock()
	p := NewPinning(c.now)
	if p.Alert("a", "h", 0) {
		t.Fatal("close_notify is no evidence")
	}
	p.Alert("a", "h", 42)
	c.add(11 * time.Minute)
	if p.Alert("a", "h", 42) {
		t.Fatal("strikes must age out")
	}
	if !p.Alert("a", "h", 46) || !p.Pinned("a", "h") {
		t.Fatal("expected pin")
	}
	if l := p.List(); len(l) != 1 || l[0].Host != "h" {
		t.Fatalf("%v", l)
	}
	p.Forget("a", "h")
	if p.Pinned("a", "h") {
		t.Fatal("forget")
	}
}

func TestPinningCountsSilentClosesWithAlerts(t *testing.T) {
	c := newClock()
	p := NewPinning(c.now)
	if p.Closed("a", "h") || p.Pinned("a", "h") {
		t.Fatal("one close pinned the host")
	}
	if p.Closed("b", "h") {
		t.Fatal("strikes leaked across apps")
	}
	c.add(time.Minute)
	if !p.Closed("a", "h") || !p.Pinned("a", "h") {
		t.Fatal("two closes must pin")
	}
	p.Closed("a", "k")
	if !p.Alert("a", "k", 48) {
		t.Fatal("a close and an alert are two strikes")
	}
	p.Forget("a", "h")
	if p.Pinned("a", "h") || p.Closed("a", "h") {
		t.Fatal("forget must clear strikes too")
	}
}

func TestRing(t *testing.T) {
	r := NewRing(3)
	ch, stop := r.Subscribe()
	defer stop()
	big := make([]byte, BodyCap+10)
	r.Add(Flow{Host: "a.example.com", ReqHead: map[string]string{"Authorization": "Bearer x", "Accept": "*/*"}, RespBody: big})
	if f := <-ch; f.ID != 1 || f.ReqHead["Authorization"] != "[redacted]" || !f.Truncated || len(f.RespBody) != BodyCap {
		t.Fatalf("%+v", f.ReqHead)
	}
	for _, h := range []string{"b", "c", "d"} {
		r.Add(Flow{Host: h + ".example.com"})
	}
	all := r.List(FlowFilter{})
	if len(all) != 3 || all[0].ID != 4 || all[2].ID != 2 {
		t.Fatalf("ring order %v", all)
	}
	if _, ok := r.Get(1); ok {
		t.Fatal("oldest must be gone")
	}
	if got := r.List(FlowFilter{Host: "c.", After: 2}); len(got) != 1 || got[0].ID != 3 {
		t.Fatalf("filter %v", got)
	}
	r.Add(Flow{Host: "e.example.com"})
	r.Clear()
	if got := r.List(FlowFilter{}); len(got) != 0 {
		t.Fatalf("clear %v", got)
	}
	r.Add(Flow{Package: "a.b"})
	if got := r.List(FlowFilter{Package: "a.b"}); len(got) != 1 {
		t.Fatalf("after clear %v", got)
	}
}

func chosen(p *Policies) []AppPolicy {
	return slices.DeleteFunc(p.List(), func(a AppPolicy) bool { return Private(a.Package) })
}

func TestServicesOfTheImageAreNeverDecrypted(t *testing.T) {
	p := NewPolicies(time.Now, nil)
	p.SetDefault(Always)
	for _, target := range []string{"com.google.android.gms", "com.android.vending", "app.popcan.store", "com.google.android.gms@10", "app.popcan.store@11"} {
		for _, m := range []Mode{Always, Task, Inherit} {
			if err := p.Set(AppPolicy{Package: target, Mode: m, Consent: true}); !errors.Is(err, ErrPrivate) {
				t.Fatalf("%s %s: %v", target, m, err)
			}
		}
		if _, err := p.Open(target, "L", time.Minute); err == nil {
			t.Fatal("window for", target)
		}
		if d := p.Decide(target, "accounts.google.com"); d.Decrypt {
			t.Fatal("decrypts", target)
		}
	}
	if d := p.Decide("com.example.shop", "h"); !d.Decrypt {
		t.Fatal("others too")
	}
}
