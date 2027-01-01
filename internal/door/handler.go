package door

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/visitorpage"
)

const (
	// MaxPerApp is how many requests and open connections one app has at a time.
	MaxPerApp = 240
	recheck   = 30 * time.Second
	idle      = 5 * time.Minute
)

type Options struct {
	Q     *db.Queries
	Names Names
	// Ports is nil where no app has a port of its own.
	Ports  Ports
	Apps   Apps
	Rights Rights
	// Keys is nil where no device has one.
	Keys   Keys
	Dialer Dialer
	// SignIns is nil where nobody is signed in to an app.
	SignIns SignIns
	// OneSignIn answers the apps that ask who somebody is. It is nil where none does.
	OneSignIn oidc.Service
	// Places says where an app signs people in. It is nil where none does.
	Places oidc.Apps
	// Seen hears where the owner opened an app, only from a valid session of theirs.
	Seen func(ctx context.Context, app, address string)
	// Panel is the address of the panel, or nothing.
	Panel func(ctx context.Context) string
	// PanelPort is the port the panel has beside those of the apps, or 0.
	PanelPort func(ctx context.Context) int
	On        func(ctx context.Context) bool
	Now       func() time.Time
	Log       *slog.Logger
}

// Door is the whole port: it knows no route and no cookie of the panel.
type Door struct {
	o     Options
	codes codes
	own   ownCookies
	proxy *httputil.ReverseProxy
	tries tries

	recheck, idle time.Duration
	most          int

	mu   sync.Mutex
	key  string
	busy map[string]int
	// again is closed when what lets connections in may have changed.
	again chan struct{}
}

var _ Service = (*Door)(nil)

func New(o Options) *Door {
	d := &Door{o: o, recheck: recheck, idle: idle, most: MaxPerApp, busy: map[string]int{}, again: make(chan struct{})}
	d.proxy = d.newProxy()
	return d
}

// Works says whether somebody with the right to an app gets to its page now.
func (d *Door) Works(ctx context.Context, app string) bool {
	p, err := d.o.Apps.Page(ctx, app)
	return err == nil && p.State == Open && !p.Young
}

// Recheck asks at once whether what is open may go on, not only at the next turn.
func (d *Door) Recheck() {
	d.mu.Lock()
	defer d.mu.Unlock()
	close(d.again)
	d.again = make(chan struct{})
}

func (d *Door) nextRecheck() <-chan struct{} {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.again
}

// Named says whether a host name is one of an app.
func (d *Door) Named(ctx context.Context, host string) bool {
	_, ok := d.o.Names.App(ctx, host)
	return ok
}

// AddressOf is where the page with this key opens.
func (d *Door) AddressOf(ctx context.Context, key string) (string, bool) {
	return d.o.Names.Address(ctx, key)
}

// gate is one request on its way in.
type gate struct {
	page    Page
	address string
	secure  bool
	visitor Visitor
	// anyone came through without a sign-in, because the app or the path wants it so.
	anyone bool
	home   bool
	// try is the sign-in to the app that this request seems to be.
	try    *try
	path   *url.URL
	client netip.Addr
	// host is that of the request at a port of the app's own, where cookies have tags. shown: the browser opens a page.
	host  string
	tags  tags
	shown bool
	// panel is the address of the panel for this visitor. apart: a browser takes the two for different sites, and the page may
	// be in a frame there. inside: this browser gets cookies made for that frame, the only ones it keeps in it.
	panel  string
	apart  bool
	inside bool
}

func say(w http.ResponseWriter, status int, title, text, button string) {
	visitorSay(w, status, title, text, button, "")
}

func visitorSay(w http.ResponseWriter, status int, title, text, button, href string) {
	visitorpage.Say(w, status, title, text, button, href)
}

func signedOut(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrSignedOut
	}
	return err
}

func (d *Door) refuse(w http.ResponseWriter, r *http.Request, g gate, err error) {
	switch {
	case errors.Is(err, ErrSignedOut):
		d.ask(w, r, g)
	case errors.Is(err, ErrClosed):
		say(w, http.StatusForbidden, "This app is not open to you", "Ask the owner of this server to open "+g.page.Title+" for you.", "Try again")
	case errors.Is(err, ErrNoApp):
		nobody(w)
	default:
		d.o.Log.Warn("a visitor of an app could not be checked", "app", g.page.App, "error", err)
		w.Header().Set("Retry-After", "10")
		say(w, http.StatusServiceUnavailable, "Not available right now", "Please try again in a moment.", "Try again")
	}
}

