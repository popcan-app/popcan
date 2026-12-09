package webhooks

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"syscall"
	"time"
)

var (
	ErrDisabled    = errors.New("webhooks: the webhook is off")
	ErrAddress     = errors.New("webhooks: this address is not allowed")
	ErrUnreachable = errors.New("webhooks: the address did not answer")
	ErrRefused     = errors.New("webhooks: the address answered with an error")
)

const (
	sendTimeout = 10 * time.Second
	signContext = "popcan-webhook-v1"
)

func public(err error) error {
	for _, k := range []error{ErrDisabled, ErrAddress, ErrRefused, ErrSecret} {
		if errors.Is(err, k) {
			return k
		}
	}
	return ErrUnreachable
}

func Sign(key, id string, at int64, body []byte) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(signContext + "." + id + "." + strconv.FormatInt(at, 10) + "."))
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}

func AllowedAddr(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsValid() && !a.IsLoopback() && !a.IsUnspecified() && !a.IsLinkLocalUnicast() && !a.IsMulticast() && a != netip.AddrFrom4([4]byte{255, 255, 255, 255})
}

type HTTP struct{ c *http.Client }

func NewHTTP(allow func(netip.Addr) bool) *HTTP {
	d := &net.Dialer{Timeout: sendTimeout, Control: func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil || !allow(ap.Addr()) {
			return ErrAddress
		}
		return nil
	}}
	return &HTTP{c: &http.Client{
		Timeout:       sendTimeout,
		Transport:     &http.Transport{DialContext: d.DialContext, TLSHandshakeTimeout: sendTimeout, MaxResponseHeaderBytes: 16 << 10, DisableKeepAlives: true, ForceAttemptHTTP2: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (h *HTTP) Send(ctx context.Context, d Delivery) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.URL, bytes.NewReader(d.Body))
	if err != nil {
		return ErrAddress
	}
	at := d.At.Unix()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "popcan")
	req.Header.Set("Popcan-Event-Id", d.ID)
	req.Header.Set("Popcan-Signature", "t="+strconv.FormatInt(at, 10)+",v1="+Sign(d.Key, d.ID, at, d.Body))
	res, err := h.c.Do(req)
	if err != nil {
		return public(err)
	}
	defer res.Body.Close()
	_, _ = io.CopyN(io.Discard, res.Body, 4<<10)
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return ErrRefused
	}
	return nil
}
