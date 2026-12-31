package mitm

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/traffic"
)

type rig struct {
	proxy  *Proxy
	addr   string
	flows  chan traffic.Flow
	pins   *traffic.Pinning
	pool   *x509.CertPool
	server *httptest.Server
	target atomic.Value
}

func newRig(t *testing.T, decrypt bool, opts ...func(*Proxy)) *rig {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("Set-Cookie", "s=secret")
		_, _ = w.Write([]byte("hello " + string(b)))
	}))
	t.Cleanup(srv.Close)
	cp, kp, err := traffic.NewCA("test", time.Now)
	if err != nil {
		t.Fatal(err)
	}
	ca, _ := traffic.LoadCA(cp, kp, time.Now, 8)
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(cp)
	upstreamRoots := x509.NewCertPool()
	upstreamRoots.AddCert(srv.Certificate())
	r := &rig{flows: make(chan traffic.Flow, 16), pins: traffic.NewPinning(time.Now), pool: pool, server: srv}
	r.target.Store(srv.Listener.Addr().String())
	r.proxy = &Proxy{
		OrigDst: func(net.Conn) (string, error) { return r.target.Load().(string), nil },
		Owner:   func(net.Conn) Owner { return Owner{UID: 10123, Package: "com.example.shop", Decrypting: true} },
		Decide: func(c Conn) traffic.Decision {
			if why := r.pins.Reason(c.Package, c.PinHost()); why != "" {
				return traffic.Decision{Reason: why}
			}
			return traffic.Decision{Decrypt: decrypt, Reason: "test"}
		},
		CA:       ca,
		Roots:    upstreamRoots,
		Record:   func(f traffic.Flow) { r.flows <- f },
		Alert:    func(c Conn, a uint8) { r.pins.Alert(c.Package, c.PinHost(), a) },
		Closed:   func(c Conn) { r.pins.Closed(c.Package, c.PinHost()) },
		Upstream: func(c Conn) { r.pins.Upstream(c.Package, c.PinHost()) },
	}
	for _, o := range opts {
		o(r.proxy)
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r.addr = ln.Addr().String()
	var wg sync.WaitGroup
	wg.Go(func() { _ = r.proxy.Serve(ln) })
	t.Cleanup(func() { _ = ln.Close(); wg.Wait() })
	return r
}

func (r *rig) client(roots *x509.CertPool) *http.Client {
	return &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", r.addr)
		},
		TLSClientConfig:   &tls.Config{RootCAs: roots, ServerName: "shop.example.com", MinVersion: tls.VersionTLS12},
		ForceAttemptHTTP2: false,
	}}
}

func TestDecryptRecordsHTTP(t *testing.T) {
	r := newRig(t, true)
	resp, err := r.client(r.pool).Post("https://shop.example.com/cart?x=1", "text/plain", strings.NewReader("world"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if string(b) != "hello world" {
		t.Fatalf("body %q", b)
	}
	f := <-r.flows
	if !f.Decrypted || f.Method != http.MethodPost || f.URL != "https://shop.example.com/cart?x=1" || f.Status != 200 || f.Package != "com.example.shop" {
		t.Fatalf("%+v", f)
	}
	if string(f.ReqBody) != "world" || string(f.RespBody) != "hello world" || f.Host != "shop.example.com" {
		t.Fatalf("bodies %q %q", f.ReqBody, f.RespBody)
	}
}

// beyondBuffers is more than the sockets between a client and a proxy that stopped reading may hold.
const beyondBuffers = 256 << 20

type endless struct{ n int }

func (e *endless) Read(b []byte) (int, error) {
	e.n += len(b)
	if e.n > beyondBuffers {
		return 0, io.EOF
	}
	for i := range b {
		b[i] = 'a'
	}
	return len(b), nil
}

func TestHeadersAreCapped(t *testing.T) {
	fits := strings.Repeat("a", 48<<10)
	over := strings.Repeat("a", 64<<10)
	big := strings.Repeat("b", 1<<20)
	for _, c := range []struct {
		name, req, resp, body, err string
	}{
		{"both fit, large bodies", fits, fits, big, ""},
		{"request", over, "", "", "header-size"},
		{"response", "", over, "", "header-size"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, true)
			r.server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
				b, _ := io.ReadAll(q.Body)
				w.Header().Set("X-Big", c.resp)
				_, _ = w.Write(b)
			})
			cl := r.client(r.pool)
			cl.Transport.(*http.Transport).MaxResponseHeaderBytes = 8 << 20
			rounds := 1
			if c.err == "" {
				rounds = 3
			}
			for range rounds {
				q, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://shop.example.com/", strings.NewReader(c.body))
				q.Header.Set("X-Big", c.req)
				resp, err := cl.Do(q)
				if err == nil {
					b, _ := io.ReadAll(resp.Body)
					_ = resp.Body.Close()
					if c.err == "" && string(b) != c.body {
						t.Fatal("body damaged", len(b))
					}
				}
				if c.err == "" && (err != nil || resp.StatusCode != http.StatusOK) || c.err != "" && err == nil && resp.StatusCode == http.StatusOK {
					t.Fatal("wrong answer", err)
				}
				if f := <-r.flows; f.Error != c.err {
					t.Fatalf("flow error %q", f.Error)
				}
			}
		})
	}
}

