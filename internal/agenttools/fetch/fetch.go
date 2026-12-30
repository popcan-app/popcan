package fetch

import (
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/dialguard"
	"github.com/popcan-app/popcan/internal/textcap"
)

type Policy struct {
	Allow        []string
	Deny         []string
	HTTPSOnly    bool
	AllowPrivate bool
	MaxBytes     int64
	Timeout      time.Duration
	MaxRedirects int
	Lists        string
	// DenyLists names the owner of Deny when it is not that of Allow.
	DenyLists string
}

func (p Policy) withDefaults() Policy {
	if p.MaxBytes <= 0 || p.MaxBytes > 16<<20 {
		p.MaxBytes = 4 << 20
	}
	if p.Timeout <= 0 || p.Timeout > 2*time.Minute {
		p.Timeout = 20 * time.Second
	}
	if p.MaxRedirects <= 0 || p.MaxRedirects > 10 {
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
	// Secret is a header with a value nobody else may get: it needs https, and a redirect is answered, not followed.
	Secret *SecretHeader `json:"-"`
	// Upload is the body in place of Body.
	Upload *Upload `json:"-"`
	// Session is for a request through the browser.
	Session agenttools.Session `json:"session,omitzero"`
}

type SecretHeader struct{ Name, Value string }

// HeaderAllowed says whether a request may set the header.
func HeaderAllowed(name string) bool { return !droppedRequestHeaders[http.CanonicalHeaderKey(name)] }

type Response struct {
	Status    int               `json:"status"`
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers"`
	Body      string            `json:"body"`
	Encoding  string            `json:"encoding"`
	Truncated bool              `json:"truncated"`
	Hint      string            `json:"hint,omitempty"`
}

const (
	maxRequestBody = 1 << 20
	maxURL         = 4096
	maxHeaders     = 32
	maxHeaderValue = 8192
)

var keptResponseHeaders = []string{"Content-Type", "Content-Length", "Content-Language", "Etag", "Last-Modified", "Cache-Control", "Location", "Date"}

var droppedRequestHeaders = map[string]bool{
	"Host": true, "Connection": true, "Proxy-Authorization": true, "Proxy-Connection": true, "Transfer-Encoding": true,
	"Upgrade": true, "Te": true, "Trailer": true, "Keep-Alive": true, "Content-Length": true, "Cookie": true, "Accept-Encoding": true,
}

const (
	userAgent = "Mozilla/5.0 (compatible; Popcan; +https://popcan.app)"
	accept    = "text/html,application/xhtml+xml,application/json;q=0.9,text/plain;q=0.9,*/*;q=0.8"
)

var ErrBlocked = fmt.Errorf("%w: blocked host", agenttools.ErrDenied)

func HostAllowed(p Policy, host string) bool { return Denial(p, host) == "" }

func hostName(host string) (string, bool) {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	return host, host != "" && len(host) <= 253 && strings.Trim(host, "abcdefghijklmnopqrstuvwxyz0123456789.-:") == "" &&
		!strings.HasPrefix(host, ".") && !strings.HasSuffix(host, ".") && !strings.Contains(host, "..")
}

func Blocked(p Policy, host string) string {
	host, ok := hostName(host)
	if !ok {
		return ""
	}
	if i := slices.IndexFunc(p.Deny, func(pat string) bool { return MatchHost(pat, host) }); i >= 0 {
		return fmt.Sprintf("%s matches %q in the blocked hosts%s", host, strings.TrimSpace(p.Deny[i]), of(cmp.Or(p.DenyLists, p.Lists)))
	}
	return ""
}

// Denial says why the policy refuses a host, or nothing.
func Denial(p Policy, host string) string {
	host, ok := hostName(host)
	if !ok {
		return "the host name is not valid"
	}
	if why := Blocked(p, host); why != "" {
		return why
	}
	if len(p.Allow) == 0 {
		return "the allowed hosts" + of(p.Lists) + " are empty, so no host is allowed"
	}
	if !slices.ContainsFunc(p.Allow, func(pat string) bool { return MatchHost(pat, host) }) {
		return host + " is not in the allowed hosts" + of(p.Lists)
	}
	return ""
}

func of(owner string) string {
	if owner == "" {
		return ""
	}
	return " of " + owner
}

// MatchHost says whether a host pattern of a policy covers host.
func MatchHost(pat, host string) bool {
	pat = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(pat)), ".")
	if pat == "*" {
		return true
	}
	if suffix, ok := strings.CutPrefix(pat, "*."); ok {
		return strings.HasSuffix(host, "."+suffix)
	}
	return pat == host
}

type Client struct {
	policy func(ctx context.Context) Policy
	dialer *net.Dialer
	roots  *x509.CertPool
}

func New(policy func(ctx context.Context) Policy) *Client {
	return &Client{policy: policy, dialer: &net.Dialer{Timeout: 10 * time.Second}}
}

var errPrivate = fmt.Errorf("%w: the host resolves to a private, loopback, link-local or reserved address, which is never fetched", agenttools.ErrDenied)

