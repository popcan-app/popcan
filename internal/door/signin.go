package door

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/visitorpage"
)

const (
	enterPath = ownPath + "/enter"
	maxEnter  = 8 << 10
	// apartQuery is where the entry page leads in a frame whose storage the browser keeps shut.
	apartQuery = "apart"
	// keptQuery holds the path of the app the entry page of a frame leads to, once it is known that the browser keeps cookies.
	keptQuery = "kept"
	// othersQuery goes along when somebody else was here before, as the storage of the browser tells.
	othersQuery = "others"
	// frameMark begins the token of a browser that came in through a frame at localhost.
	frameMark = "frame-"
	// fromPanel stands where a code of door-enter has the hash of a nonce, so that neither can be used as the other.
	fromPanel = "opened from the panel"
)

// SignIns makes a session of an app for one person. serverapps.ErrNoSignIn: they sign in themselves.
type SignIns interface {
	Enter(ctx context.Context, app string, v serverapps.Visit) (serverapps.Entry, error)
}

// Opening is a form that the panel sends to the app's address, which lets this browser in and signs the visitor in to the app.
type Opening struct {
	Action string
	Ticket string
	Frame  bool
}

func (d *Door) Open(ctx context.Context, v Visitor, key string, self, once bool) (Opening, error) {
	p, at, err := d.opens(ctx, v, key)
	if err != nil {
		return Opening{}, err
	}
	now := d.o.Now()
	return Opening{Action: at + enterPath, Frame: p.Frame && d.fitsFrame(ctx, p, at), Ticket: d.codes.put(ticket{visitor: v, page: p.Key(), nonce: fromPanel, self: self, once: once, until: now.Add(codeLife)}, now)}, nil
}

// fitsFrame says whether the page that asks can show this one in a frame: it is the panel the door knows, and there are cookies a
// browser keeps there. At localhost not every browser does, which only the answer to the entry page tells.
func (d *Door) fitsFrame(ctx context.Context, p Page, at string) bool {
	g := gate{page: p, address: at}
	if host := api.NameOf(at); d.o.PanelPort != nil {
		if _, named := d.o.Names.App(ctx, host); !named {
			g.host = host
		}
	}
	panel := d.panelFor(ctx, g)
	if asks := api.RequestFrom(ctx).Page; panel == "" || asks != "" && asks != panel {
		return false
	}
	return SameSite(panel, at) || strings.HasPrefix(at, "https://") || atLocalhost(at) && !strings.HasPrefix(panel, "https://")
}

func atLocalhost(address string) bool {
	name := api.NameOf(address)
	return name == "localhost" || strings.HasSuffix(name, ".localhost")
}

// cameInFrame goes by the session of the door, and without one by what the browser says it opens. Over http a tab gets plain
// cookies, since Safari keeps no others there, and so do frames of the app in that tab.
func (d *Door) cameInFrame(r *http.Request, g gate) bool {
	for _, token := range g.values(r, doorCookie) {
		if _, err := d.visitorOf(r, g, token); err == nil {
			return strings.HasPrefix(token, frameMark)
		}
	}
	return r.Header.Get("Sec-Fetch-Dest") == "iframe" && r.Header.Get("Sec-Fetch-Site") != "same-origin"
}

func needsTab(w http.ResponseWriter, g gate) {
	visitorpage.Apart(w, http.StatusOK, g.page.Title+" needs a tab of its own", "This browser lets the page keep nothing while it is inside another one.", "Open in a new tab", g.opening(g.panel))
}

// opened takes the form of the panel. A browser names the page a form comes from, and only the panel's own counts: with a link
// or a form of somebody else nobody is signed in, to whichever account.
func (d *Door) opened(w http.ResponseWriter, r *http.Request, g gate) {
	ctx := r.Context()
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		if r.URL.RawQuery == apartQuery && g.panel != "" {
			needsTab(w, g)
			return
		}
		if to := r.URL.Query(); to.Has(keptQuery) {
			switch v, err := d.visitor(r, g); {
			case err == nil:
				if site := r.Header.Get("Sec-Fetch-Site"); to.Has(othersQuery) && g.host == "" && (site == "" || site == "same-origin") {
					g.visitor = v
					d.forgetOthers(w, r, g)
				}
				send(w, g.address+startOf(strings.TrimPrefix(to.Get(keptQuery), g.address), g.page.Web.Path))
			case errors.Is(err, ErrSignedOut) && g.panel != "" && r.Header.Get("Sec-Fetch-Dest") != "document":
				needsTab(w, g)
			default:
				d.refuse(w, r, g, err)
			}
			return
		}
		send(w, g.address+"/")
		return
	}
	from, panel := r.Header.Values("Origin"), g.panel
	if panel == "" || len(from) != 1 || from[0] != panel {
		visitorSay(w, http.StatusForbidden, "Open it from the panel", "Only the panel of this server can sign you in here.", "Open the app", "/")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxEnter)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "this form cannot be read", http.StatusBadRequest)
		return
	}
	t, ok := d.codes.take(r.PostForm.Get("ticket"), g.page.Key(), []string{fromPanel}, d.o.Now())
	if !ok {
		visitorSay(w, http.StatusForbidden, "This has ended", "Open the app once more from the panel.", "Open the app", "/")
		return
	}
	g.visitor = t.visitor
	if err := d.o.Rights.May(ctx, g.visitor, g.page.App); err != nil {
		d.refuse(w, r, g, err)
		return
	}
	if g.page.State != Open {
		closed(w, g.page)
		return
	}
	had, unknown := d.visitor(r, g)
	if unknown != nil || had != g.visitor {
		if err := d.begin(ctx, w, g); err != nil {
			d.refuse(w, r, g, err)
			return
		}
	}
	if g.host == "" && (unknown != nil || whoIs(had) != whoIs(g.visitor)) {
		d.forget(w, r, g)
	}
	entry := serverapps.Entry{}
	if !t.self && g.page.Service == "" {
		entry = d.signIn(ctx, r, &g, t.once)
	}
	d.giveCookies(ctx, g, w.Header(), entry.Cookies, "/")
	enterPage(w, panel, g, whoIs(g.visitor), entry.Store, startOf(r.PostForm.Get("to"), g.page.Web.Path))
}

