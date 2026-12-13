package mitm

import (
	"crypto/sha256"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

func (r *rig) handshake(t *testing.T, cfg *tls.Config) (*tls.Conn, net.Conn) {
	t.Helper()
	raw, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", r.addr)
	if err != nil {
		t.Fatal(err)
	}
	c := tls.Client(raw, cfg)
	if err := c.HandshakeContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	return c, raw
}

func (r *rig) noFlow(t *testing.T) {
	t.Helper()
	select {
	case f := <-r.flows:
		t.Fatalf("unexpected flow %+v", f)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestPinnerClosingAfterTheHandshakeIsPinned(t *testing.T) {
	for _, c := range []struct {
		name  string
		max   uint16
		close func(*tls.Conn, net.Conn)
	}{
		{"close_notify", tls.VersionTLS13, func(c *tls.Conn, _ net.Conn) { _ = c.Close() }},
		{"fin", tls.VersionTLS13, func(_ *tls.Conn, raw net.Conn) { _ = raw.Close() }},
		{"tls12", tls.VersionTLS12, func(c *tls.Conn, _ net.Conn) { _ = c.Close() }},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, true)
			want := sha256.Sum256(r.server.Certificate().RawSubjectPublicKeyInfo)
			cfg := &tls.Config{RootCAs: r.pool, ServerName: "shop.example.com", MinVersion: tls.VersionTLS12, MaxVersion: c.max}
			for range 2 {
				tc, raw := r.handshake(t, cfg)
				leaf := tc.ConnectionState().PeerCertificates[0]
				if sha256.Sum256(leaf.RawSubjectPublicKeyInfo) == want {
					t.Fatal("pin matched our leaf")
				}
				c.close(tc, raw)
				if f := <-r.flows; f.Error != "client-closed" || !f.Decrypted || f.Method != "" {
					t.Fatalf("%+v", f)
				}
			}
			if !r.pins.Pinned("d1", "com.example.shop", "shop.example.com") {
				t.Fatal("not pinned")
			}
			tc, _ := r.handshake(t, &tls.Config{ServerName: "shop.example.com", InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}) //nolint:gosec // the test compares the key itself
			if sha256.Sum256(tc.ConnectionState().PeerCertificates[0].RawSubjectPublicKeyInfo) != want {
				t.Fatal("pinned host still decrypted")
			}
			_ = tc.Close()
			if f := <-r.flows; f.Decrypted || f.Reason != "pinned" {
				t.Fatalf("%+v", f)
			}
		})
	}
}

func TestIdleConnectionClosedLaterIsNotPinning(t *testing.T) {
	r := newRig(t, true)
	cfg := &tls.Config{RootCAs: r.pool, ServerName: "shop.example.com", MinVersion: tls.VersionTLS12}
	for range 2 {
		tc, _ := r.handshake(t, cfg)
		time.Sleep(silentClose + 100*time.Millisecond)
		_ = tc.Close()
		r.noFlow(t)
	}
	if r.pins.Pinned("d1", "com.example.shop", "shop.example.com") {
		t.Fatal("idle connections marked the host pinned")
	}
}

func TestClientThatSentBytesIsNotPinning(t *testing.T) {
	r := newRig(t, true)
	cfg := &tls.Config{RootCAs: r.pool, ServerName: "shop.example.com", NextProtos: []string{"h2", "http/1.1"}, MinVersion: tls.VersionTLS12}
	for range 2 {
		tc, _ := r.handshake(t, cfg)
		if p := tc.ConnectionState().NegotiatedProtocol; p != "http/1.1" {
			t.Fatalf("negotiated %q", p)
		}
		_, _ = io.WriteString(tc, "PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n")
		_ = tc.Close()
		for {
			select {
			case f := <-r.flows:
				if f.Error == "client-closed" {
					t.Fatalf("%+v", f)
				}
				continue
			case <-time.After(300 * time.Millisecond):
			}
			break
		}
	}
	cl := r.client(r.pool)
	tr := cl.Transport.(*http.Transport)
	tr.ForceAttemptHTTP2, tr.DisableKeepAlives = true, true
	for range 2 {
		resp, err := cl.Get("https://shop.example.com/")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if f := <-r.flows; f.Error != "" || f.Status != http.StatusOK {
			t.Fatalf("%+v", f)
		}
	}
	r.noFlow(t)
	if r.pins.Pinned("d1", "com.example.shop", "shop.example.com") {
		t.Fatal("a client that spoke marked the host pinned")
	}
}
