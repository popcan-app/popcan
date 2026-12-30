package netdata

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/popcan-app/popcan/internal/traffic"
)

type pipeListener struct {
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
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
func (l *pipeListener) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)} }

// throughThePlane is a client whose connections go to the server through the listener for routed apps.
func throughThePlane(t *testing.T, version int, h http.HandlerFunc) *http.Client {
	t.Helper()
	cert, key, err := traffic.NewCA("upstream", time.Now)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := traffic.LoadCA(cert, key, time.Now, 4)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := ca.Leaf("files.example")
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(cert)
	protocols := new(http.Protocols)
	protocols.SetHTTP1(version == 1)
	protocols.SetHTTP2(version == 2)
	ln := &pipeListener{conns: make(chan net.Conn), done: make(chan struct{})}
	srv := &http.Server{Handler: h, Protocols: protocols, TLSConfig: &tls.Config{Certificates: []tls.Certificate{*leaf}, MinVersion: tls.VersionTLS12}} //nolint:gosec // the test measures slow transfers
	go func() { _ = srv.ServeTLS(ln, "", "") }()

	w := startWorld(t, Options{})
	w.as(uidFree, liveDst)
	w.p.o.Dial = func(context.Context, string, string) (net.Conn, error) {
		a, b := net.Pipe()
		ln.conns <- b
		return a, nil
	}
	cfg := testConfig()
	st, err := w.p.build(&cfg)
	if err != nil {
		t.Fatal(err)
	}
	w.p.cur.Store(st)
	tr := &http.Transport{
		Protocols:       protocols,
		TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			app, side := net.Pipe()
			go w.p.handleTCP(context.Background(), side)
			return app, nil
		},
	}
	t.Cleanup(func() { tr.CloseIdleConnections(); _ = srv.Close(); _ = w.p.Close() })
	return &http.Client{Transport: tr}
}

const (
	pieces = 30
	pause  = 20 * time.Second
)

type slowBody struct{ left int }

func (s *slowBody) Read(b []byte) (int, error) {
	if s.left == 0 {
		return 0, io.EOF
	}
	s.left--
	time.Sleep(pause)
	return copy(b, "a piece\n"), nil
}

func TestTenMinutesInOneDirection(t *testing.T) {
	whole := strings.Repeat("a piece\n", pieces)
	for version, name := range map[int]string{1: "HTTP/1.1", 2: "HTTP/2"} {
		t.Run(name, func(t *testing.T) {
			for _, up := range []bool{false, true} {
				synctest.Test(t, func(t *testing.T) {
					var got string
					cl := throughThePlane(t, version, func(w http.ResponseWriter, r *http.Request) {
						if b, err := io.ReadAll(r.Body); err != nil {
							t.Error("upload:", err)
						} else {
							got = string(b)
						}
						if up {
							return
						}
						_, _ = io.Copy(flushing{w, http.NewResponseController(w)}, &slowBody{left: pieces})
					})
					method, body := http.MethodGet, io.Reader(nil)
					if up {
						method, body = http.MethodPost, &slowBody{left: pieces}
					}
					start := time.Now()
					q, _ := http.NewRequestWithContext(t.Context(), method, "https://files.example/", body)
					resp, err := cl.Do(q)
					if err != nil {
						t.Fatal(err)
					}
					b, err := io.ReadAll(resp.Body)
					_ = resp.Body.Close()
					if !up {
						got = string(b)
					}
					if err != nil || got != whole || resp.ProtoMajor != version {
						t.Fatalf("up %v: %d of %d bytes over %s after %v, %v", up, len(got), len(whole), resp.Proto, time.Since(start), err)
					}
					if d := time.Since(start); d < pieces*pause {
						t.Fatal("took only", d)
					}
				})
			}
		})
	}
}

type flushing struct {
	io.Writer
	c *http.ResponseController
}

func (f flushing) Write(b []byte) (int, error) {
	n, err := f.Writer.Write(b)
	_ = f.c.Flush()
	return n, err
}

func TestAConnectionQuietOnBothSidesEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		app, side := net.Pipe()
		up, server := net.Pipe()
		done := make(chan time.Time, 1)
		go func() {
			splice(side, up)
			_, _ = side.Close(), up.Close()
			done <- time.Now()
		}()
		go func() { _, _ = io.Copy(io.Discard, server) }()
		time.Sleep(idleSplice - time.Second)
		_, _ = app.Write([]byte("x"))
		last := time.Now()
		if d := (<-done).Sub(last); d != idleSplice {
			t.Fatalf("ended %v after the last byte", d)
		}
	})
}

func TestNeverEndsWhatIsReadNow(t *testing.T) {
	cert, key, err := traffic.NewCA("Popcan test CA", func() time.Time { return noon })
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		change func(*world)
		read   []string
		stands bool
	}{
		"nothing changed":     {func(*world) {}, []string{"com.example.free"}, true},
		"never":               {func(w *world) { w.never("com.example.free") }, []string{"com.example.free"}, false},
		"never, passed by":    {func(w *world) { w.never("com.example.free") }, nil, true},
		"never, another app":  {func(w *world) { w.never("com.example.shop") }, []string{"com.example.free"}, true},
		"never for a profile": {func(w *world) { w.never("com.example.free@10") }, []string{"com.example.free"}, true},
		"off for all":         {func(w *world) { w.p.cur.Load().all = false }, []string{"com.example.free"}, false},
		"no certificate":      {func(w *world) { w.p.cur.Load().ca = nil }, []string{"com.example.free"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := testConfig()
			cfg.Mitm.CertPEM, cfg.Mitm.KeyPEM, cfg.Mitm.Default = cert, key, traffic.Always
			w := newWorld(t, cfg)
			lc := &liveConn{r: route{exit: "direct"}, read: c.read}
			lc.conn.UID, lc.conn.Addr, lc.r.d.Exit = uidFree, netip.MustParseAddrPort(liveDst).Addr(), "direct"
			c.change(w)
			if got := w.p.stands(w.p.cur.Load(), lc); got != c.stands {
				t.Fatal(got)
			}
		})
	}
}

func (w *world) never(target string) { w.p.cur.Load().never[target] = true }

func TestNeverReachesAnOpenConnection(t *testing.T) {
	devCert, devKey, err := traffic.NewCA("Popcan test CA", time.Now)
	if err != nil {
		t.Fatal(err)
	}
	upCert, upKey, err := traffic.NewCA("upstream", time.Now)
	if err != nil {
		t.Fatal(err)
	}
	up, err := traffic.LoadCA(upCert, upKey, time.Now, 4)
	if err != nil {
		t.Fatal(err)
	}
	devRoots, upRoots := x509.NewCertPool(), x509.NewCertPool()
	devRoots.AppendCertsFromPEM(devCert)
	upRoots.AppendCertsFromPEM(upCert)
	w := startWorld(t, Options{Roots: upRoots})
	w.tlsUp = up
	cfg := testConfig()
	cfg.Listeners = freePorts(t)
	cfg.Mitm.CertPEM, cfg.Mitm.KeyPEM, cfg.Mitm.Default = devCert, devKey, traffic.Always
	if _, err := w.p.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	dial := func(roots *x509.CertPool) *tls.Conn {
		w.as(uidFree, liveDst)
		return tls.Client(w.raw(cfg.Listeners.Mitm), &tls.Config{RootCAs: roots, ServerName: "store.example", MinVersion: tls.VersionTLS12})
	}
	c := dial(devRoots)
	if _, err := io.WriteString(c, "GET / HTTP/1.1\r\nHost: store.example\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the connection never became live", func() bool {
		w.p.live.mu.Lock()
		defer w.p.live.mu.Unlock()
		return len(w.p.live.m) == 1
	})
	cfg.Generation++
	cfg.Mitm.Never = []string{"com.example.free"}
	if _, err := w.p.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := c.Read(make([]byte, 1)); err == nil || time.Since(start) > 3*time.Second {
		t.Fatal("the connection goes on being read", err)
	}
	again := dial(upRoots)
	if err := again.Handshake(); err != nil {
		t.Fatal("the next connection does not pass through:", err)
	}
	cfg.Generation++
	cfg.Mitm.Never = []string{"com.example.free", "com.example.shop"}
	if _, err := w.p.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(again, "x"); err != nil {
		t.Fatal("a connection that passes through was ended:", err)
	}
}
