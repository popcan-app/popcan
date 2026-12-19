// Package mcpclient reaches MCP servers the owner added, over streamable HTTP only, and cleans what they answer.
package mcpclient

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/popcan-app/popcan/internal/agenttools/fetch"
)

var (
	ErrAddress   = errors.New("mcpclient: this address is not allowed")
	ErrURL       = errors.New("mcpclient: the address must be https, or http on the home network, without a user or a fragment")
	ErrReach     = errors.New("mcpclient: the MCP server cannot be reached")
	ErrAuth      = errors.New("mcpclient: the MCP server refused the token")
	ErrTooLarge  = errors.New("mcpclient: the MCP server answered too much")
	ErrAnswer    = errors.New("mcpclient: the MCP server answered something that is not MCP")
	ErrTimeout   = errors.New("mcpclient: the MCP server took too long")
	ErrToolError = errors.New("mcpclient: the tool failed")
)

const (
	CallTimeout  = 30 * time.Second
	ListTimeout  = 30 * time.Second
	MaxResult    = 1 << 20
	MaxListBytes = 4 << 20
	MaxURL       = 512
	maxPages     = 8
)

// Endpoint is one server as the client dials it.
type Endpoint struct {
	URL string
	// Private lets this server's own address be on the home network or this machine.
	Private bool
	// Token is sent as a bearer token when set.
	Token string
}

var metadata = []netip.Addr{netip.MustParseAddr("169.254.169.254"), netip.MustParseAddr("fd00:ec2::254"), netip.MustParseAddr("100.100.100.200")}

var nat64 = netip.MustParsePrefix("64:ff9b::/96")

func target(a netip.Addr) netip.Addr {
	if b := a.As16(); nat64.Contains(a) {
		return netip.AddrFrom4([4]byte(b[12:]))
	}
	return a.Unmap()
}

// Allowed says whether a connection may open to a. A private server may reach the home network and this machine;
// cloud metadata, link-local, multicast and unspecified addresses are refused for every server.
func Allowed(a netip.Addr, private bool) bool {
	a = a.WithZone("")
	t := target(a)
	switch {
	case !t.IsValid(), slices.Contains(metadata, t), t.IsLinkLocalUnicast(), t.IsLinkLocalMulticast(), t.IsMulticast(), t.IsUnspecified(), t.IsInterfaceLocalMulticast():
		return false
	case private:
		return true
	}
	return !fetch.PrivateAddr(t) && !fetch.PrivateAddr(a)
}

func guard(private bool, refused *atomic.Bool) func(network, address string, _ syscall.RawConn) error {
	return func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil || !Allowed(ap.Addr(), private) {
			refused.Store(true)
			return ErrAddress
		}
		return nil
	}
}

// CheckURL is the address of a server as it may be saved: https, or plain http only for a private one.
func CheckURL(raw string, private bool) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > MaxURL {
		return "", ErrURL
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return "", ErrURL
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !private {
			return "", ErrURL
		}
	default:
		return "", ErrURL
	}
	if a, err := netip.ParseAddr(strings.Trim(u.Hostname(), "[]")); err == nil && !Allowed(a, private) {
		return "", ErrAddress
	}
	return u.String(), nil
}

// capped sends the token and stops reading an answer past max bytes.
type capped struct {
	base    http.RoundTripper
	token   string
	max     int64
	over    atomic.Bool
	refused atomic.Bool
}

func (c *capped) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if c.token != "" {
		r.Header.Set("Authorization", "Bearer "+c.token)
	}
	r.Header.Del("Cookie")
	res, err := c.base.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	res.Body = &limited{r: res.Body, left: c.max, over: &c.over}
	return res, nil
}

type limited struct {
	r    io.ReadCloser
	left int64
	over *atomic.Bool
}

func (l *limited) Read(p []byte) (int, error) {
	if l.left <= 0 {
		l.over.Store(true)
		return 0, ErrTooLarge
	}
	if int64(len(p)) > l.left {
		p = p[:l.left]
	}
	n, err := l.r.Read(p)
	l.left -= int64(n)
	return n, err
}

