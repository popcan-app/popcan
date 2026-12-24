package mitm

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/popcan-app/popcan/internal/traffic"
)

func upstream(t *testing.T, change func(*tls.Config)) (*httptest.Server, func(*Proxy)) {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "hello") }))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS12}
	change(srv.TLS)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv, func(p *Proxy) {
		target := srv.Listener.Addr().String()
		p.OrigDst = func(net.Conn) (string, error) { return target, nil }
		p.Roots = x509.NewCertPool()
		p.Roots.AddCert(srv.Certificate())
	}
}

func upstreamRig(t *testing.T, change func(*tls.Config), opts ...func(*Proxy)) *rig {
	t.Helper()
	srv, to := upstream(t, change)
	r := newRig(t, true, append([]func(*Proxy){to}, opts...)...)
	r.server = srv
	return r
}

func (r *rig) straight(t *testing.T, cfg *tls.Config) *tls.Conn {
	t.Helper()
	cfg.MinVersion, cfg.InsecureSkipVerify = tls.VersionTLS12, true
	c, _ := r.handshake(t, cfg)
	if !c.ConnectionState().PeerCertificates[0].Equal(r.server.Certificate()) {
		t.Fatal("the app does not see the server's own certificate")
	}
	return c
}

func TestAnAppThatSpeaksOnlyHTTP2PassesThrough(t *testing.T) {
	for _, protos := range [][]string{{"h2"}, {"x-custom"}} {
		r := upstreamRig(t, func(c *tls.Config) { c.NextProtos = protos })
		c := r.straight(t, &tls.Config{ServerName: "shop.example.com", NextProtos: protos})
		if p := c.ConnectionState().NegotiatedProtocol; p != protos[0] {
			t.Fatalf("negotiated %q", p)
		}
		_ = c.Close()
		if f := <-r.flows; f.Decrypted || f.Reason != "protocol" || f.Error != "" {
			t.Fatalf("%+v", f)
		}
	}
}

func TestANameWeCannotSignForPassesThrough(t *testing.T) {
	r := newRig(t, true)
	_ = r.straight(t, &tls.Config{ServerName: "my_shop.example.com"}).Close()
	if f := <-r.flows; f.Decrypted || f.Reason != "name" || f.Error != "" {
		t.Fatalf("%+v", f)
	}
}

func onlyH2(c *tls.Config) {
	c.NextProtos = []string{"h2"}
	c.GetConfigForClient = func(h *tls.ClientHelloInfo) (*tls.Config, error) {
		if !slices.Contains(h.SupportedProtos, "h2") {
			return nil, errors.New("only h2")
		}
		return nil, nil //nolint:nilnil // nil means the server's own config
	}
}

func TestAServerThatRefusesUsPassesThrough(t *testing.T) {
	for name, c := range map[string]struct {
		server func(*tls.Config)
		proxy  func(*Proxy)
	}{
		"only h2":            {server: onlyH2, proxy: func(*Proxy) {}},
		"private authority":  {server: func(*tls.Config) {}, proxy: func(p *Proxy) { p.Roots = x509.NewCertPool() }},
		"client certificate": {server: func(c *tls.Config) { c.ClientAuth = tls.RequireAnyClientCert }, proxy: func(*Proxy) {}},
	} {
		t.Run(name, func(t *testing.T) {
			r := upstreamRig(t, c.server, c.proxy)
			for range 2 {
				cfg := &tls.Config{RootCAs: r.pool, ServerName: "shop.example.com", NextProtos: []string{"h2", "http/1.1"}, MinVersion: tls.VersionTLS12}
				c, _ := r.handshake(t, cfg)
				_, _ = io.WriteString(c, "GET / HTTP/1.1\r\nHost: shop.example.com\r\n\r\n")
				_, _ = io.Copy(io.Discard, c)
				_ = c.Close()
				if f := <-r.flows; f.Error == "" {
					t.Fatalf("%+v", f)
				}
			}
			raw, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", r.addr)
			if err != nil {
				t.Fatal(err)
			}
			c := tls.Client(raw, &tls.Config{ServerName: "shop.example.com", NextProtos: []string{"h2", "http/1.1"}, InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}) //nolint:gosec // the certificate itself is compared
			_ = c.HandshakeContext(t.Context())
			if peers := c.ConnectionState().PeerCertificates; len(peers) == 0 || !peers[0].Equal(r.server.Certificate()) {
				t.Fatal("still decrypted")
			}
			_ = c.Close()
			if f := <-r.flows; f.Decrypted || f.Reason != traffic.ReasonUpstream {
				t.Fatalf("%+v", f)
			}
		})
	}
}