// forget ends what the browser has of the app from somebody else, or from nobody knows whom. At home each person's cookies
// have a tag of their own.
func (d *Door) forget(w http.ResponseWriter, r *http.Request, g gate) {
	for name := range cookiesOf(r.Header.Values("Cookie")) {
		if !ofPopcan(name) {
			g.end(w, name, "/")
		}
	}
	deeper, err := d.o.Q.DoorPaths(r.Context(), g.page.App)
	if err != nil {
		d.o.Log.Warn("the cookies of an app are not known", "app", g.page.App, "error", err)
	}
	for _, c := range deeper {
		g.end(w, c.Name, c.Path)
	}
	r.Header.Del("Cookie")
}

func (g gate) end(w http.ResponseWriter, name, path string) {
	line := name + "=; Path=" + path + "; Max-Age=0"
	if g.secure {
		line += "; Secure"
	}
	if g.inside {
		line = apart(line)
	}
	w.Header().Add("Set-Cookie", line)
}

// forgetOthers is forget for what a browser kept back at the way in, since a form or a link of another site led there. What this
// visitor got of the app stays.
func (d *Door) forgetOthers(w http.ResponseWriter, r *http.Request, g gate) {
	for name, value := range cookiesOf(r.Header.Values("Cookie")) {
		if !ofPopcan(name) && !d.own.gave(browserOf(g), name, value) {
			g.end(w, name, "/")
		}
	}
}

func (d *Door) signIn(ctx context.Context, r *http.Request, g *gate, once bool) serverapps.Entry {
	if d.o.SignIns == nil {
		return serverapps.Entry{}
	}
	cookie := ""
	if g.host != "" {
		tags, err := d.tagsOf(ctx, g.page.App, whoIs(g.visitor))
		if err != nil {
			d.o.Log.Warn("the cookies of an app cannot be told apart", "app", g.page.App, "error", err)
			return serverapps.Entry{}
		}
		g.tags = tags
		cookie = d.passTagged(ctx, *g, r.Header.Values("Cookie"))
	} else {
		cookie = d.own.pass(browserOf(*g), r.Header.Values("Cookie"))
	}
	v := serverapps.Visit{Person: g.visitor.Person, Session: g.visitor.Session, Once: once, Agent: r.UserAgent(), Cookie: cookie, Address: g.address}
	if g.client.IsValid() {
		v.Client = g.client.String()
	}
	entry, err := d.o.SignIns.Enter(ctx, g.page.App, v)
	if err != nil {
		if !errors.Is(err, serverapps.ErrNoSignIn) {
			d.o.Log.Warn("nobody was signed in to a server app", "app", g.page.App, "error", err)
		}
		return serverapps.Entry{}
	}
	return entry
}

// startOf takes a path of the app and nothing that leads elsewhere.
func startOf(to, otherwise string) string {
	if len(to) > maxBack || !strings.HasPrefix(to, "/") || strings.HasPrefix(to, "//") || strings.ContainsAny(to, "\\\r\n\t") {
		to = otherwise
	}
	if !strings.HasPrefix(to, "/") {
		to = "/"
	}
	return to
}

// begin gives the browser a session of the door.
func (d *Door) begin(ctx context.Context, w http.ResponseWriter, g gate) error {
	token, now := rand.Text(), d.o.Now()
	if g.inside {
		token = frameMark + token
	}
	row := db.DoorSessionCreateParams{Hash: auth.HashToken(token), App: g.page.App, Now: now.Unix()}
	of := sql.NullString{String: g.visitor.Session, Valid: true}
	if g.visitor.Person == "" {
		row.OwnerSession = of
	} else {
		row.MemberSession = of
	}
	_, _ = d.o.Q.DoorSessionsPrune(ctx, now.Add(-SessionLife).Unix())
	if err := d.o.Q.DoorSessionCreate(ctx, row); err != nil {
		return err
	}
	if _, err := d.o.Q.DoorSessionsKeep(ctx, db.DoorSessionsKeepParams{Session: of, Most: MaxSessions}); err != nil {
		return err
	}
	g.setOwn(w, doorCookie, token, SessionLife)
	return nil
}