func guard(allowPrivate bool) func(network, address string, _ syscall.RawConn) error {
	if allowPrivate {
		return dialguard.Home.Control(errPrivate)
	}
	return dialguard.Public.Control(errPrivate)
}

// rules is the policy in force; without one nothing is allowed.
func (c *Client) rules(ctx context.Context) Policy {
	if c == nil || c.policy == nil {
		return Policy{}
	}
	return c.policy(ctx)
}

func check(p Policy, u *url.URL) error {
	switch u.Scheme {
	case "https":
	case "http":
		if p.HTTPSOnly {
			return fmt.Errorf("%w: only https URLs are fetched, try https://%s", agenttools.ErrDenied, safeHost(u))
		}
	default:
		return fmt.Errorf("%w: only http and https URLs are fetched", agenttools.ErrDenied)
	}
	if u.User != nil {
		return fmt.Errorf("%w: URLs with a user name or password are refused", agenttools.ErrDenied)
	}
	if why := Blocked(p, u.Hostname()); why != "" {
		return fmt.Errorf("%w: %s", ErrBlocked, why)
	}
	if why := Denial(p, u.Hostname()); why != "" {
		return fmt.Errorf("%w: %s", agenttools.ErrDenied, why)
	}
	return nil
}

// Allowed says whether the policy in force lets the server fetch an address.
func (c *Client) Allowed(ctx context.Context, address string) error {
	u, err := url.Parse(address)
	if err != nil {
		return agenttools.ErrInvalid
	}
	return check(c.rules(ctx).withDefaults(), u)
}

func methodOf(m string) (string, error) {
	m = strings.ToUpper(m)
	switch m {
	case "":
		return http.MethodGet, nil
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return m, nil
	}
	return "", fmt.Errorf("%w: method %s is not one of GET, HEAD, POST, PUT, PATCH, DELETE", agenttools.ErrInvalid, textcap.Line(m, 16))
}

// Changes says whether a request with this method may change something at the site.
func Changes(method string) bool {
	return method != "" && !strings.EqualFold(method, http.MethodGet) && !strings.EqualFold(method, http.MethodHead)
}

func (c *Client) Do(ctx context.Context, req Request) (Response, error) {
	p := c.rules(ctx)
	if req.MaxBytes > 0 {
		p.MaxBytes = req.MaxBytes
	}
	p = p.withDefaults()
	if req.Upload != nil {
		p.Timeout = uploadTime
	}
	if len(req.URL) > maxURL || len(req.Body) > maxRequestBody || len(req.Headers) > maxHeaders {
		return Response{}, fmt.Errorf("%w: the URL is capped at 4096 bytes, the body at 1 MiB and headers at 32", agenttools.ErrTooLarge)
	}
	method, err := methodOf(req.Method)
	if err != nil {
		return Response{}, err
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		return Response{}, fmt.Errorf("%w: the URL does not parse", agenttools.ErrInvalid)
	}
	if err := check(p, u); err != nil {
		return Response{}, err
	}
	if s := req.Secret; s != nil && (u.Scheme != "https" || !HeaderAllowed(s.Name) || s.Value == "" || len(s.Value) > 8192 || strings.ContainsFunc(s.Value, func(r rune) bool { return r < 0x20 || r > 0x7e })) {
		return Response{}, fmt.Errorf("%w: the key cannot be sent in this request", agenttools.ErrInvalid)
	}
	ctx, cancel := context.WithTimeout(ctx, p.Timeout)
	defer cancel()
	d := *c.dialer
	d.Control = guard(p.AllowPrivate)
	tr := &http.Transport{
		DialContext:            d.DialContext,
		Proxy:                  nil,
		TLSHandshakeTimeout:    10 * time.Second,
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12, CipherSuites: cipherSuites, RootCAs: c.roots},
		ResponseHeaderTimeout:  p.Timeout,
		MaxResponseHeaderBytes: 64 << 10,
		DisableCompression:     false,
		ForceAttemptHTTP2:      true,
	}
	defer tr.CloseIdleConnections()
	hops := 0
	client := &http.Client{Transport: tr, CheckRedirect: func(r *http.Request, _ []*http.Request) error {
		if req.Secret != nil || req.Upload != nil {
			return http.ErrUseLastResponse
		}
		hops++
		if hops > p.MaxRedirects {
			return fmt.Errorf("%w: stopped after %d redirects, the last one to %s", agenttools.ErrTooLarge, p.MaxRedirects, safeHost(r.URL))
		}
		if err := check(p, r.URL); err != nil {
			return fmt.Errorf("redirected to %s: %w", safeHost(r.URL), err)
		}
		return nil
	}}
	hr, err := http.NewRequestWithContext(ctx, method, u.String(), strings.NewReader(req.Body))
	if err != nil {
		return Response{}, fmt.Errorf("%w: the request could not be built", agenttools.ErrInvalid)
	}
	for k, v := range req.Headers {
		ck := http.CanonicalHeaderKey(k)
		if droppedRequestHeaders[ck] || len(v) > maxHeaderValue || strings.ContainsAny(v, "\r\n") {
			continue
		}
		hr.Header.Set(ck, v)
	}
	if req.Upload != nil {
		req.Upload.into(hr)
	}
	if req.Secret != nil {
		hr.Header.Set(req.Secret.Name, req.Secret.Value)
	}
	if hr.Header.Get("User-Agent") == "" {
		hr.Header.Set("User-Agent", userAgent)
	}
	if hr.Header.Get("Accept") == "" {
		hr.Header.Set("Accept", accept)
	}
	res, err := client.Do(hr)
	if err != nil {
		return Response{}, mapErr(err, u)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, p.MaxBytes+1))
	if err != nil {
		return Response{}, fmt.Errorf("%w: the response body broke off after the headers (status %d)", agenttools.ErrUnavailable, res.StatusCode)
	}
	head := map[string]string{}
	for k := range res.Header {
		head[k] = res.Header.Get(k)
	}
	return Answer(res.StatusCode, res.Request.URL.String(), head, body, int(p.MaxBytes)), nil
}

