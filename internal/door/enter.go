package door

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/visitorpage"
)

const (
	doorCookie  = "popcan_door"
	nonceCookie = "popcan_nonce"

	ownPath = "/.popcan"
	inPath  = ownPath + "/in"

	// SessionLife is how long a browser stays let in, unless the session of the panel ends before.
	SessionLife = 30 * 24 * time.Hour
	codeLife    = 30 * time.Second
	nonceLife   = 15 * time.Minute
	usedEvery   = time.Hour
	maxCodes    = 8
	maxBack     = 2048
	// maxSame is how many cookies of one name are looked at: a neighbour at another port can add some.
	maxSame = 8
	// MaxSessions is how many browsers and apps one session of the panel is let in at. The one used longest ago goes.
	MaxSessions = 100
)

type ticket struct {
	visitor Visitor
	page    string
	nonce   string
	// self: whoever opens it signs in to the app themselves.
	self bool
	// once: the owner said yes to being signed in this time.
	once  bool
	until time.Time
}

// codes are in memory only. A session has a few at a time, so nobody can fill it.
type codes struct {
	mu   sync.Mutex
	open map[string]ticket
}

func (c *codes) put(t ticket, now time.Time) string {
	code := rand.Text()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.open == nil {
		c.open = map[string]ticket{}
	}
	mine, first := 0, ""
	for k, o := range c.open {
		switch {
		case !now.Before(o.until):
			delete(c.open, k)
		case o.visitor == t.visitor:
			mine++
			if first == "" || o.until.Before(c.open[first].until) {
				first = k
			}
		}
	}
	if mine >= maxCodes {
		delete(c.open, first)
	}
	c.open[auth.HashToken(code)] = t
	return code
}

// take spends the code whoever brings it.
func (c *codes) take(code, page string, nonces []string, now time.Time) (ticket, bool) {
	key := auth.HashToken(code)
	c.mu.Lock()
	t, ok := c.open[key]
	delete(c.open, key)
	c.mu.Unlock()
	return t, ok && now.Before(t.until) && t.page == page && slices.Contains(nonces, t.nonce)
}

func nonceHash(nonce string) string {
	h := sha256.Sum256([]byte(nonce))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

// opens answers the page with this key and its address, for somebody who may open the app.
func (d *Door) opens(ctx context.Context, v Visitor, key string) (Page, string, error) {
	app, _, ok := spec.PageOf(key)
	if !ok {
		return Page{}, "", ErrNoApp
	}
	if err := d.o.Rights.May(ctx, v, app); err != nil {
		return Page{}, "", err
	}
	p, err := d.o.Apps.Page(ctx, key)
	if err != nil {
		return Page{}, "", err
	}
	at, ok := d.o.Names.Address(ctx, p.Key())
	if !ok {
		return Page{}, "", ErrNoAddress
	}
	return p, at, nil
}

func (d *Door) Enter(ctx context.Context, v Visitor, key, nonce string) (string, error) {
	p, at, err := d.opens(ctx, v, key)
	if err != nil {
		return "", err
	}
	now := d.o.Now()
	return at + inPath + "?c=" + d.codes.put(ticket{visitor: v, page: p.Key(), nonce: nonce, until: now.Add(codeLife)}, now), nil
}

func cookie(name, value string, secure bool, life time.Duration) *http.Cookie {
	return &http.Cookie{Name: api.CookieName(name, secure), Value: value, Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode, MaxAge: int(life.Seconds())}
}

// own is the name of a cookie of the door. At a port it is one app's alone, since all ports of a host share their cookies. The
// pages of an app share who is let in, and each has its own way back.
func (g gate) own(name string) string {
	if g.host == "" {
		return name
	}
	name += "_" + g.page.App
	if g.page.Service != "" && strings.HasPrefix(name, nonceCookie) {
		name += "." + g.page.Service
	}
	return name
}

// opening is where the panel opens this page.
func (g gate) opening(panel string) string {
	return panel + serverapps.OpenPath(g.page.App, g.page.Service)
}

func (g gate) values(r *http.Request, name string) []string {
	var out []string
	for _, c := range r.CookiesNamed(api.CookieName(g.own(name), g.secure)) {
		if len(out) < maxSame && c.Value != "" {
			out = append(out, c.Value)
		}
	}
	return out
}

// panelFor is the panel under the host the visitor came to where apps have ports, since the session is kept there.
func (d *Door) panelFor(ctx context.Context, g gate) string {
	if g.host == "" {
		return strings.TrimSuffix(d.o.Panel(ctx), "/")
	}
	if port := d.o.PanelPort(ctx); port > 0 {
		return portAddress(g.host, port)
	}
	return ""
}

func navigates(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	mode := r.Header.Get("Sec-Fetch-Mode")
	return mode == "navigate" || mode == "" && strings.Contains(r.Header.Get("Accept"), "text/html")
}

// ask sends the browser to the panel. The nonce stays in this browser and only its hash goes along, so the way back
// opens nothing in another one. A second tab keeps the nonce of the first.
func (d *Door) ask(w http.ResponseWriter, r *http.Request, g gate) {
	if !navigates(r) {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "sign in first", http.StatusUnauthorized)
		return
	}
	panel := d.panelFor(r.Context(), g)
	if panel == "" {
		say(w, http.StatusUnauthorized, "Not signed in", "The panel has no address yet, so nobody can sign in here. The owner can set one in Settings, Address.", "Try again")
		return
	}
	if f, ok := w.(framed); ok && f.inside {
		visitorpage.Apart(w, http.StatusUnauthorized, "Open "+g.page.Title+" once more", "This browser has no session of it here. Open the page again, or use a tab of its own if this comes back.", "Open in a new tab", g.opening(panel))
		return
	}
	nonce := ""
	if had := g.values(r, nonceCookie); len(had) > 0 {
		nonce, _, _ = strings.Cut(had[0], ".")
	}
	if len(nonce) < 26 || len(nonce) > 64 {
		nonce = rand.Text()
	}
	back := r.URL.RequestURI()
	if len(back) > maxBack {
		back = "/"
	}
	g.setOwn(w, nonceCookie, nonce+"."+base64.RawURLEncoding.EncodeToString([]byte(back)), nonceLife)
	to, mark := g.opening(panel), "?"
	if strings.Contains(to, mark) {
		mark = "&"
	}
	send(w, to+mark+"n="+nonceHash(nonce))
}

