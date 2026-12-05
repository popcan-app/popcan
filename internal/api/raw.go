package api

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

func (s *Server) Raw(scope string, h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := Request{Host: r.Host, Secure: secure(r), UserAgent: r.UserAgent()}
		token := ""
		cookieAuth := false
		if v := r.Header.Get("Authorization"); strings.HasPrefix(v, "Bearer ") {
			token = strings.TrimSpace(strings.TrimPrefix(v, "Bearer "))
		} else if c, err := r.Cookie(SessionCookie); err == nil {
			token, cookieAuth, req.Session = c.Value, true, c.Value
		}
		if token == "" {
			http.Error(w, "sign in first", http.StatusUnauthorized)
			return
		}
		p, err := s.auth.Authenticate(r.Context(), token)
		if err != nil {
			http.Error(w, "sign in first", http.StatusUnauthorized)
			return
		}
		if cookieAuth {
			if !sameOrigin(r.Header.Get("Origin"), req.Origin()) {
				http.Error(w, "cross-origin request", http.StatusForbidden)
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get(CSRFHeader) != "1" {
				http.Error(w, "missing "+CSRFHeader+" header", http.StatusForbidden)
				return
			}
		}
		if scope != "" && !p.Can(scope) {
			http.Error(w, "token lacks scope "+scope, http.StatusForbidden)
			return
		}
		ctx := context.WithValue(context.WithValue(r.Context(), requestKey, req), principalKey, p)
		h(w, r.WithContext(ctx))
	})
}

func sameOrigin(origin, want string) bool {
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Scheme+"://"+u.Host, want)
}