// Answer is what a caller gets of an answer: few headers, their names in one form, and at most limit bytes of the body.
func Answer(status int, at string, head map[string]string, body []byte, limit int) Response {
	out := Response{Status: status, URL: at, Headers: map[string]string{}}
	if len(body) > limit {
		body = body[:limit]
		out.Truncated = true
	}
	for k, v := range head {
		if k = http.CanonicalHeaderKey(k); v != "" && slices.Contains(keptResponseHeaders, k) {
			out.Headers[k] = v
		}
	}
	if t, ok := Text(body, out.Headers["Content-Type"]); ok {
		out.Body, out.Encoding = t, "text"
	} else {
		out.Body, out.Encoding = base64.StdEncoding.EncodeToString(body), "base64"
	}
	return out
}

func mapErr(err error, u *url.URL) error {
	for _, k := range []error{agenttools.ErrDenied, agenttools.ErrTooLarge} {
		if errors.Is(err, k) {
			if ue, ok := errors.AsType[*url.Error](err); ok {
				err = ue.Err
			}
			if oe, ok := errors.AsType[*net.OpError](err); ok {
				err = oe.Err
			}
			return err
		}
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if ue, ok := errors.AsType[*url.Error](err); ok {
		if at, perr := url.Parse(ue.URL); perr == nil {
			u = at
		}
	}
	host := safeHost(u)
	if dns, ok := errors.AsType[*net.DNSError](err); ok {
		switch {
		case dns.IsNotFound:
			return fmt.Errorf("%w: %s has no DNS record; check the spelling of the host", agenttools.ErrNotFound, host)
		case dns.IsTimeout:
			return fmt.Errorf("%w: the DNS lookup of %s timed out; try again", agenttools.ErrUnavailable, host)
		}
		return fmt.Errorf("%w: the DNS lookup of %s failed; try again", agenttools.ErrUnavailable, host)
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) {
		return fmt.Errorf("%w: %s did not answer in time", agenttools.ErrUnavailable, host)
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return fmt.Errorf("%w: the TLS certificate of %s is not trusted (expired, self-signed or for another name); open it in the device's browser with web_navigate to see what the site shows", agenttools.ErrDenied, host)
	}
	if _, ok := errors.AsType[tls.AlertError](err); ok || strings.Contains(err.Error(), "tls: ") {
		return fmt.Errorf("%w: the TLS handshake with %s failed: the site offers no TLS version or cipher Popcan accepts; open it in the device's browser with web_navigate", agenttools.ErrUnavailable, host)
	}
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return fmt.Errorf("%w: %s refused the connection", agenttools.ErrUnavailable, host)
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return fmt.Errorf("%w: %s closed the connection before answering; it may block automated requests, open it in the device's browser with web_navigate", agenttools.ErrUnavailable, host)
	case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH):
		return fmt.Errorf("%w: %s is not reachable from the server", agenttools.ErrUnavailable, host)
	}
	return fmt.Errorf("%w: the request to %s failed before an answer arrived", agenttools.ErrUnavailable, host)
}

func safeHost(u *url.URL) string {
	h := strings.ToLower(u.Hostname())
	if h == "" || len(h) > 253 || strings.Trim(h, "abcdefghijklmnopqrstuvwxyz0123456789.-:") != "" {
		return "the host"
	}
	return h
}

var cipherSuites = func() []uint16 {
	var ids []uint16
	for _, s := range tls.CipherSuites() {
		ids = append(ids, s.ID)
	}
	return append(ids, tls.TLS_RSA_WITH_AES_128_GCM_SHA256, tls.TLS_RSA_WITH_AES_256_GCM_SHA384, tls.TLS_RSA_WITH_AES_128_CBC_SHA, tls.TLS_RSA_WITH_AES_256_CBC_SHA)
}()