func send(w http.ResponseWriter, to string) {
	h := w.Header()
	h.Set("Location", to)
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(http.StatusSeeOther)
}

func (d *Door) enter(w http.ResponseWriter, r *http.Request, g gate) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	ctx, app, now := r.Context(), g.page.App, d.o.Now()
	backs, nonces := map[string]string{}, []string{}
	for _, had := range g.values(r, nonceCookie) {
		nonce, back, _ := strings.Cut(had, ".")
		nonces = append(nonces, nonceHash(nonce))
		backs[nonceHash(nonce)] = back
	}
	t, ok := d.codes.take(r.URL.Query().Get("c"), g.page.Key(), nonces, now)
	v := t.visitor
	g.setOwn(w, nonceCookie, "", -time.Second)
	if !ok {
		visitorSay(w, http.StatusForbidden, "This link has ended", "It works once, for a short time, and only in the browser that asked for it.", "Open the app", "/")
		return
	}
	if err := d.o.Rights.May(ctx, v, app); err != nil {
		d.refuse(w, r, g, err)
		return
	}
	g.visitor = v
	if had, unknown := d.visitor(r, g); g.host == "" && (unknown != nil || whoIs(had) != whoIs(v)) {
		d.forget(w, r, g)
		if g.secure {
			w.Header().Set("Clear-Site-Data", `"storage"`)
		}
	}
	if err := d.begin(ctx, w, g); err != nil {
		d.refuse(w, r, g, err)
		return
	}
	to, err := base64.RawURLEncoding.DecodeString(backs[t.nonce])
	if err != nil || !strings.HasPrefix(string(to), "/") {
		to = []byte("/")
	}
	w.Header().Set("Cache-Control", "no-store")
	enterPage(w, g.panel, g, whoIs(v), nil, g.address+string(to))
}

// visitor is who the cookie of this app belongs to.
func (d *Door) visitor(r *http.Request, g gate) (Visitor, error) {
	for _, token := range g.values(r, doorCookie) {
		if v, err := d.visitorOf(r, g, token); !errors.Is(err, ErrSignedOut) {
			return v, err
		}
	}
	return Visitor{}, ErrSignedOut
}

func (d *Door) visitorOf(r *http.Request, g gate, token string) (Visitor, error) {
	ctx, now := r.Context(), d.o.Now()
	row, err := d.o.Q.DoorSessionGet(ctx, db.DoorSessionGetParams{Hash: auth.HashToken(token), App: g.page.App, Since: now.Add(-SessionLife).Unix()})
	if err != nil {
		return Visitor{}, signedOut(err)
	}
	if now.Unix()-row.UsedAt >= int64(usedEvery.Seconds()) {
		_, _ = d.o.Q.DoorSessionUsed(ctx, db.DoorSessionUsedParams{Now: now.Unix(), Hash: row.Hash})
	}
	if row.OwnerSession.Valid {
		return Visitor{Session: row.OwnerSession.String}, nil
	}
	s, err := d.o.Q.PersonSessionGet(ctx, db.PersonSessionGetParams{TokenHash: row.MemberSession.String, Now: now.Unix()})
	if err != nil {
		return Visitor{}, signedOut(err)
	}
	return Visitor{Session: s.TokenHash, Person: s.Person}, nil
}
