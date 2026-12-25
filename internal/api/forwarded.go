package api

import (
	"context"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
)

type forwarded struct {
	https   bool
	named   bool
	trusted bool
	addr    netip.Addr
}

// Proxy is what the server makes of whoever handed it a request.
type Proxy struct {
	Peer netip.Addr
	// Named says whether X-Forwarded-For holds a visitor's address, Trusted whether the peer is believed.
	Named, Trusted bool
}

func ProxyOf(r *http.Request) Proxy {
	f := forwardedOf(r)
	return Proxy{Peer: peerOf(r), Named: f.named, Trusted: f.trusted}
}

func forwardedOf(r *http.Request) forwarded {
	f, _ := r.Context().Value(forwardedKey).(forwarded)
	return f
}

// Forwarded believes X-Forwarded-Proto and X-Forwarded-For only from a trusted peer. For anyone else the scheme is https
// only on a TLS connection or under the address the owner gave the server; origin answers that address or nothing.
func Forwarded(trusted func(context.Context, netip.Addr) bool, origin func(context.Context) string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f := forwarded{https: r.TLS == nil && HTTPSAt(origin(r.Context()), r.Host)}
		proto, client := last(r.Header.Values("X-Forwarded-Proto")), last(r.Header.Values("X-Forwarded-For"))
		if proto != "" || client != "" {
			f.named = parseClient(client).IsValid()
			if peer := peerOf(r); peer.IsValid() && trusted(r.Context(), peer) {
				f.trusted = true
				f.https = f.https || strings.EqualFold(proto, "https")
				f.addr = parseClient(client)
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), forwardedKey, f)))
	})
}

// HTTPSAt says whether host is the one of an https origin.
func HTTPSAt(origin, host string) bool {
	u, err := url.Parse(origin)
	return err == nil && u.Scheme == "https" && u.Host != "" && strings.EqualFold(strings.TrimSuffix(u.Host, ":443"), strings.TrimSuffix(host, ":443"))
}

// last is what the nearest proxy wrote: proxies append, so everything before it is the client's word.
func last(values []string) string {
	if len(values) == 0 {
		return ""
	}
	v := values[len(values)-1]
	return strings.TrimSpace(v[strings.LastIndexByte(v, ',')+1:])
}

func parseClient(s string) netip.Addr {
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr().WithZone("").Unmap()
	}
	a, err := netip.ParseAddr(strings.TrimSuffix(strings.TrimPrefix(s, "["), "]"))
	if err != nil {
		return netip.Addr{}
	}
	return a.WithZone("").Unmap()
}

func peerOf(r *http.Request) netip.Addr { return parseClient(r.RemoteAddr) }

// VisitorOf is the address a request comes from as far as it is known, for limits only: of IPv6 the network of 64 bits.
func VisitorOf(r *http.Request) string { return visitorOf(r) }

// AddressOf is the address a request comes from as far as it is known, whole.
func AddressOf(r *http.Request) netip.Addr {
	if a := forwardedOf(r).addr; a.IsValid() {
		return a
	}
	return peerOf(r)
}

func visitorOf(r *http.Request) string {
	a := AddressOf(r)
	if !a.IsValid() {
		return ""
	}
	if a.Is6() {
		p, _ := a.Prefix(64)
		return p.String()
	}
	return a.String()
}
