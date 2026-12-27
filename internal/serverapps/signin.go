package serverapps

import (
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

var errRefused = errors.New("serverapps: the app refused the sign-in that Popcan made")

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
	from := w.m.shelfOf(ctx, w.app, kept.Tree)
	if from == nil || p.Admin == nil || p.Web == nil {
		return nil
	}
	steps := w.m.o.Shelf.Test(from.app.Name).SignIn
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
		err := w.m.enter(ctx, w.app, *p.Web, s.Address, st.Host, steps, words)
		if err == nil || errors.Is(err, errRefused) || !w.m.o.Now().Before(until) {
			return err
		}
		if err := w.m.wait(ctx, signInEvery); err != nil {
			return err
		}
	}
}

// enter goes through the steps as a new browser that the door let in.
func (m *Manager) enter(ctx context.Context, app string, web spec.Web, address, inner string, steps []shelf.Request, words map[string]string) error {
	outer, err := url.Parse(address)
	if err != nil || outer.Host == "" {
		outer = &url.URL{Scheme: "http", Host: "localhost"}
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return err
	}
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		c, err := m.o.Dial(ctx, app, web.Service, web.Port)
		if err == nil && web.TLS {
			c = tls.Client(c, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // a certificate of the app itself, over a socket
		}
		return c, err
	}
	way := &http.Transport{DialContext: dial, DialTLSContext: dial}
	defer way.CloseIdleConnections()
	browser := http.Client{
		Jar: jar, Timeout: signInAsk, Transport: way,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	for _, q := range steps {
		path, heads, body := q.Filled(words)
		r, err := http.NewRequestWithContext(ctx, q.Method, outer.Scheme+"://"+outer.Host+path, strings.NewReader(body))
		if err != nil {
			return shelf.ErrShelf
		}
		if r.Host = outer.Host; web.Host != "" {
			r.Host = web.Host
		} else if inner != "" {
			r.Host = inner
		}
		at := outer.Scheme + "://" + outer.Host
		for _, from := range []map[string]string{spec.Browser(at, q.Method), heads, web.Forwarded(at, spec.Unknown)} {
			for k, x := range from {
				r.Header.Set(k, x)
			}
		}
		status, said, err := ask(&browser, r)
		if err != nil {
			return fmt.Errorf("%s %s: no answer", q.Method, q.Path)
		}
		if err := q.Takes(status, said, words); err != nil {
			if q.Holds("password") && (status == http.StatusBadRequest || status == http.StatusUnauthorized || status == http.StatusForbidden) {
				return errors.Join(errRefused, err)
			}
			return err
		}
	}
	return nil
}

func ask(browser *http.Client, r *http.Request) (int, string, error) {
	res, err := browser.Do(r)
	if err != nil {
		return 0, "", err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxPage))
	return res.StatusCode, string(b), err
}
