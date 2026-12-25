package api

import (
	"context"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/auth"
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
		if p.Kind != "owner" && s.limit != nil {
			var end func()
			ctx, end = s.follow(ctx, p, scope)
			defer end()
		}
		h(w, r.WithContext(ctx))
	})
}

type rawCall struct {
	p      auth.Principal
	scope  string
	cancel context.CancelFunc
}

func (c *rawCall) check(ctx context.Context, limit Limit) {
	if _, why := limit(ctx, c.p, "", c.scope, func() (string, bool) { return "", false }); why != "" {
		c.cancel()
	}
}

// follow keeps a raw call where Recheck finds it. It is checked once more here, for an answer that changed meanwhile.
func (s *Server) follow(ctx context.Context, p auth.Principal, scope string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	c := &rawCall{p: p, scope: scope, cancel: cancel}
	s.rawMu.Lock()
	if s.raws == nil {
		s.raws = map[*rawCall]struct{}{}
	}
	s.raws[c] = struct{}{}
	s.rawMu.Unlock()
	c.check(ctx, s.limit)
	return ctx, func() {
		s.rawMu.Lock()
		delete(s.raws, c)
		s.rawMu.Unlock()
		cancel()
	}
}

// Recheck ends the open streams of tokens that Limit refuses now.
func (s *Server) Recheck(ctx context.Context) {
	s.rawMu.Lock()
	open := slices.Collect(maps.Keys(s.raws))
	s.rawMu.Unlock()
	for _, c := range open {
		c.check(ctx, s.limit)
	}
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