// enterScript empties what another person left in the storage of this address before it stores anything.
const enterScript = `(() => {
  const own = document.currentScript, give = JSON.parse(own.dataset.give), who = "popcan.who"
  const step = "` + enterPath + "?" + keptQuery + `=" + encodeURIComponent(give.to)
  let to = self === top ? give.to : step
  try {
    if (localStorage.getItem(who) !== give.who) {
      to = step + "&` + othersQuery + `"
      localStorage.clear()
      sessionStorage.clear()
      localStorage.setItem(who, give.who)
    }
    for (const [name, value] of Object.entries(give.store)) localStorage.setItem(name, value)
  } catch {
    if (self !== top) to = "` + enterPath + "?" + apartQuery + `"
  }
  location.replace(to)
})()`

var enterSum = func() string {
	s := sha256.Sum256([]byte(enterScript))
	return base64.StdEncoding.EncodeToString(s[:])
}()

func enterPage(w http.ResponseWriter, panel string, g gate, who string, store map[string]string, to string) {
	if store == nil {
		store = map[string]string{}
	}
	give, err := json.Marshal(map[string]any{"who": auth.HashToken(g.page.Key() + "\n" + who)[:16], "store": store, "to": to})
	if err != nil {
		http.Error(w, "this app cannot be opened now", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'sha256-"+enterSum+"'; base-uri 'none'; form-action 'none'; frame-ancestors "+g.parents(panel))
	_, _ = w.Write([]byte(`<!doctype html><html lang="en"><title>Opening</title><script data-give="` + html.EscapeString(string(give)) + `">` + enterScript + `</script></html>`))
}

// parents are the pages that may show this one in a frame: its own and, where the app works in one, the panel.
func (g gate) parents(panel string) string {
	if g.page.Frame && panel != "" {
		return "'self' " + panel
	}
	return "'self'"
}

// allowFrame takes away what an app says against frames. What the door says about them itself is one more policy, which an
// app that works in no frame gets too: many say nothing, and a neighbour could lay such a page under a click.
func allowFrame(h http.Header) {
	h.Del("X-Frame-Options")
	policies := h.Values("Content-Security-Policy")
	h.Del("Content-Security-Policy")
	for _, policy := range policies {
		for one := range strings.SplitSeq(policy, ",") {
			rules := []string{}
			for rule := range strings.SplitSeq(one, ";") {
				rule = strings.TrimSpace(rule)
				name, _, _ := strings.Cut(rule, " ")
				if rule != "" && !strings.EqualFold(name, "frame-ancestors") {
					rules = append(rules, rule)
				}
			}
			if len(rules) > 0 {
				h.Add("Content-Security-Policy", strings.Join(rules, "; "))
			}
		}
	}
}

// SameSite says whether a browser counts two addresses as one site, so that cookies pass in a frame.
func SameSite(a, b string) bool {
	site := func(address string) string {
		u, err := url.Parse(address)
		if err != nil || u.Host == "" {
			return ""
		}
		name := api.HostName(u.Host)
		if net.ParseIP(name) == nil {
			if s, err := publicsuffix.EffectiveTLDPlusOne(name); err == nil {
				name = s
			}
		}
		return u.Scheme + "://" + name
	}
	x := site(a)
	return x != "" && x == site(b)
}

// apart makes a cookie one for frames of another site: kept for this panel and this app together, and for nobody else.
func apart(line string) string {
	keep := []string{}
	for i, p := range strings.Split(line, ";") {
		p = strings.TrimSpace(p)
		key, _, _ := strings.Cut(p, "=")
		key = strings.ToLower(strings.TrimSpace(key))
		if i > 0 && (p == "" || key == "samesite" || key == "partitioned" || key == "secure") {
			continue
		}
		keep = append(keep, p)
	}
	return strings.Join(append(keep, "Secure", "SameSite=None", "Partitioned"), "; ")
}

func (g gate) setOwn(w http.ResponseWriter, name, value string, life time.Duration) {
	line := cookie(g.own(name), value, g.secure, life).String()
	if g.inside {
		line = apart(line)
	}
	w.Header().Add("Set-Cookie", line)
}

// framed lets the panel show one of the door's own pages where that of the app would be. inside: the browser says that it
// asks for a frame, which it does over https and at localhost only.
type framed struct {
	http.ResponseWriter
	parents string
	inside  bool
}

func (f framed) WriteHeader(status int) {
	h := f.Header()
	h.Del("X-Frame-Options")
	if policy := h.Get("Content-Security-Policy"); policy != "" {
		h.Set("Content-Security-Policy", strings.Replace(policy, "frame-ancestors 'none'", "frame-ancestors "+f.parents, 1))
	}
	f.ResponseWriter.WriteHeader(status)
}