func nobody(w http.ResponseWriter) {
	say(w, http.StatusMisdirectedRequest, "There is no app here", "Check the address. The app may have another name now, or it was removed.", "")
}

func closed(w http.ResponseWriter, p Page) {
	title, text, after := p.Title+" does not work right now", "It started but does not answer as it should. The owner sees why in the panel.", "30"
	switch p.State {
	case Starting:
		title, text, after = p.Title+" is starting", "This can take a few minutes the first time.", "5"
	case Updating:
		title, text, after = p.Title+" is being updated", "It is closed meanwhile, so that nothing you write gets lost.", "15"
	case Moving:
		title, text, after = p.Title+" is moving to another server", "It is closed meanwhile, so that nothing you write gets lost.", "15"
	case Stopped:
		title, text, after = p.Title+" is stopped", "The owner can start it again in the panel.", "60"
	case Away:
		title, text, after = p.Title+" cannot be reached", "The machine it runs on does not answer. It may be off or without a connection.", "30"
	case Open, Failing:
	}
	w.Header().Set("Retry-After", after)
	say(w, http.StatusServiceUnavailable, title, text, "Try again")
}

func (d *Door) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !d.o.On(ctx) {
		nobody(w)
		return
	}
	key, ok := d.o.Names.App(ctx, api.HostName(r.Host))
	if !ok {
		nobody(w)
		return
	}
	at, ok := d.o.Names.Address(ctx, key)
	if !ok {
		nobody(w)
		return
	}
	g := gate{page: unread(key), address: at, secure: strings.HasPrefix(at, "https://"), path: r.URL, client: api.AddressOf(r), home: fromHome(r, strings.HasPrefix(at, "https://"))}
	d.letIn(w, r, g)
}

// unread is a page of which only the key is known yet.
func unread(key string) Page {
	app, service, _ := spec.PageOf(key)
	return Page{App: app, Service: service, Title: app}
}

