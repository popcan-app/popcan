package door

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
)

const (
	dialWait       = 10 * time.Second
	maxAnswerHeads = 256 << 10
)

type gateKey struct{}

func gateOf(r *http.Request) gate {
	g, _ := r.Context().Value(gateKey{}).(gate)
	return g
}

// final keeps an app's early answers (1xx) to itself: they would pass the rules for cookies.
type final struct{ http.ResponseWriter }

func (f final) WriteHeader(status int) {
	if status >= 200 || status == http.StatusSwitchingProtocols {
		f.ResponseWriter.WriteHeader(status)
	}
}

func (f final) Unwrap() http.ResponseWriter { return f.ResponseWriter }

func (d *Door) newProxy() *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite:        d.out,
		ModifyResponse: d.back,
		FlushInterval:  -1,
		ErrorLog:       log.New(io.Discard, "", 0),
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			g := gateOf(r)
			if r.Context().Err() == nil {
				d.untried(g)
			}
			p := g.page
			switch p.State = Failing; {
			case p.Young:
				p.State = Starting
			case errors.Is(err, ErrAway):
				p.State = Away
			}
			closed(w, p)
		},
		Transport: &http.Transport{
			DialContext:            d.dial,
			TLSClientConfig:        &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // the pipe leads to one container, whose certificate is its own
			DisableCompression:     true,
			MaxIdleConns:           256,
			MaxIdleConnsPerHost:    16,
			IdleConnTimeout:        time.Minute,
			MaxResponseHeaderBytes: maxAnswerHeads,
		},
	}
}

// What an app may take for the word of a proxy: who somebody is, where they are, what they ask for.
var (
	foreignHeads    = []string{"forwarded", "x-real-ip", "x-client-ip", "x-cluster-client-ip", "true-client-ip", "proxy", "te", "trailer"}
	foreignPrefixes = []string{"x-forwarded", "cf-", "remote-", "x-remote-", "x-auth-", "x-authentik-", "x-webauth-", "x-original-", "x-rewrite-", "x-ssl-", "ssl-client-", "tailscale-", "x-popcan-"}
)

// foreignHead reads _ and every other sign as -, as servers do that turn heads into variables.
func foreignHead(name string) bool {
	name = strings.Map(func(c rune) rune {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			return c
		}
		return '-'
	}, strings.ToLower(name))
	return slices.Contains(foreignHeads, name) || slices.ContainsFunc(foreignPrefixes, func(p string) bool { return strings.HasPrefix(name, p) })
}

// ordersToProxy make the owner's proxy in front of the door answer with something of its own, such as a file.
var ordersToProxy = []string{"X-Accel-Redirect", "X-Sendfile", "X-Lighttpd-Send-File", "X-Reproxy-Url", "X-Reproxy-File"}

func (d *Door) out(pr *httputil.ProxyRequest) {
	g, out := gateOf(pr.In), pr.Out
	web := g.page.Web
	scheme, host := "http", strings.TrimPrefix(strings.TrimPrefix(g.address, "https://"), "http://")
	if web.TLS {
		scheme = "https"
	}
	out.URL.Scheme, out.URL.Host = scheme, net.JoinHostPort(web.Service+"."+g.page.App, strconv.Itoa(web.Port))
	out.URL.RawQuery = pr.In.URL.RawQuery
	out.Host = host
	if inner := cmp.Or(web.Host, g.page.Inner); inner != "" {
		out.Host = inner
	}
	out.Trailer = nil
	for name := range out.Header {
		if foreignHead(name) {
			delete(out.Header, name)
		}
	}
	if out.Method != http.MethodGet || !strings.EqualFold(out.Header.Get("Upgrade"), "websocket") || out.ContentLength != 0 {
		out.Header.Del("Upgrade")
		out.Header.Del("Connection")
	}
	mine := ""
	if g.host == "" {
		mine = d.own.pass(browserOf(g), pr.In.Header.Values("Cookie"))
	} else {
		mine = d.passTagged(pr.In.Context(), g, pr.In.Header.Values("Cookie"))
	}
	if g.shown {
		packed := strings.Contains(strings.ToLower(out.Header.Get("Accept-Encoding")), "gzip")
		if out.Header.Del("Accept-Encoding"); packed {
			out.Header.Set("Accept-Encoding", "gzip")
		}
	}
	if mine != "" {
		out.Header.Set("Cookie", mine)
	} else {
		out.Header.Del("Cookie")
	}
	client := ""
	if g.client.IsValid() {
		client = g.client.String()
	}
	for k, x := range web.Forwarded(g.address, client) {
		out.Header.Set(k, x)
	}
}

