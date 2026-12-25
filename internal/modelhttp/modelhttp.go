// Package modelhttp is the one way the server reaches model providers.
package modelhttp

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/dialguard"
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

func policy(base string) dialguard.Policy {
	switch {
	case base == "":
		return dialguard.Public
	case Local(base):
		return dialguard.Near
	}
	return dialguard.Home
}

// New is a client for the owner's own address base, or for a provider's public address when base is "". It follows no
// redirect, which would take the key along.
func New(base string, timeout time.Duration) *http.Client {
	d := &net.Dialer{Timeout: 10 * time.Second, Control: policy(base).Control(ErrAddress)}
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
	get   bool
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

func again(ctx context.Context, r Request, backoff func(int) time.Duration, try func() (after string, err error)) error {
	for attempt := 0; ; attempt++ {
		after, err := try()
		repeat := errors.Is(err, ErrRate) || errors.Is(err, ErrFailed) || errors.Is(err, ErrReach)
		if err == nil || !repeat || !r.Retry || attempt+1 >= maxAttempts {
			return err
		}
		if err := pause(ctx, attempt, after, backoff); err != nil {
			return err
		}
	}
}

// Post sends one request. Its errors never carry what the provider answered.
func Post(ctx context.Context, c *http.Client, r Request, backoff func(int) time.Duration) (body []byte, h http.Header, err error) {
	err = again(ctx, r, backoff, func() (string, error) {
		resp, after, err := open(ctx, c, r)
		if err != nil {
			return after, err
		}
		defer resp.Body.Close()
		body, err = readAll(ctx, resp.Body, r.Max)
		h = resp.Header
		return "", err
	})
	if err != nil {
		return nil, nil, err
	}
	return body, h, nil
}

// Get reads what a provider lists. It never sends a body.
func Get(ctx context.Context, c *http.Client, r Request, backoff func(int) time.Duration) ([]byte, error) {
	r.get = true
	b, _, err := Post(ctx, c, r, backoff)
	return b, err
}

// Stream sends one request and hands each the data of every server-sent event as it comes; an error of each ends the
// call and is returned. A server that answers with something else than events gets its whole answer returned instead.
// Only a call that was not taken is repeated, never one that began to answer. Whether the events end as the provider
// ends them is for the caller to check.
func Stream(ctx context.Context, c *http.Client, r Request, backoff func(int) time.Duration, each func(data []byte) error) (whole []byte, err error) {
	err = again(ctx, r, backoff, func() (string, error) {
		resp, after, err := open(ctx, c, r)
		if err != nil {
			return after, err
		}
		defer resp.Body.Close()
		if kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); kind != "text/event-stream" {
			whole, err = readAll(ctx, resp.Body, r.Max)
			return "", err
		}
		return "", events(ctx, resp.Body, r.Max, each)
	})
	if err != nil {
		return nil, err
	}
	return whole, nil
}

func readAll(ctx context.Context, body io.Reader, most int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(body, most+1))
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case err != nil || int64(len(b)) > most:
		return nil, ErrAnswer
	}
	return b, nil
}

func events(ctx context.Context, body io.Reader, most int64, each func([]byte) error) error {
	in := &io.LimitedReader{R: body, N: most + 1}
	lines := bufio.NewScanner(in)
	lines.Buffer(nil, int(most)+1)
	var data []byte
	held := false
	flush := func() error {
		if !held {
			return nil
		}
		d := data
		data, held = nil, false
		return each(d)
	}
	for lines.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if in.N <= 0 {
			return ErrAnswer
		}
		line := lines.Bytes()
		if len(line) == 0 {
			if err := flush(); err != nil {
				return err
			}
			continue
		}
		if v, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			if held {
				data = append(data, '\n')
			}
			data, held = append(data, bytes.TrimPrefix(v, []byte(" "))...), true
		}
	}
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case lines.Err() != nil || in.N <= 0:
		return ErrAnswer
	}
	return flush()
}

// open answers with a response whose status is OK, or with an error and what the provider said about when to come back.
func open(ctx context.Context, c *http.Client, r Request) (*http.Response, string, error) {
	if err := Check(ctx); err != nil {
		return nil, "", err
	}
	method, body := http.MethodPost, io.Reader(bytes.NewReader(r.Body))
	if r.get {
		method, body = http.MethodGet, http.NoBody
	}
	hr, err := http.NewRequestWithContext(ctx, method, r.URL, body)
	if err != nil {
		return nil, "", ErrRejected
	}
	if !r.get {
		hr.Header.Set("Content-Type", r.Type)
	}
	for k, v := range r.Header {
		hr.Header.Set(k, v)
	}
	resp, err := c.Do(hr)
	if err != nil {
		switch {
		case ctx.Err() != nil:
			return nil, "", ctx.Err()
		case errors.Is(err, ErrAddress):
			return nil, "", ErrAddress
		case errors.Is(err, context.DeadlineExceeded):
			return nil, "", context.DeadlineExceeded
		}
		return nil, "", ErrReach
	}
	if err := status(resp.StatusCode); err != nil {
		_ = resp.Body.Close()
		return nil, resp.Header.Get("Retry-After"), err
	}
	return resp, "", nil
}
