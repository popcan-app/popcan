// Package mcpclient reaches MCP servers the owner added, over streamable HTTP only, and cleans what they answer.
package mcpclient

import (
	"bytes"
	"context"
	"crypto/tls"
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

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/popcan-app/popcan/internal/agenttools/fetch"
)

var (
	ErrAddress   = errors.New("mcpclient: this address is not allowed")
	ErrURL       = errors.New("mcpclient: the address must be https, or http on the home network, without a user or a fragment")
	ErrReach     = errors.New("mcpclient: the MCP server cannot be reached")
	ErrAuth      = errors.New("mcpclient: the MCP server refused the token")
	ErrSignIn    = errors.New("mcpclient: the owner has to sign in to the MCP server again")
	ErrSignInNew = errors.New("mcpclient: the owner has not signed in to the MCP server yet")
	ErrScope     = errors.New("mcpclient: the MCP server wants more rights than the owner's sign-in gave; the owner has to sign in again")
	ErrTooLarge  = errors.New("mcpclient: the MCP server answered too much")
	ErrAnswer    = errors.New("mcpclient: the MCP server answered something that is not MCP")
	ErrTimeout   = errors.New("mcpclient: the MCP server took too long")
	ErrCall      = errors.New("mcpclient: the MCP server refused the call: it has no such tool or takes other arguments")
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

type Endpoint struct {
	URL     string
	Private bool
	Token   string
}

// hide takes the token out of what a server sends back, so that no agent and no page shows it.
func (e Endpoint) hide(s string) string {
	if len(e.Token) < 8 {
		return s
	}
	return strings.ReplaceAll(s, e.Token, "[hidden]")
}

func (e Endpoint) hideIn(t Tool) Tool {
	was := t
	t.Title, t.Description = e.hide(t.Title), e.hide(t.Description)
	if s := e.hide(string(t.Schema)); s != string(t.Schema) {
		t.Schema = openObject
	}
	if t.Title != was.Title || t.Description != was.Description || !bytes.Equal(t.Schema, was.Schema) {
		t.Hash = Hash(t)
	}
	return t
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

func CheckURL(raw string, private bool) (string, error) {
	return checkURL(raw, private, MaxURL)
}

func checkURL(raw string, private bool, most int) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > most {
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

// refusal is a 401 or 403 of an MCP server.
type refusal struct {
	status    int
	challenge Challenge
}

func (r *refusal) Error() string { return ErrAuth.Error() }
func (r *refusal) Unwrap() error { return ErrAuth }

type capped struct {
	base    http.RoundTripper
	token   string
	home    *url.URL
	left    atomic.Int64
	over    atomic.Bool
	refused atomic.Bool
	auth    atomic.Pointer[refusal]
}

func (c *capped) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if c.token != "" && c.home != nil && sameOrigin(r.URL, c.home) {
		r.Header.Set("Authorization", "Bearer "+c.token)
	}
	r.Header.Del("Cookie")
	res, err := c.base.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		c.auth.Store(&refusal{status: res.StatusCode, challenge: ParseChallenge(res.Header.Values("WWW-Authenticate"))})
	}
	res.Body = &limited{r: res.Body, c: c}
	return res, nil
}

type limited struct {
	r io.ReadCloser
	c *capped
}

func (l *limited) Read(p []byte) (int, error) {
	left := l.c.left.Load()
	if left <= 0 {
		l.c.over.Store(true)
		return 0, ErrTooLarge
	}
	if int64(len(p)) > left {
		p = p[:left]
	}
	n, err := l.r.Read(p)
	l.c.left.Add(-int64(n))
	return n, err
}

func (l *limited) Close() error { return l.r.Close() }

func (c *Client) http(e Endpoint, max int64) (*http.Client, *capped) {
	cp := &capped{token: e.Token}
	if u, err := url.Parse(e.URL); err == nil && e.URL != "" {
		cp.home = u
	}
	cp.left.Store(max)
	dial := (&net.Dialer{Timeout: 10 * time.Second, Control: guard(e.Private, &cp.refused)}).DialContext
	if c.dial != nil {
		dial = c.dial(e.Private, &cp.refused)
	}
	cp.base = &http.Transport{
		DialContext: dial, TLSClientConfig: c.tls.Clone(), TLSHandshakeTimeout: 10 * time.Second, MaxResponseHeaderBytes: 64 << 10,
		ForceAttemptHTTP2: true, IdleConnTimeout: 30 * time.Second, MaxIdleConns: 2,
	}
	return &http.Client{
		Transport:     cp,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, cp
}

type Client struct {
	Version string

	// Tests put servers under names of their own here; in Popcan all three are nil.
	dial   func(private bool, refused *atomic.Bool) func(ctx context.Context, network, address string) (net.Conn, error)
	tls    *tls.Config
	lookup func(ctx context.Context, host string) ([]netip.Addr, error)
}

func (c *Client) resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	if c.lookup != nil {
		return c.lookup(ctx, host)
	}
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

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
	case s.cp.auth.Load() != nil:
		return s.cp.auth.Load()
	}
	return failure(ctx, err)
}

func (c *Client) connect(ctx context.Context, e Endpoint, max int64) (session, func(), error) {
	if _, err := CheckURL(e.URL, e.Private); err != nil {
		return session{}, nil, err
	}
	hc, cp := c.http(e, max)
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
	case errors.Is(err, context.Canceled):
		return context.Canceled
	}
	return ErrReach
}

// refusedCall is an answer of the protocol that the call itself was wrong, so that the same call never works.
func refusedCall(err error) bool {
	e, ok := errors.AsType[*jsonrpc.Error](err)
	return ok && (e.Code == jsonrpc.CodeInvalidRequest || e.Code == jsonrpc.CodeMethodNotFound || e.Code == jsonrpc.CodeInvalidParams)
}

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
	tools := CleanTools(all)
	tools = slices.DeleteFunc(tools, func(t Tool) bool { return e.hide(t.Name) != t.Name })
	for i := range tools {
		tools[i] = e.hideIn(tools[i])
	}
	return tools, nil
}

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
		failed := s.failure(ctx, err)
		if errors.Is(failed, ErrReach) && refusedCall(err) {
			return "", ErrCall
		}
		return "", failed
	}
	text, failed := CleanResult(res)
	text = e.hide(text)
	if failed {
		return text, ErrToolError
	}
	return text, nil
}
