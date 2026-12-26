package door

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	doorCookie  = "popcan_door"
	nonceCookie = "popcan_nonce"

	ownPath = "/.popcan"
	inPath  = ownPath + "/in"
	// PanelPath is the page of the panel that asks door-enter: PanelPath + app + "?n=" + the hash of the nonce.
	PanelPath = "/open/"

	// SessionLife is how long a browser stays let in, unless the session of the panel ends before.
	SessionLife = 30 * 24 * time.Hour
	codeLife    = 30 * time.Second
	nonceLife   = 15 * time.Minute
	usedEvery   = time.Hour
	maxCodes    = 8
	maxBack     = 2048
	// MaxSessions is how many browsers and apps one session of the panel is let in at. The one used longest ago goes.
	MaxSessions = 100
)

type ticket struct {
	visitor Visitor
	app     string
	nonce   string
	until   time.Time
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
func (c *codes) take(code, app, nonce string, now time.Time) (Visitor, bool) {
	key := auth.HashToken(code)
	c.mu.Lock()
	t, ok := c.open[key]
	delete(c.open, key)
	c.mu.Unlock()
	return t.visitor, ok && now.Before(t.until) && t.app == app && t.nonce == nonce
}

func nonceHash(nonce string) string {
	h := sha256.Sum256([]byte(nonce))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

func (d *Door) Enter(ctx context.Context, v Visitor, app, nonce string) (string, error) {
	if err := d.o.Rights.May(ctx, v, app); err != nil {
		return "", err
	}
	if _, err := d.o.Apps.Page(ctx, app); err != nil {
		return "", err
	}
	at, ok := d.o.Names.Address(ctx, app)
	if !ok {
		return "", ErrNoAddress
	}
	now := d.o.Now()
	return at + inPath + "?c=" + d.codes.put(ticket{visitor: v, app: app, nonce: nonce, until: now.Add(codeLife)}, now), nil
}

func cookie(name, value string, secure bool, life time.Duration) *http.Cookie {
	return &http.Cookie{Name: api.CookieName(name, secure), Value: value, Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode, MaxAge: int(life.Seconds())}
}

func cookieValue(r *http.Request, name string, secure bool) string {
	c, err := r.Cookie(api.CookieName(name, secure))
	if err != nil {
		return ""
	}
	return c.Value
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
	panel := strings.TrimSuffix(d.o.Panel(r.Context()), "/")
	if panel == "" {
		say(w, http.StatusUnauthorized, "Not signed in", "The panel has no address yet, so nobody can sign in here. The owner can set one in Settings, Address.", "Try again")
		return
	}
	nonce, _, _ := strings.Cut(cookieValue(r, nonceCookie, g.secure), ".")
	if len(nonce) < 26 || len(nonce) > 64 {
		nonce = rand.Text()
	}
	back := r.URL.RequestURI()
	if len(back) > maxBack {
		back = "/"
	}
	http.SetCookie(w, cookie(nonceCookie, nonce+"."+base64.RawURLEncoding.EncodeToString([]byte(back)), g.secure, nonceLife))
	send(w, panel+PanelPath+url.PathEscape(g.page.App)+"?n="+nonceHash(nonce))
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
	nonce, back, _ := strings.Cut(cookieValue(r, nonceCookie, g.secure), ".")
	v, ok := d.codes.take(r.URL.Query().Get("c"), app, nonceHash(nonce), now)
	http.SetCookie(w, cookie(nonceCookie, "", g.secure, -time.Second))
	if !ok || nonce == "" {
		visitorSay(w, http.StatusForbidden, "This link has ended", "It works once, for a short time, and only in the browser that asked for it.", "Open the app", "/")
		return
	}
	if err := d.o.Rights.May(ctx, v, app); err != nil {
		d.refuse(w, r, g, err)
		return
	}
	token := rand.Text()
	row := db.DoorSessionCreateParams{Hash: auth.HashToken(token), App: app, Now: now.Unix()}
	of := sql.NullString{String: v.Session, Valid: true}
	if v.Person == "" {
		row.OwnerSession = of
	} else {
		row.MemberSession = of
	}
	_, _ = d.o.Q.DoorSessionsPrune(ctx, now.Add(-SessionLife).Unix())
	if err := d.o.Q.DoorSessionCreate(ctx, row); err != nil {
		d.refuse(w, r, g, err)
		return
	}
	if _, err := d.o.Q.DoorSessionsKeep(ctx, db.DoorSessionsKeepParams{Session: of, Most: MaxSessions}); err != nil {
		d.refuse(w, r, g, err)
		return
	}
	http.SetCookie(w, cookie(doorCookie, token, g.secure, SessionLife))
	to, err := base64.RawURLEncoding.DecodeString(back)
	if err != nil || !strings.HasPrefix(string(to), "/") {
		to = []byte("/")
	}
	send(w, g.address+string(to))
}

// visitor is who the cookie of this app belongs to.
func (d *Door) visitor(r *http.Request, g gate) (Visitor, error) {
	token := cookieValue(r, doorCookie, g.secure)
	if token == "" {
		return Visitor{}, ErrSignedOut
	}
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