func (l *limited) Close() error { return l.r.Close() }

func httpClient(e Endpoint, max int64) (*http.Client, *capped) {
	cp := &capped{token: e.Token, max: max}
	d := &net.Dialer{Timeout: 10 * time.Second, Control: guard(e.Private, &cp.refused)}
	cp.base = &http.Transport{
		DialContext: d.DialContext, TLSHandshakeTimeout: 10 * time.Second, MaxResponseHeaderBytes: 64 << 10,
		ForceAttemptHTTP2: true, IdleConnTimeout: 30 * time.Second, MaxIdleConns: 2,
	}
	return &http.Client{
		Transport:     cp,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, cp
}

// Client opens one session per request: nothing of a server is kept between calls but what Popcan stored.
type Client struct {
	Version string
}

// session is one connection to a server and what its transport saw.
type session struct {
	*sdk.ClientSession
	cp *capped
}

func (s session) failure(ctx context.Context, err error) error {
	switch {
	case s.cp.over.Load():
		return ErrTooLarge
	case s.cp.refused.Load():
		return ErrAddress
	}
	return failure(ctx, err)
}

func (c *Client) connect(ctx context.Context, e Endpoint, max int64) (session, func(), error) {
	if _, err := CheckURL(e.URL, e.Private); err != nil {
		return session{}, nil, err
	}
	hc, cp := httpClient(e, max)
	version := c.Version
	if version == "" {
		version = "dev"
	}
	cl := sdk.NewClient(&sdk.Implementation{Name: "popcan", Version: version}, &sdk.ClientOptions{Capabilities: &sdk.ClientCapabilities{}})
	tr := &sdk.StreamableClientTransport{Endpoint: e.URL, HTTPClient: hc, MaxRetries: -1, DisableStandaloneSSE: true, MaxEventSize: int(max)}
	cs, err := cl.Connect(ctx, tr, nil)
	if err != nil {
		hc.CloseIdleConnections()
		return session{}, nil, session{cp: cp}.failure(ctx, err)
	}
	return session{ClientSession: cs, cp: cp}, func() {
		_ = cs.Close()
		hc.CloseIdleConnections()
	}, nil
}

func failure(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded):
		return ErrTimeout
	case errors.Is(err, ErrTooLarge):
		return ErrTooLarge
	case errors.Is(err, ErrAddress):
		return ErrAddress
	case strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), "403") || strings.Contains(strings.ToLower(err.Error()), "unauthorized"):
		return ErrAuth
	case errors.Is(err, context.Canceled):
		return context.Canceled
	}
	return ErrReach
}

// List reads every tool a server offers, cleaned. Server instructions are never read.
func (c *Client) List(ctx context.Context, e Endpoint) ([]Tool, error) {
	ctx, cancel := context.WithTimeout(ctx, ListTimeout)
	defer cancel()
	s, done, err := c.connect(ctx, e, MaxListBytes)
	if err != nil {
		return nil, err
	}
	defer done()
	var all []*sdk.Tool
	cursor := ""
	for range maxPages {
		res, err := s.ListTools(ctx, &sdk.ListToolsParams{Cursor: cursor})
		if err != nil {
			return nil, s.failure(ctx, err)
		}
		all = append(all, res.Tools...)
		if res.NextCursor == "" || len(all) >= MaxTools {
			break
		}
		cursor = res.NextCursor
	}
	return CleanTools(all), nil
}

// Call runs one tool. A tool that reports an error answers its text with ErrToolError.
func (c *Client) Call(ctx context.Context, e Endpoint, tool string, args []byte) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, CallTimeout)
	defer cancel()
	s, done, err := c.connect(ctx, e, MaxResult+64<<10)
	if err != nil {
		return "", err
	}
	defer done()
	var in any = map[string]any{}
	if len(args) > 0 {
		in = json.RawMessage(args)
	}
	res, err := s.CallTool(ctx, &sdk.CallToolParams{Name: tool, Arguments: in})
	if err != nil {
		return "", s.failure(ctx, err)
	}
	text, failed := CleanResult(res)
	if failed {
		return text, ErrToolError
	}
	return text, nil
}
