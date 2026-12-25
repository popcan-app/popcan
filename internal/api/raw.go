package api

import (
	"context"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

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
		ctx, end := s.follow(ctx, p, token, scope)
		defer end()
		r = r.WithContext(ctx)
		if r.Body != nil && r.Body != http.NoBody {
			r.Body = followedBody{r.Body, ctx}
		}
		h(w, r)
	})
}

type rawCall struct {
	p      auth.Principal
	token  string
	scope  string
	cancel context.CancelFunc
}

type followedBody struct {
	io.ReadCloser
	ctx context.Context
}

func (b followedBody) Read(p []byte) (int, error) {
	if err := b.ctx.Err(); err != nil {
		return 0, err
	}
	return b.ReadCloser.Read(p)
}

func (s *Server) check(ctx context.Context, c *rawCall) {
	if _, err := s.auth.Authenticate(ctx, c.token); err != nil {
		c.cancel()
		return
	}
	if _, why := s.limited(ctx, c.p, "", c.scope, false, nil); why != "" {
		c.cancel()
	}
}

// follow keeps a raw call where Recheck finds it. It is checked once more here, for what changed meanwhile.
func (s *Server) follow(ctx context.Context, p auth.Principal, token, scope string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	c := &rawCall{p: p, token: token, scope: scope, cancel: cancel}
	s.rawMu.Lock()
	if s.raws == nil {
		s.raws = map[*rawCall]struct{}{}
	}
	s.raws[c] = struct{}{}
	s.rawMu.Unlock()
	s.check(ctx, c)
	return ctx, func() {
		s.rawMu.Lock()
		delete(s.raws, c)
		s.rawMu.Unlock()
		cancel()
	}
}

// Recheck ends the open raw calls whose session or token is gone, and those of tokens that Limit refuses now.
func (s *Server) Recheck(ctx context.Context) {
	ctx = context.WithoutCancel(ctx)
	s.rawMu.Lock()
	open := slices.Collect(maps.Keys(s.raws))
	s.rawMu.Unlock()
	for _, c := range open {
		s.check(ctx, c)
	}
}

// Watch ends open raw calls whose session or token ran out by time, which nobody tells Recheck about.
func (s *Server) Watch(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Recheck(ctx)
		}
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
