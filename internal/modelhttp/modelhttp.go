// Package modelhttp is the one way the server reaches model providers.
package modelhttp

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools/fetch"
)

var (
	ErrAddress  = errors.New("modelhttp: this address is not allowed here")
	ErrReach    = errors.New("modelhttp: the provider cannot be reached")
	ErrAuth     = errors.New("modelhttp: the key was rejected")
	ErrRate     = errors.New("modelhttp: rate limited")
	ErrRejected = errors.New("modelhttp: the request was rejected")
	ErrFailed   = errors.New("modelhttp: the provider failed")
	ErrAnswer   = errors.New("modelhttp: the answer is too large or broken off")
)

const maxAttempts = 3

// Local says whether a connection's own address is on this server or the home network by its looks. A client for
// such an address connects to private addresses only, so a local connection cannot leave the home network. What the
// server there does with the data, such as asking a hosted model itself, cannot be seen from here.
func Local(base string) bool {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if a, err := netip.ParseAddr(host); err == nil {
		return near(a)
	}
	if !strings.Contains(host, ".") {
		return true
	}
	return slices.ContainsFunc([]string{".local", ".lan", ".home", ".internal", ".home.arpa", ".localhost"}, func(s string) bool { return strings.HasSuffix(host, s) })
}

func near(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsLoopback() || a.IsPrivate()
}

// metadata are the cloud metadata addresses that are not link-local.
var metadata = []netip.Addr{netip.MustParseAddr("fd00:ec2::254"), netip.MustParseAddr("100.100.100.200")}

var nat64 = netip.MustParsePrefix("64:ff9b::/96")

// target is the IPv4 address a mapped or translated IPv6 one stands for.
func target(a netip.Addr) netip.Addr {
	if b := a.As16(); nat64.Contains(a) {
		return netip.AddrFrom4([4]byte(b[12:]))
	}
	return a.Unmap()
}

func guard(base string) func(network, address string, _ syscall.RawConn) error {
	local := Local(base)
	return func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return ErrAddress
		}
		a := target(ap.Addr().WithZone(""))
		switch {
		case slices.Contains(metadata, a):
			return ErrAddress
		case a.IsLinkLocalUnicast() || a.IsMulticast() || a.IsUnspecified():
			return ErrAddress
		case local && !near(a):
			return ErrAddress
		case base == "" && (fetch.PrivateAddr(a) || fetch.PrivateAddr(ap.Addr())):
			return ErrAddress
		}
		return nil
	}
}

// New is a client for the owner's own address base, or for a provider's public address when base is "". It follows no
// redirect, which would take the key along.
func New(base string, timeout time.Duration) *http.Client {
	d := &net.Dialer{Timeout: 10 * time.Second, Control: guard(base)}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext: d.DialContext, TLSHandshakeTimeout: 10 * time.Second, MaxResponseHeaderBytes: 64 << 10,
			ForceAttemptHTTP2: true, IdleConnTimeout: 30 * time.Second, MaxIdleConns: 2,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

type checkKey struct{}

// WithCheck has check asked right before every request of ctx, repeats too; its error ends the call unsent.
func WithCheck(ctx context.Context, check func(context.Context) error) context.Context {
	return context.WithValue(ctx, checkKey{}, check)
}

func Check(ctx context.Context) error {
	if check, ok := ctx.Value(checkKey{}).(func(context.Context) error); ok {
		return check(ctx)
	}
	return nil
}

type Request struct {
	URL    string
	Header map[string]string
	Type   string
	Body   []byte
	// Max caps the answer.
	Max int64
	// Retry repeats a call a busy or failing provider did not take.
	Retry bool
}

func status(code int) error {
	switch {
	case code == http.StatusOK:
		return nil
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return ErrAuth
	case code == http.StatusTooManyRequests:
		return ErrRate
	case code >= 500:
		return ErrFailed
	}
	return ErrRejected
}

func pause(ctx context.Context, attempt int, after string, backoff func(int) time.Duration) error {
	d := time.Duration(1<<attempt) * time.Second
	if s, err := strconv.Atoi(after); err == nil && s >= 0 {
		d = time.Duration(min(s, 30)) * time.Second
	}
	if backoff != nil {
		d = backoff(attempt)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Post sends one request. Its errors never carry what the provider answered.
func Post(ctx context.Context, c *http.Client, r Request, backoff func(int) time.Duration) ([]byte, http.Header, error) {
	for attempt := 0; ; attempt++ {
		b, h, after, err := post(ctx, c, r)
		again := errors.Is(err, ErrRate) || errors.Is(err, ErrFailed) || errors.Is(err, ErrReach)
		if err == nil || !again || !r.Retry || attempt+1 >= maxAttempts {
			return b, h, err
		}
		if err := pause(ctx, attempt, after, backoff); err != nil {
			return nil, nil, err
		}
	}
}

func post(ctx context.Context, c *http.Client, r Request) ([]byte, http.Header, string, error) {
	if err := Check(ctx); err != nil {
		return nil, nil, "", err
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, r.URL, bytes.NewReader(r.Body))
	if err != nil {
		return nil, nil, "", ErrRejected
	}
	hr.Header.Set("Content-Type", r.Type)
	for k, v := range r.Header {
		hr.Header.Set(k, v)
	}
	resp, err := c.Do(hr)
	if err != nil {
		switch {
		case ctx.Err() != nil:
			return nil, nil, "", ctx.Err()
		case errors.Is(err, ErrAddress):
			return nil, nil, "", ErrAddress
		case errors.Is(err, context.DeadlineExceeded):
			return nil, nil, "", context.DeadlineExceeded
		}
		return nil, nil, "", ErrReach
	}
	defer resp.Body.Close()
	if err := status(resp.StatusCode); err != nil {
		return nil, nil, resp.Header.Get("Retry-After"), err
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, r.Max+1))
	switch {
	case ctx.Err() != nil:
		return nil, nil, "", ctx.Err()
	case err != nil || int64(len(b)) > r.Max:
		return nil, nil, "", ErrAnswer
	}
	return b, resp.Header, "", nil
}