func TestAnUnreachableServerIsNoReasonToPassThrough(t *testing.T) {
	for name, answer := range map[string]string{"hang-up": "", "not TLS": "HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\n\r\n"} {
		t.Run(name, func(t *testing.T) { unreachable(t, answer) })
	}
}

func unreachable(t *testing.T, answer string) {
	t.Helper()
	hangUp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = hangUp.Close() })
	go func() {
		for {
			c, err := hangUp.Accept()
			if err != nil {
				return
			}
			if answer != "" {
				_, _ = c.Read(make([]byte, 4096))
				_, _ = io.WriteString(c, answer)
			}
			_ = c.Close()
		}
	}()
	target := hangUp.Addr().String()
	r := newRig(t, true, func(p *Proxy) { p.OrigDst = func(net.Conn) (string, error) { return target, nil } })
	for range 3 {
		c, _ := r.handshake(t, &tls.Config{RootCAs: r.pool, ServerName: "shop.example.com", MinVersion: tls.VersionTLS12})
		_, _ = io.Copy(io.Discard, c)
		_ = c.Close()
		if f := <-r.flows; f.Error != "upstream-handshake" {
			t.Fatalf("%+v", f)
		}
	}
	if len(r.pins.List()) != 0 {
		t.Fatal("a broken connection is taken for one that refuses us")
	}
}

func TestARejectionWithoutANameIsKeptByAddress(t *testing.T) {
	r := newRig(t, true)
	for range 2 {
		raw, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", r.addr)
		if err != nil {
			t.Fatal(err)
		}
		if tls.Client(raw, &tls.Config{ServerName: "127.0.0.1", RootCAs: x509.NewCertPool(), MinVersion: tls.VersionTLS12}).HandshakeContext(t.Context()) == nil {
			t.Fatal("client trusted an unknown CA")
		}
		_ = raw.Close()
		<-r.flows
	}
	if l := r.pins.List(); len(l) != 1 || l[0].Host != "127.0.0.1" {
		t.Fatalf("%+v", l)
	}
	_ = r.straight(t, &tls.Config{ServerName: "127.0.0.1"}).Close()
	if f := <-r.flows; f.Decrypted || f.Reason != traffic.ReasonPinned {
		t.Fatalf("%+v", f)
	}
}

func TestTheSlotIsTakenOnlyToDecrypt(t *testing.T) {
	var asked atomic.Int32
	r := upstreamRig(t, func(c *tls.Config) { c.NextProtos = []string{"h2", "http/1.1"} }, func(p *Proxy) { p.Slot = func() bool { asked.Add(1); return false } })
	_ = r.straight(t, &tls.Config{ServerName: "shop.example.com", NextProtos: []string{"h2"}}).Close()
	if f := <-r.flows; f.Reason != "protocol" || asked.Load() != 0 {
		t.Fatalf("%+v %d", f, asked.Load())
	}
	_ = r.straight(t, &tls.Config{ServerName: "shop.example.com"}).Close()
	if f := <-r.flows; f.Decrypted || f.Reason != "busy" || asked.Load() != 1 {
		t.Fatalf("%+v %d", f, asked.Load())
	}
}
