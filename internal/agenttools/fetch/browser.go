package fetch

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/http/httpguts"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	MaxBrowserBody   = 512 << 10
	MaxBrowserAnswer = 1 << 20
	maxBrowserHosts  = 256
)

// BrowserRequest is a request the phone's browser sends over its own connection, with the cookies the site has there.
// The browser holds every address it is led to against the hosts.
type BrowserRequest struct {
	Method     string
	URL        string
	Headers    map[string]string
	Body       []byte
	AllowHosts []string
	DenyHosts  []string
	MaxBytes   int
	Timeout    time.Duration
	// Session is the one whose cookies go along, the shared one without a name.
	Session agenttools.Session
}

// ErrNoSession is a session the browser does not have. A request never makes one.
var ErrNoSession = errors.New("no such browser session")

// ErrSession is a session named for a request of the server, which has no cookies.
var ErrSession = fmt.Errorf(`%w: session is for requests with via "browser"`, agenttools.ErrInvalid)

type Browser interface {
	Fetch(ctx context.Context, req BrowserRequest) (Response, error)
}

// Hint is the next try after an answer a site gives to what it takes for a robot, or nothing. A browser that knows it
// cannot send requests is not named.
func Hint(ctx context.Context, b Browser, status int) string {
	switch status {
	case http.StatusForbidden, http.StatusTooManyRequests, http.StatusServiceUnavailable:
		if c, ok := b.(interface{ CanFetch(context.Context) bool }); ok && !c.CanFetch(ctx) {
			return ""
		}
		return `the site may refuse the server: try the same request with via "browser"`
	}
	return ""
}

func (c *Client) ViaBrowser(ctx context.Context, b Browser, req Request) (Response, error) {
	return ViaBrowser(ctx, c.rules(ctx), b, req)
}

// ViaBrowser has the browser send req under the same policy as a request of the server, over https only and never to an
// address or a local name.
func ViaBrowser(ctx context.Context, p Policy, b Browser, req Request) (Response, error) {
	if b == nil {
		return Response{}, fmt.Errorf("%w: requests through the phone's browser are not available here", agenttools.ErrUnavailable)
	}
	if req.MaxBytes > 0 {
		p.MaxBytes = req.MaxBytes
	}
	p = p.withDefaults()
	p.HTTPSOnly = true
	if len(req.URL) > maxURL || len(req.Body) > MaxBrowserBody || len(req.Headers) > maxHeaders {
		return Response{}, fmt.Errorf("%w: through the browser the URL is capped at 4096 bytes, the body at 512 KiB and headers at 32", agenttools.ErrTooLarge)
	}
	if req.Secret != nil {
		return Response{}, fmt.Errorf("%w: a key is sent by the server, not through the browser", agenttools.ErrInvalid)
	}
	method, err := methodOf(req.Method)
	if err != nil {
		return Response{}, err
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		return Response{}, fmt.Errorf("%w: the URL does not parse", agenttools.ErrInvalid)
	}
	if err := checkBrowser(p, u); err != nil {
		return Response{}, err
	}
	for k, v := range req.Headers {
		if browserSets(k) {
			return Response{}, fmt.Errorf("%w: the browser sets the header %s itself; leave it out", agenttools.ErrInvalid, textcap.Line(k, 64))
		}
		if !httpguts.ValidHeaderFieldName(k) || !httpguts.ValidHeaderFieldValue(v) || len(v) > maxHeaderValue {
			return Response{}, fmt.Errorf("%w: the header %s is not valid", agenttools.ErrInvalid, textcap.Line(k, 64))
		}
	}
	allow, deny := patterns(p.Allow), patterns(p.Deny)
	if len(allow) > maxBrowserHosts || len(deny) > maxBrowserHosts {
		return Response{}, fmt.Errorf("%w: through the browser the lists of hosts are capped at %d entries", agenttools.ErrTooLarge, maxBrowserHosts)
	}
	res, err := b.Fetch(ctx, BrowserRequest{
		Method: method, URL: u.String(), Headers: req.Headers, Body: []byte(req.Body), AllowHosts: allow, DenyHosts: deny,
		MaxBytes: int(min(p.MaxBytes, MaxBrowserAnswer)), Timeout: p.Timeout, Session: req.Session,
	})
	if err != nil {
		return Response{}, err
	}
	at, err := url.Parse(res.URL)
	if err != nil {
		return Response{}, fmt.Errorf("%w: the browser answered for an address that does not parse", agenttools.ErrUnavailable)
	}
	if err := checkBrowser(p, at); err != nil {
		return Response{}, fmt.Errorf("redirected to %s: %w", safeHost(at), err)
	}
	return res, nil
}

func checkBrowser(p Policy, u *url.URL) error {
	if err := check(p, u); err != nil {
		return err
	}
	if localHost(u.Hostname()) {
		return fmt.Errorf("%w: through the browser only names of public sites are asked, never an IP address or a local name", agenttools.ErrDenied)
	}
	return nil
}

func patterns(l []string) []string {
	out := make([]string, 0, len(l))
	for _, p := range l {
		if p = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(p)), "."); p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

func browserSets(name string) bool {
	k := strings.ToLower(strings.TrimSpace(name))
	switch k {
	case "origin", "referer", "user-agent", "cookie2":
		return true
	}
	return strings.HasPrefix(k, "sec-") || droppedRequestHeaders[http.CanonicalHeaderKey(k)]
}

var localZones = []string{"localhost", "local", "localdomain", "internal", "intranet", "lan", "home", "home.arpa", "corp", "private"}

// localHost knows an address in every form a browser reads as one: a last label of digits or 0x makes the whole name an IPv4 address.
func localHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	last := host[strings.LastIndexByte(host, '.')+1:]
	digits, hex := strings.Trim(last, "0123456789") == "", false
	if h, ok := strings.CutPrefix(last, "0x"); ok {
		hex = strings.Trim(h, "0123456789abcdef") == ""
	}
	if digits || hex || strings.Contains(host, ":") || !strings.Contains(host, ".") {
		return true
	}
	return slices.ContainsFunc(localZones, func(z string) bool { return host == z || strings.HasSuffix(host, "."+z) })
}