func (d *Door) back(res *http.Response) error {
	g, h := gateOf(res.Request), res.Header
	d.tried(g, res)
	for _, name := range ordersToProxy {
		h.Del(name)
	}
	g.lead(h)
	h.Del("Clear-Site-Data")
	h.Del("Alt-Svc")
	keepPrivate(h)
	set := h.Values("Set-Cookie")
	h.Del("Set-Cookie")
	d.giveCookies(res.Request.Context(), g, h, set, res.Request.URL.EscapedPath())
	if g.page.Frame {
		allowFrame(h)
	}
	h.Add("Content-Security-Policy", "frame-ancestors "+g.parents(g.panel))
	if g.host != "" {
		sameOriginReferrer(h)
	}
	if g.host != "" || g.apart {
		withScript(res, g)
	}
	return nil
}

// lead puts the address of the page where a program sends the browser to the name it was asked by.
func (g gate) lead(h http.Header) {
	if g.page.Web.Host == "" {
		return
	}
	to, err := url.Parse(h.Get("Location"))
	if err != nil || to.Host == "" || to.Scheme != "" && to.Scheme != "http" && to.Scheme != "https" {
		return
	}
	own := url.URL{Host: g.page.Web.Host}
	if port := to.Port(); !strings.EqualFold(to.Hostname(), own.Hostname()) || port != "" && port != own.Port() && port != strconv.Itoa(g.page.Web.Port) {
		return
	}
	at, err := url.Parse(g.address)
	if err != nil {
		return
	}
	to.Scheme, to.Host, to.User = at.Scheme, at.Host, nil
	h.Set("Location", to.String())
}

func (d *Door) giveCookies(ctx context.Context, g gate, h http.Header, set []string, asked string) {
	if g.host != "" {
		d.setTagged(ctx, g, h, set)
		return
	}
	d.notePaths(ctx, g, set, asked)
	for _, line := range set {
		if name, value, line, ok := ofApp(line, g.secure); ok {
			d.own.note(browserOf(g), name, value)
			if g.inside {
				line = apart(line)
			}
			h.Add("Set-Cookie", line)
		}
	}
}

// sameOriginReferrer lets a browser name the page a form is on. Without a referrer it names no origin either, and over
// plain http nothing else tells the door that the page is the app's own.
func sameOriginReferrer(h http.Header) {
	all := strings.Split(strings.ToLower(strings.Join(h.Values("Referrer-Policy"), ",")), ",")
	if strings.TrimSpace(all[len(all)-1]) == "no-referrer" {
		h.Set("Referrer-Policy", "same-origin")
	}
}

// keepPrivate lets the visitor's browser alone keep an answer. Cloudflare and others would hand a picture or a script they
// kept to anybody who knows its address, without asking the door.
func keepPrivate(h http.Header) {
	rules := []string{"private"}
	for rule := range strings.SplitSeq(strings.Join(h.Values("Cache-Control"), ","), ",") {
		rule = strings.TrimSpace(rule)
		name, _, _ := strings.Cut(strings.ToLower(rule), "=")
		if name = strings.TrimSpace(name); name != "" && name != "private" && name != "public" && name != "s-maxage" {
			rules = append(rules, rule)
		}
	}
	h.Set("Cache-Control", strings.Join(rules, ", "))
	h.Del("Surrogate-Control")
	h.Set("CDN-Cache-Control", "no-store")
	h.Set("Cloudflare-CDN-Cache-Control", "no-store")
}

// browserOf is one browser at one page, or nothing when nobody signed in.
func browserOf(g gate) string {
	if g.anyone {
		return ""
	}
	return g.page.Key() + "\n" + auth.HashToken(g.visitor.Session+"\n"+g.visitor.Key)
}

func (d *Door) dial(ctx context.Context, _, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	n, err := strconv.Atoi(port)
	dot := strings.LastIndexByte(host, '.')
	if err != nil || dot < 0 {
		return nil, &url.Error{Op: "dial", URL: address, Err: net.InvalidAddrError("not of an app")}
	}
	ctx, done := context.WithTimeout(ctx, dialWait)
	defer done()
	c, err := d.o.Dialer.Dial(ctx, host[dot+1:], host[:dot], n)
	if err != nil {
		return nil, err
	}
	return &idleConn{Conn: c, idle: d.idle}, nil
}

// idleConn ends when nothing went either way for a while.
type idleConn struct {
	net.Conn
	idle time.Duration
}

func (c *idleConn) Read(b []byte) (int, error) {
	_ = c.SetDeadline(time.Now().Add(c.idle))
	return c.Conn.Read(b)
}

func (c *idleConn) Write(b []byte) (int, error) {
	_ = c.SetDeadline(time.Now().Add(c.idle))
	return c.Conn.Write(b)
}
