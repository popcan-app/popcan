package serverapps

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// signInFor is how long an app may take to answer the sign-in at all. One that says no is not asked again.
	signInFor   = time.Minute
	signInEvery = 5 * time.Second
	signInAsk   = 30 * time.Second
	maxPage     = 4 << 20
)

var (
	errRefused = errors.New("serverapps: the app refused the sign-in that Popcan made")
	errSilent  = errors.New("no answer")
	// errUnsure: the app was too busy, or had a fault, to say whether it takes the password.
	errUnsure = errors.New("no answer about the password")
)

// signsIn tries the sign-in Popcan made, as the shelf describes it: after the first installation, where a refusal restarts
// the app once, and at each later start of an app that refused it then. What it finds is on the card and ends no job.
func (w *work) signsIn(ctx context.Context) error {
	if w.m.o.Dial == nil || w.kind != Install && w.kind != Start && w.kind != Restart {
		return nil
	}
	row, err := w.m.o.Store.Q.ServerAppGet(ctx, w.app)
	if err != nil {
		return err
	}
	first := w.kind == Install && w.d.Old == ""
	if !first && row.CardRefusedAt == 0 {
		return nil
	}
	kept, err := found(w.m.o.Store.Q.ServerAppPlanGet(ctx, db.ServerAppPlanGetParams{App: w.app, Hash: w.d.Plan}))
	if err != nil {
		return err
	}
	p, err := spec.Decode([]byte(kept.Plan))
	if err != nil {
		return err
	}
	from := w.m.fileOfPack(ctx, w.app, kept.Tree)
	if from == nil || p.Admin == nil || p.Web == nil {
		return nil
	}
	steps := from.pack.Test.SignIn
	if len(steps) == 0 {
		return nil
	}
	err = w.tries(ctx, p, steps)
	if err != nil && ctx.Err() == nil && first && !w.d.Again {
		w.d.Again = true
		if err := w.save(ctx); err != nil {
			return err
		}
		if err := w.halt(ctx); err != nil {
			return err
		}
		if err := w.start(ctx, w.d.Plan); err != nil {
			return err
		}
		err = w.tries(ctx, p, steps)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	at := int64(0)
	if err != nil {
		w.m.warn(ctx, "a server app does not take the sign-in that Popcan made", w.app, err)
		at = w.m.o.Now().Unix()
	}
	_, err = w.m.o.Store.Q.ServerAppCardRefusedSet(ctx, db.ServerAppCardRefusedSetParams{CardRefusedAt: at, ID: w.app})
	return err
}

func (w *work) tries(ctx context.Context, p spec.Plan, steps []shelf.Request) error {
	s, err := w.slot(ctx, p)
	if err != nil {
		return err
	}
	st, err := w.look(ctx)
	if err != nil {
		return err
	}
	if st == nil {
		return run.ErrNotFound
	}
	words := map[string]string{"login": p.Admin.Login, "password": s.Secrets[p.Admin.Password], "address": s.Address}
	for until := w.m.o.Now().Add(signInFor); ; {
		_, err := w.m.enter(ctx, w.app, *p.Web, s.Address, st.Host, steps, words, visitor{})
		if err == nil || errors.Is(err, errRefused) || !w.m.o.Now().Before(until) {
			return err
		}
		if err := w.m.wait(ctx, signInEvery); err != nil {
			return err
		}
	}
}

// enter goes through the steps as a new browser that the door let in, and answers the cookies the app gave it.
func (m *Manager) enter(ctx context.Context, app string, web spec.Web, address, inner string, steps []shelf.Request, words map[string]string, v visitor) ([]string, error) {
	g, err := m.guest(app, web, address, inner, words, v)
	if err != nil {
		return nil, err
	}
	defer g.leave()
	if err := g.follows(ctx, steps); err != nil {
		return nil, err
	}
	return g.set, nil
}

// follows goes through a recipe and keeps its words. errRefused: the app does not take the password.
func (g *guest) follows(ctx context.Context, steps []shelf.Request) error {
	for _, q := range steps {
		a, err := g.ask(ctx, q)
		if err != nil {
			return err
		}
		if err := q.Takes(a.status, a.body, g.words); err != nil {
			if q.Holds("password") && refuses(a.status) {
				return errors.Join(errRefused, err)
			}
			if a.status == http.StatusTooManyRequests || a.status == http.StatusLocked || a.status >= http.StatusInternalServerError {
				return errors.Join(errUnsure, err)
			}
			return err
		}
	}
	return nil
}

func refuses(status int) bool {
	return status == http.StatusBadRequest || status == http.StatusUnauthorized || status == http.StatusForbidden
}

// jar keeps cookies for https at an http address too, as the door hands them on without that word.
type jar struct{ *cookiejar.Jar }

func (j jar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	for _, c := range cookies {
		c.Secure = false
	}
	j.Jar.SetCookies(u, cookies)
}

// guest is a new browser at an app that the door let in. set are the cookies it got.
type guest struct {
	web     spec.Web
	at      *url.URL
	inner   string
	browser http.Client
	words   map[string]string
	// given are the words that are secrets of the file.
	given []string
	v     visitor
	set   []string
	leave func()
}

type answered struct {
	status int
	body   string
	heads  http.Header
	// more says that the body is only the beginning of it.
	more bool
}

func (m *Manager) guest(app string, web spec.Web, address, inner string, words map[string]string, v visitor) (*guest, error) {
	outer, err := url.Parse(address)
	if err != nil || outer.Host == "" {
		outer = &url.URL{Scheme: "http", Host: "localhost"}
	}
	kept, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		c, err := m.o.Dial(ctx, app, web.Service, web.Port)
		if err == nil && web.TLS {
			c = tls.Client(c, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // a certificate of the app itself, over a socket
		}
		return c, err
	}
	way := &http.Transport{DialContext: dial, DialTLSContext: dial}
	return &guest{
		web: web, at: outer, inner: inner, words: words, v: v, set: []string{}, leave: way.CloseIdleConnections,
		browser: http.Client{
			Jar: jar{kept}, Timeout: signInAsk, Transport: way,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// ask is errSilent when nothing answered, or an app that is not up yet.
func (g *guest) ask(ctx context.Context, q shelf.Request) (answered, error) {
	path, heads, body := q.Filled(g.words, g.given...)
	return g.sends(ctx, q, path, heads, body)
}

// sends is ask for a request whose words are filled in. q names it in an error.
func (g *guest) sends(ctx context.Context, q shelf.Request, path string, heads map[string]string, body string) (answered, error) {
	at := g.at.Scheme + "://" + g.at.Host
	r, err := http.NewRequestWithContext(ctx, q.Method, at+path, strings.NewReader(body))
	if err != nil {
		return answered{}, shelf.ErrShelf
	}
	if r.Host = g.at.Host; g.web.Host != "" {
		r.Host = g.web.Host
	} else if g.inner != "" {
		r.Host = g.inner
	}
	for _, from := range []map[string]string{spec.Browser(at, q.Method), g.v.heads(), heads, g.web.Forwarded(at, cmp.Or(g.v.client, spec.Unknown))} {
		for k, x := range from {
			r.Header.Set(k, x)
		}
	}
	res, err := g.browser.Do(r)
	if err != nil {
		return answered{}, fmt.Errorf("%s %s: %w", q.Method, q.Path, errSilent)
	}
	defer res.Body.Close()
	said, err := io.ReadAll(io.LimitReader(res.Body, maxPage))
	if err != nil || res.StatusCode != q.Status && loads(res.StatusCode) {
		return answered{}, fmt.Errorf("%s %s: %w", q.Method, q.Path, errSilent)
	}
	for _, line := range res.Header.Values("Set-Cookie") {
		g.set = append(g.set, withPath(line, r.URL.Path))
	}
	return answered{status: res.StatusCode, body: string(said), heads: res.Header}, nil
}

// loads is an answer for an app that has none itself yet.
func loads(status int) bool {
	return status == http.StatusBadGateway || status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout
}

// withPath says which part of the app a cookie is for where the app left that to the browser, which gets it elsewhere.
func withPath(line, asked string) string {
	for _, p := range strings.Split(line, ";")[1:] {
		if name, at, _ := strings.Cut(strings.TrimSpace(p), "="); strings.EqualFold(name, "Path") && strings.HasPrefix(at, "/") {
			return line
		}
	}
	at := asked[:strings.LastIndexByte(asked, '/')+1]
	if at = strings.TrimRight(at, "/"); at == "" {
		at = "/"
	}
	return line + "; Path=" + at
}
