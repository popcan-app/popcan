package api

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

const proxy = "192.0.2.1"

func seen(t *testing.T, origin string, change func(*http.Request)) (scheme, visitor string) {
	t.Helper()
	trusted := func(_ context.Context, a netip.Addr) bool { return a == netip.MustParseAddr(proxy) }
	h := Forwarded(trusted, func(context.Context) string { return origin }, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		scheme, visitor = OriginOf(r), visitorOf(r)
	}))
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.Host = "panel.example"
	change(r)
	h.ServeHTTP(httptest.NewRecorder(), r)
	return scheme, visitor
}

func TestForwardedHeadersAreBelievedOnlyFromTheProxy(t *testing.T) {
	t.Parallel()
	const plain, secured = "http://panel.example", "https://panel.example"
	tests := []struct {
		name, peer, proto, client string
		origin, host              string
		scheme, visitor           string
	}{
		{name: "no headers", peer: "203.0.113.9:1", scheme: plain, visitor: "203.0.113.9"},
		{name: "forged by a visitor", peer: "203.0.113.9:1", proto: "https", client: "198.51.100.1", scheme: plain, visitor: "203.0.113.9"},
		{name: "forged as the proxy's own address", peer: "203.0.113.9:1", proto: "https", client: proxy, scheme: plain, visitor: "203.0.113.9"},
		{name: "the proxy", peer: proxy + ":1", proto: "https", client: "198.51.100.1", scheme: secured, visitor: "198.51.100.1"},
		{name: "the proxy over IPv4 in IPv6", peer: "[::ffff:" + proxy + "]:1", proto: "https", client: "::ffff:198.51.100.1", scheme: secured, visitor: "198.51.100.1"},
		{name: "forged in front of the proxy's word", peer: proxy + ":1", proto: "https, http", client: "198.51.100.1, 203.0.113.9", scheme: plain, visitor: "203.0.113.9"},
		{name: "the proxy names nobody", peer: proxy + ":1", proto: "https", client: "198.51.100.1, unknown", scheme: secured, visitor: proxy},
		{name: "the proxy adds a port", peer: proxy + ":1", client: "[2001:db8:1:2::3]:44", scheme: plain, visitor: "2001:db8:1:2::/64"},
		{name: "one network of IPv6", peer: "[2001:db8:1:2:ffff::9]:1", scheme: plain, visitor: "2001:db8:1:2::/64"},
		{name: "no address", peer: "@", proto: "https", client: "198.51.100.1", scheme: plain, visitor: ""},
		{name: "the owner's address", peer: "203.0.113.9:1", origin: secured + "/", scheme: secured, visitor: "203.0.113.9"},
		{name: "the owner's address with its port", peer: "203.0.113.9:1", origin: secured + ":443", scheme: secured, visitor: "203.0.113.9"},
		{name: "another address than the owner's", peer: "203.0.113.9:1", origin: "https://other.example", scheme: plain, visitor: "203.0.113.9"},
		{name: "another port than the owner's", peer: "203.0.113.9:1", origin: "https://panel.example:8443", scheme: plain, visitor: "203.0.113.9"},
		{name: "the owner's address without TLS", peer: "203.0.113.9:1", origin: plain, scheme: plain, visitor: "203.0.113.9"},
		{name: "a broken setting", peer: "203.0.113.9:1", origin: "https://%zz", scheme: plain, visitor: "203.0.113.9"},
	}
	for _, tt := range tests {
		scheme, visitor := seen(t, tt.origin, func(r *http.Request) {
			r.RemoteAddr = tt.peer
			if tt.proto != "" {
				r.Header.Set("X-Forwarded-Proto", tt.proto)
			}
			if tt.client != "" {
				r.Header.Set("X-Forwarded-For", tt.client)
			}
		})
		if scheme != tt.scheme || visitor != tt.visitor {
			t.Errorf("%s: %s %q", tt.name, scheme, visitor)
		}
	}
}

func TestAForgedLineBeforeTheProxysIsIgnored(t *testing.T) {
	t.Parallel()
	scheme, visitor := seen(t, "", func(r *http.Request) {
		r.RemoteAddr = proxy + ":1"
		r.Header["X-Forwarded-For"] = []string{"198.51.100.1", "203.0.113.9"}
		r.Header["X-Forwarded-Proto"] = []string{"https", "http"}
	})
	if scheme != "http://panel.example" || visitor != "203.0.113.9" {
		t.Fatal(scheme, visitor)
	}
}

func TestSchemeWithoutTheWrapper(t *testing.T) {
	t.Parallel()
	r := httptest.NewRequest(http.MethodGet, "http://panel.example/", nil)
	r.Header.Set("X-Forwarded-Proto", "https")
	if got := OriginOf(r); got != "http://panel.example" {
		t.Fatal(got)
	}
	r.TLS = &tls.ConnectionState{}
	if got := OriginOf(r); got != "https://panel.example" {
		t.Fatal(got)
	}
}

func FuzzParseClient(f *testing.F) {
	for _, s := range []string{"198.51.100.1", "[2001:db8::1]:80", "fe80::1%eth0", "[", "]:1", "unknown", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		a := parseClient(s)
		if a.IsValid() && (a.Zone() != "" || a.Is4In6() || parseClient(a.String()) != a) {
			t.Fatalf("%q: %v", s, a)
		}
	})
}
