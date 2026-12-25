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
		} else if v := sessionOf(r, req.Secure); v != "" {
			token, cookieAuth, req.Session = v, true, v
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
		if p.Lite() {
			http.Error(w, liteRefusal, http.StatusForbidden)
			return
		}
		if scope == "" && p.Kind != "owner" {
			http.Error(w, "only the owner's own session can do this", http.StatusForbidden)
			return
		}
		if scope != "" && !p.Can(scope) {
			http.Error(w, "token lacks scope "+scope, http.StatusForbidden)
			return
		}
		if code, why := s.refused(r.Context(), p, "", r.PathValue); why != "" {
			http.Error(w, why, code)
			return
		}
		if code, why := s.limited(r.Context(), p, "", scope, false, r); why != "" {
			http.Error(w, why, code)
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

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (s *Server) RawObserved(scope, operation string, h http.HandlerFunc) http.Handler {
	return s.Raw(scope, func(w http.ResponseWriter, r *http.Request) {
		if s.observe == nil || r.Method == http.MethodGet || r.Method == http.MethodHead {
			h(w, r)
			return
		}
		sw := &statusWriter{ResponseWriter: w}
		defer func() {
			p, _ := PrincipalFrom(r.Context())
			s.observe(context.WithoutCancel(r.Context()), Event{Principal: p, Operation: operation, Target: r.PathValue("id"), Status: max(sw.status, http.StatusOK)})
		}()
		h(sw, r)
	})
}
