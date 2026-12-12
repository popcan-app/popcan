package fetch

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/agenttools"
)

type Policy struct {
	Allow        []string
	Deny         []string
	HTTPSOnly    bool
	AllowPrivate bool
	MaxBytes     int64
	Timeout      time.Duration
	MaxRedirects int
}

func (p Policy) withDefaults() Policy {
	if p.MaxBytes <= 0 || p.MaxBytes > 16<<20 {
		p.MaxBytes = 4 << 20
	}
	if p.Timeout <= 0 || p.Timeout > 2*time.Minute {
		p.Timeout = 20 * time.Second
	}
	if p.MaxRedirects < 0 || p.MaxRedirects > 10 {
		p.MaxRedirects = 5
	}
	return p
}

type Request struct {
	Method   string            `json:"method,omitempty"`
	URL      string            `json:"url"`
	Headers  map[string]string `json:"headers,omitempty"`
	Body     string            `json:"body,omitempty"`
	MaxBytes int64             `json:"-"`
}

type Response struct {
	Status    int               `json:"status"`
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers"`
	Body      string            `json:"body"`
	Encoding  string            `json:"encoding"`
	Truncated bool              `json:"truncated"`
}

const maxRequestBody = 1 << 20

var keptResponseHeaders = []string{"Content-Type", "Content-Length", "Content-Language", "Etag", "Last-Modified", "Cache-Control", "Location", "Date"}

var droppedRequestHeaders = map[string]bool{
	"Host": true, "Connection": true, "Proxy-Authorization": true, "Proxy-Connection": true, "Transfer-Encoding": true,
	"Upgrade": true, "Te": true, "Trailer": true, "Keep-Alive": true, "Content-Length": true, "Cookie": true,
}

func HostAllowed(p Policy, host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "" || len(host) > 253 || strings.Trim(host, "abcdefghijklmnopqrstuvwxyz0123456789.-:") != "" {
		return false
	}
	if slices.ContainsFunc(p.Deny, func(pat string) bool { return matchHost(pat, host) }) {
		return false
	}
	return slices.ContainsFunc(p.Allow, func(pat string) bool { return matchHost(pat, host) })
}

func matchHost(pat, host string) bool {
	pat = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(pat)), ".")
	if pat == "*" {
		return true
	}
	if suffix, ok := strings.CutPrefix(pat, "*."); ok {
		return strings.HasSuffix(host, "."+suffix)
	}
	return pat == host
}

func PrivateAddr(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() || a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() ||
		a.IsMulticast() || a.IsUnspecified() || a.IsInterfaceLocalMulticast() {
		return true
	}
	for _, p := range blocked {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

var blocked = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("fc00::/7"),
}

type Client struct {
	policy func(ctx context.Context) Policy
	dialer *net.Dialer
}

func New(policy func(ctx context.Context) Policy) *Client {
	return &Client{policy: policy, dialer: &net.Dialer{Timeout: 10 * time.Second}}
}

func guard(allowPrivate bool) func(network, address string, _ syscall.RawConn) error {
	return func(network, address string, _ syscall.RawConn) error {
		if network != "tcp4" && network != "tcp6" {
			return agenttools.ErrDenied
		}
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return agenttools.ErrDenied
		}
		if !allowPrivate && PrivateAddr(ap.Addr()) {
			return fmt.Errorf("%w: private address", agenttools.ErrDenied)
		}
		return nil
	}
}

func (c *Client) check(p Policy, u *url.URL) error {
	switch u.Scheme {
	case "https":
	case "http":
		if p.HTTPSOnly {
			return fmt.Errorf("%w: https only", agenttools.ErrDenied)
		}
	default:
		return fmt.Errorf("%w: scheme", agenttools.ErrDenied)
	}
	if u.User != nil {
		return fmt.Errorf("%w: credentials in url", agenttools.ErrDenied)
	}
	if !HostAllowed(p, u.Hostname()) {
		return fmt.Errorf("%w: host not allowed", agenttools.ErrDenied)
	}
	return nil
}

func (c *Client) Do(ctx context.Context, req Request) (Response, error) {
	p := c.policy(ctx)
	if req.MaxBytes > 0 {
		p.MaxBytes = req.MaxBytes
	}
	p = p.withDefaults()
	if len(req.URL) > 4096 || len(req.Body) > maxRequestBody || len(req.Headers) > 32 {
		return Response{}, agenttools.ErrTooLarge
	}
	method := strings.ToUpper(req.Method)
	if method == "" {
		method = http.MethodGet
	}
	if !slices.Contains([]string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}, method) {
		return Response{}, fmt.Errorf("%w: method", agenttools.ErrInvalid)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		return Response{}, fmt.Errorf("%w: url", agenttools.ErrInvalid)
	}
	if err := c.check(p, u); err != nil {
		return Response{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, p.Timeout)
	defer cancel()
	d := *c.dialer
	d.Control = guard(p.AllowPrivate)
	tr := &http.Transport{
		DialContext:            d.DialContext,
		Proxy:                  nil,
		TLSHandshakeTimeout:    10 * time.Second,
		ResponseHeaderTimeout:  p.Timeout,
		MaxResponseHeaderBytes: 64 << 10,
		DisableCompression:     false,
		ForceAttemptHTTP2:      true,
	}
	defer tr.CloseIdleConnections()
	hops := 0
	client := &http.Client{Transport: tr, CheckRedirect: func(r *http.Request, _ []*http.Request) error {
		hops++
		if hops > p.MaxRedirects {
			return fmt.Errorf("%w: too many redirects", agenttools.ErrDenied)
		}
		return c.check(p, r.URL)
	}}
	hr, err := http.NewRequestWithContext(ctx, method, u.String(), strings.NewReader(req.Body))
	if err != nil {
		return Response{}, fmt.Errorf("%w: request", agenttools.ErrInvalid)
	}
	for k, v := range req.Headers {
		ck := http.CanonicalHeaderKey(k)
		if droppedRequestHeaders[ck] || len(v) > 8192 || strings.ContainsAny(v, "\r\n") {
			continue
		}
		hr.Header.Set(ck, v)
	}
	if hr.Header.Get("User-Agent") == "" {
		hr.Header.Set("User-Agent", "popcan")
	}
	res, err := client.Do(hr)
	if err != nil {
		return Response{}, mapErr(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, p.MaxBytes+1))
	if err != nil {
		return Response{}, fmt.Errorf("%w: reading the response", agenttools.ErrInvalid)
	}
	out := Response{Status: res.StatusCode, URL: res.Request.URL.String(), Headers: map[string]string{}}
	if int64(len(body)) > p.MaxBytes {
		body = body[:p.MaxBytes]
		out.Truncated = true
	}
	for _, h := range keptResponseHeaders {
		if v := res.Header.Get(h); v != "" {
			out.Headers[h] = v
		}
	}
	if utf8.Valid(body) {
		out.Body, out.Encoding = string(body), "text"
	} else {
		out.Body, out.Encoding = base64.StdEncoding.EncodeToString(body), "base64"
	}
	return out, nil
}

func mapErr(err error) error {
	for _, k := range []error{agenttools.ErrDenied, agenttools.ErrTooLarge} {
		if errors.Is(err, k) {
			return k
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: timed out", agenttools.ErrInvalid)
	}
	return fmt.Errorf("%w: request failed", agenttools.ErrInvalid)
}
