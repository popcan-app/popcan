package mitm

import (
	"context"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/traffic"
)

func TestReplaySendsTheAppsHeaders(t *testing.T) {
	var got *http.Request
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[1,2]}` + strings.Repeat(" ", traffic.BodyCap)))
	}))
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	dial := func() net.Conn {
		c, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	req := traffic.ReplayRequest{
		UID: 10123, Package: "lt.iki.app", Dst: srv.Listener.Addr().String(), Host: "example.com", Method: "GET",
		URL: "https://example.com/orders/42?x=1", Header: map[string]string{"Cookie": "sid=1", "Authorization": "Bearer t"},
	}
	var f traffic.Flow
	Replay(t.Context(), dial(), roots, req, &f)
	if f.Error != "" || f.Status != 200 || !strings.HasPrefix(string(f.RespBody), `{"items":[1,2]}`) || f.RespHead["Content-Type"] != "application/json" {
		t.Fatalf("flow %+v", f)
	}
	if got.URL.RequestURI() != "/orders/42?x=1" || got.Header.Get("Cookie") != "sid=1" || got.Header.Get("Authorization") != "Bearer t" || got.Host != "example.com" {
		t.Fatalf("request %v %v", got.URL, got.Header)
	}
	if ua := got.Header.Get("User-Agent"); ua != "" {
		t.Fatalf("a replay adds no user agent of its own: %q", ua)
	}
	if f.RespSize <= traffic.BodyCap {
		t.Fatalf("the size counts the whole body: %d", f.RespSize)
	}

	f = traffic.Flow{}
	Replay(t.Context(), dial(), x509.NewCertPool(), req, &f)
	if f.Error != "upstream-handshake" || f.Status != 0 {
		t.Fatalf("an unverified server gets nothing: %+v", f)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	f = traffic.Flow{}
	Replay(ctx, dial(), roots, req, &f)
	if f.Error == "" {
		t.Fatal("a cancelled replay fails")
	}
}