func (d *Door) letIn(w http.ResponseWriter, r *http.Request, g gate) {
	ctx, app := r.Context(), g.page.App
	p, err := d.o.Apps.Page(ctx, g.page.Key())
	if err != nil {
		d.refuse(w, r, g, err)
		return
	}
	g.page = p
	g.panel = d.panelFor(ctx, g)
	g.apart = p.Frame && g.panel != "" && !SameSite(g.panel, g.address) && (g.secure || atLocalhost(g.address))
	g.inside = g.apart && (g.secure || d.cameInFrame(r, g))
	own := w
	if p.Frame {
		own = framed{w, g.parents(g.panel), r.Header.Get("Sec-Fetch-Dest") == "iframe"}
	}
	if r.Method == http.MethodConnect || r.Method == http.MethodTrace || !strings.HasPrefix(r.URL.Path, "/") {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.URL.Path == inPath {
		d.enter(w, r, g)
		return
	}
	if d.o.OneSignIn != nil && p.Service == "" && r.URL.Path == askPath {
		d.asked(own, r, g)
		return
	}
	if d.o.OneSignIn != nil && r.URL.Path == outPath {
		d.left(own, r, g)
		return
	}
	if r.URL.Path == enterPath {
		d.opened(own, r, g)
		return
	}
	if (g.host != "" || g.apart) && r.URL.Path == scriptPath {
		sendScript(w)
		return
	}
	if r.URL.Path == ownPath || strings.HasPrefix(r.URL.Path, ownPath+"/") {
		http.NotFound(w, r)
		return
	}
	g.anyone = g.unsigned(p.Web)
	again := d.nextRecheck()
	keyed, answered := d.byKey(w, r, &g)
	if answered {
		return
	}
	if !g.anyone && !keyed {
		if g.visitor, err = d.visitor(r, g); err == nil {
			err = d.o.Rights.May(ctx, g.visitor, app)
		}
		if (err == nil || errors.Is(err, ErrSignedOut)) && d.elsewhere(own, r, g, err == nil) {
			return
		}
		if err != nil {
			d.refuse(own, r, g, err)
			return
		}
		d.seen(r, g)
	}
	if !keyed && !g.ownPage(r) {
		http.Error(w, "this app takes changes only from its own pages", http.StatusForbidden)
		return
	}
	if p.State != Open {
		closed(own, p)
		return
	}
	if g.apart && foreignPart(r.Header) {
		http.Error(w, "this app answers only its own pages", http.StatusForbidden)
		return
	}
	g.shown = (g.host != "" || g.inside) && opensPage(r.Header)
	if g.host != "" {
		if g.tags, err = d.tagsOf(ctx, p.Key(), d.whose(r, g)); err != nil {
			d.refuse(w, r, g, err)
			return
		}
	}
	if g.anyone && !d.mayTry(own, r, &g) {
		return
	}
	if !d.take(app) {
		w.Header().Set("Retry-After", "10")
		d.untried(g)
		say(w, http.StatusServiceUnavailable, "A moment, please", p.Title+" has too many open connections.", "Try again")
		return
	}
	defer d.give(app)
	d.pass(w, r, g, again)
}

// unsigned says whether nobody has to sign in here. From outside that needs the owner's yes to "outside" too.
func (g gate) unsigned(web spec.Web) bool {
	return (web.SignIn == spec.SignInApp || openPath(web.Open, g.path)) && (web.Outside || g.home)
}

// openPath takes no path that an app may read in another way than it stands here.
func openPath(open []string, u *url.URL) bool {
	p := u.Path
	if strings.ContainsAny(p, `\%;?#`) || strings.Contains(p, "//") || strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") ||
		strings.ContainsFunc(p, func(c rune) bool { return c < 0x20 || c == 0x7f }) {
		return false
	}
	for part := range strings.SplitSeq(p, "/") {
		if part == "." || part == ".." {
			return false
		}
	}
	return slices.ContainsFunc(open, func(o string) bool { return p == o || strings.HasSuffix(o, "/") && strings.HasPrefix(p, o) })
}

// fromHome takes an address of a private network. The port speaks no TLS, so an https address has a proxy in front, and
// one that does not name its visitors, or that nobody trusts, may bring anybody.
func fromHome(r *http.Request, secure bool) bool {
	a, p := api.AddressOf(r), api.ProxyOf(r)
	told := p.Trusted && p.Named
	direct := !secure && !p.Named && r.Header.Get("X-Forwarded-Proto") == "" && r.Header.Get("Forwarded") == "" && r.Header.Get("Via") == ""
	return a.IsValid() && (told || direct) && HomeAddress(a)
}

// ownPage keeps pages of other addresses, also of a neighbour app, from changing anything in this one with the visitor's
// cookies. A browser that hides the origin still says that the page is of the same one.
func (g gate) ownPage(r *http.Request) bool {
	safe := r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions
	if safe && len(r.Header.Values("Upgrade")) == 0 || g.anyone && openPath(g.page.Web.Open, g.path) {
		return true
	}
	switch from := r.Header.Values("Origin"); {
	case len(from) == 1 && from[0] == g.address:
		return true
	case len(from) == 0 && g.anyone && r.Header.Get("Sec-Fetch-Site") == "":
		return true
	case len(from) == 0 || len(from) == 1 && from[0] == "null":
		return r.Header.Get("Sec-Fetch-Site") == "same-origin"
	}
	return false
}

// foreignPart is a picture, script or frame that a page of another site asks for. Lax cookies stay away from those, and those of
// a frame do so only in browsers that keep them apart.
func foreignPart(h http.Header) bool {
	return h.Get("Sec-Fetch-Site") == "cross-site" && h.Get("Sec-Fetch-Mode") != "navigate"
}

func (d *Door) take(app string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.busy[app] >= d.most {
		return false
	}
	d.busy[app]++
	return true
}

func (d *Door) give(app string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.busy[app]--; d.busy[app] <= 0 {
		delete(d.busy, app)
	}
}

// still asks everything again that let a connection in.
func (d *Door) still(ctx context.Context, g gate) bool {
	p, err := d.o.Apps.Page(ctx, g.page.Key())
	if err != nil || p.State != Open || !d.o.On(ctx) {
		return false
	}
	if g.anyone {
		return g.unsigned(p.Web)
	}
	if g.visitor.Key != "" {
		return d.o.Keys.StillOpen(ctx, g.page.App, g.visitor.Key) == nil
	}
	return d.o.Rights.May(ctx, g.visitor, g.page.App) == nil
}

func (d *Door) pass(w http.ResponseWriter, r *http.Request, g gate, again <-chan struct{}) {
	ctx, cut := context.WithCancel(r.Context())
	defer cut()
	go func() {
		t := time.NewTicker(d.recheck)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-again:
				again = d.nextRecheck()
			case <-t.C:
			}
			if !d.still(ctx, g) {
				cut()
				return
			}
		}
	}()
	d.proxy.ServeHTTP(final{w}, r.WithContext(context.WithValue(ctx, gateKey{}, g)))
}
