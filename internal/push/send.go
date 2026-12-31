package push

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/popcan-app/popcan/internal/dialguard"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	sendTimeout = 10 * time.Second
	maxWait     = time.Hour
)

type outcome int

const (
	sent outcome = iota
	// gone is that the browser ended the subscription.
	gone
	// refused is that trying again would change nothing.
	refused
	// later is that the push service is busy or away.
	later
)

type message struct {
	body   []byte
	topic  string
	urgent bool
	ttl    time.Duration
}

// NewClient reaches the internet alone, follows no redirect and uses no proxy.
func NewClient() *http.Client {
	d := &net.Dialer{Timeout: sendTimeout, Control: dialguard.Public.Control(ErrInvalid)}
	return &http.Client{
		Timeout: sendTimeout,
		Transport: &http.Transport{
			DialContext: d.DialContext, TLSHandshakeTimeout: sendTimeout, MaxResponseHeaderBytes: 16 << 10, ForceAttemptHTTP2: true,
			MaxIdleConns: 8, IdleConnTimeout: time.Minute,
		},
		CheckRedirect: noRedirect,
	}
}

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// send answers also how long the push service asks to wait, or 0.
func (s *Service) send(ctx context.Context, k *ecdsa.PrivateKey, public string, d db.PushDevice, m message) (outcome, time.Duration) {
	to, err := ecdh.P256().NewPublicKey(d.PublicKey)
	if err != nil {
		return refused, 0
	}
	body, err := seal(to, d.Secret, m.body)
	if err != nil {
		return refused, 0
	}
	auth, err := authorization(k, public, d.Endpoint, s.o.Now())
	if err != nil {
		return refused, 0
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.Endpoint, bytes.NewReader(body))
	if err != nil {
		return refused, 0
	}
	h := req.Header
	h.Set("Authorization", auth)
	h.Set("Content-Encoding", "aes128gcm")
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Ttl", strconv.FormatInt(max(int64(m.ttl/time.Second), 0), 10))
	h.Set("Topic", m.topic)
	h.Set("Urgency", "normal")
	h.Set("User-Agent", "popcan")
	if m.urgent {
		h.Set("Urgency", "high")
	}
	res, err := s.o.Client.Do(req)
	if errors.Is(err, ErrInvalid) {
		return refused, 0
	}
	if err != nil {
		return later, 0
	}
	defer func() { _ = res.Body.Close() }()
	_, _ = io.CopyN(io.Discard, res.Body, 4<<10)
	return read(res, s.o.Now())
}

func read(res *http.Response, now time.Time) (outcome, time.Duration) {
	switch c := res.StatusCode; {
	case c >= 200 && c < 300:
		return sent, 0
	case c == http.StatusNotFound || c == http.StatusGone:
		return gone, 0
	case c == http.StatusTooManyRequests || c == http.StatusRequestTimeout || c >= 500:
		return later, retryAfter(res.Header.Get("Retry-After"), now)
	}
	return refused, 0
}

func retryAfter(v string, now time.Time) time.Duration {
	var d time.Duration
	if n, err := strconv.Atoi(v); err == nil {
		d = time.Duration(min(max(n, 0), int(maxWait/time.Second))) * time.Second
	} else if at, err := http.ParseTime(v); err == nil {
		d = at.Sub(now)
	}
	return min(max(d, 0), maxWait)
}