func TestEndlessHeaderStopsAtTheCap(t *testing.T) {
	r := newRig(t, true)
	c, err := tls.Dial("tcp", r.addr, &tls.Config{RootCAs: r.pool, ServerName: "shop.example.com", MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(time.Minute))
	_, _ = io.WriteString(c, "GET / HTTP/1.1\r\nX: ")
	if n, err := io.Copy(struct{ io.Writer }{c}, &endless{}); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("%d bytes of one header line were taken: %v", n, err)
	}
	if f := <-r.flows; f.Error != "header-size" {
		t.Fatalf("%+v", f)
	}
}

func TestPassthroughWhenNotDecrypting(t *testing.T) {
	r := newRig(t, false)
	roots := x509.NewCertPool()
	roots.AddCert(r.server.Certificate())
	c := r.client(roots)
	c.Transport.(*http.Transport).TLSClientConfig.ServerName = "example.com"
	resp, err := c.Get("https://example.com/")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	c.CloseIdleConnections()
	f := <-r.flows
	if f.Decrypted || f.Host != "example.com" || f.RespSize == 0 || f.Method != "" {
		t.Fatalf("%+v", f)
	}
}

func TestPinnedAfterTwoRejections(t *testing.T) {
	r := newRig(t, true)
	for range 2 {
		c := r.client(x509.NewCertPool())
		if _, err := c.Get("https://shop.example.com/"); err == nil {
			t.Fatal("client trusted an unknown CA")
		}
		if f := <-r.flows; f.Error != "client-handshake" {
			t.Fatalf("%+v", f)
		}
	}
	if !r.pins.Pinned("com.example.shop", "shop.example.com") {
		t.Fatal("not pinned")
	}
	roots := x509.NewCertPool()
	roots.AddCert(r.server.Certificate())
	c := r.client(roots)
	c.Transport.(*http.Transport).TLSClientConfig.ServerName = "shop.example.com"
	c.Transport.(*http.Transport).TLSClientConfig.InsecureSkipVerify = true //nolint:gosec // httptest cert names 127.0.0.1 only
	resp, err := c.Get("https://shop.example.com/")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	c.CloseIdleConnections()
	if f := <-r.flows; f.Decrypted || f.Reason != "pinned" {
		t.Fatalf("%+v", f)
	}
}

func TestSelfLoopAndAlerts(t *testing.T) {
	r := newRig(t, true, func(p *Proxy) { p.Self = func(string) bool { return true } })
	c, err := (&net.Dialer{}).DialContext(context.Background(), "tcp", r.addr)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	if n, _ := c.Read(make([]byte, 1)); n != 0 {
		t.Fatal("self loop served")
	}
	_ = c.Close()
	if a, ok := clientAlert(errString("remote error: tls: unknown certificate authority")); !ok || a != 48 {
		t.Fatal(a)
	}
	if _, ok := clientAlert(errString("EOF")); ok {
		t.Fatal("eof as alert")
	}
}

type errString string

func (e errString) Error() string { return string(e) }

type drip struct{ left int }

func (d *drip) Read(b []byte) (int, error) {
	if d.left == 0 {
		return 0, io.EOF
	}
	if len(b) > copyBuffer {
		return 0, io.ErrShortBuffer
	}
	d.left--
	return copy(b, "x"), nil
}

type greedy struct {
	strings.Builder
	used bool
}

func (g *greedy) ReadFrom(r io.Reader) (int64, error) {
	g.used = true
	return io.Copy(&g.Builder, r)
}

func TestCopyUsesTheSmallBuffer(t *testing.T) {
	var g greedy
	if n, err := Copy(&g, &drip{left: 3}); err != nil || n != 3 || g.String() != "xxx" || g.used {
		t.Fatal(n, err, g.String(), g.used)
	}
}
