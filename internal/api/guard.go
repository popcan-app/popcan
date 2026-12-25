package api

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
)

// localZones cannot be registered by anybody, so a name in them comes from the owner's own network.
var localZones = []string{".localhost", ".local", ".internal", ".home.arpa", ".lan", ".home"}

type Guard struct {
	// Own says whether the server answers under a name that is not of the local network.
	Own func(r *http.Request, name string) bool
	// Pages says whether a name belongs to published pages, where nobody gets the panel.
	Pages func(r *http.Request, name string) bool
	// Machine says whether a path is called by other services alone, which prove themselves in it.
	Machine func(path string) bool
}

// Guard refuses requests under a foreign name, and changes that a page of another address asks for. A caller with a
// good credential is taken under any name: a page that made its own name lead here cannot have one.
func (s *Server) Guard(g Guard, next http.Handler) http.Handler {
	cross := http.NewCrossOriginProtection()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if g.Machine(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		name := HostName(r.Host)
		if g.Pages(r, name) {
			foreign(w, r, name, true)
			return
		}
		if !LocalName(name) && !g.Own(r, name) && !s.Knows(r) {
			foreign(w, r, name, false)
			return
		}
		if bearerOf(r.Header.Get("Authorization")) == "" && cross.Check(r) != nil {
			http.Error(w, "cross-origin request", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Knows takes the session cookie of either scheme: a change of the public address may change how a request counts.
func (s *Server) Knows(r *http.Request) bool {
	for _, token := range []string{bearerOf(r.Header.Get("Authorization")), sessionOf(r, true), sessionOf(r, false)} {
		if token == "" {
			continue
		}
		if _, err := s.auth.Authenticate(r.Context(), token); err == nil {
			return true
		}
	}
	return false
}

// KnowsOwner says whether a request carries the owner's own session.
func (s *Server) KnowsOwner(r *http.Request) bool {
	token := sessionOf(r, secure(r))
	if token == "" {
		return false
	}
	p, err := s.auth.Authenticate(r.Context(), token)
	return err == nil && p.Kind == "owner"
}

func bearerOf(h string) string {
	token, _ := strings.CutPrefix(h, "Bearer ")
	if token == h {
		return ""
	}
	return strings.TrimSpace(token)
}

func HostName(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
}

// NameOf is the name in an address the owner typed, with or without a scheme.
func NameOf(address string) string {
	if !strings.Contains(address, "://") {
		address = "//" + address
	}
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return HostName(u.Host)
}

// LocalName takes IP addresses too: a browser sends one only when it was told to open it.
func LocalName(name string) bool {
	if name == "" {
		return false
	}
	if _, err := netip.ParseAddr(name); err == nil || !strings.ContainsAny(name, ".:") {
		return true
	}
	for _, z := range localZones {
		if strings.HasSuffix(name, z) {
			return true
		}
	}
	return false
}

// CookieName is the name of a cookie of this server. Over https the prefix keeps other names of the same domain from
// setting it; browsers refuse the prefix over http.
func CookieName(name string, secure bool) string {
	if secure {
		return "__Host-" + name
	}
	return name
}

func CookieFor(r Request, name, value string, maxAge int) http.Cookie {
	return http.Cookie{Name: CookieName(name, r.Secure), Value: value, Path: "/", HttpOnly: true, Secure: r.Secure, SameSite: http.SameSiteStrictMode, MaxAge: maxAge}
}

// CookieOf is the value of a cookie CookieFor made, or nothing.
func CookieOf(r *http.Request, name string) string { return cookieOf(r, name, secure(r)) }

func cookieOf(r *http.Request, name string, secure bool) string {
	c, err := r.Cookie(CookieName(name, secure))
	if err != nil {
		return ""
	}
	return c.Value
}

func sessionOf(r *http.Request, secure bool) string { return cookieOf(r, SessionCookie, secure) }

// SetUpAt is told where the owner set the server up and answers how that request counts from now on.
type SetUpAt func(ctx context.Context, r Request) Request
