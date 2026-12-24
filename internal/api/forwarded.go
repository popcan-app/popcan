package api

import (
	"context"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
)

type forwarded struct {
	https bool
	addr  netip.Addr
}

func forwardedOf(r *http.Request) forwarded {
	f, _ := r.Context().Value(forwardedKey).(forwarded)
	return f
}

// Forwarded believes X-Forwarded-Proto and X-Forwarded-For only from a trusted peer. For anyone else the scheme is https
// only on a TLS connection or under the address the owner gave the server; origin answers that address or nothing.
func Forwarded(trusted func(netip.Addr) bool, origin func(context.Context) string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f := forwarded{https: r.TLS == nil && HTTPSAt(origin(r.Context()), r.Host)}
		proto, client := last(r.Header.Values("X-Forwarded-Proto")), last(r.Header.Values("X-Forwarded-For"))
		if proto != "" || client != "" {
			if peer := peerOf(r); peer.IsValid() && trusted(peer) {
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

func visitorOf(r *http.Request) string {
	a := forwardedOf(r).addr
	if !a.IsValid() {
		a = peerOf(r)
	}
	if !a.IsValid() {
		return ""
	}
	if a.Is6() {
		p, _ := a.Prefix(64)
		return p.String()
	}
	return a.String()
}
