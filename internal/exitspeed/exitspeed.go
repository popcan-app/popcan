package exitspeed

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/traffic"
)

var (
	ErrTarget  = errors.New("exitspeed: invalid test address")
	ErrResolve = errors.New("exitspeed: test host not resolved through the exit")
	ErrFailed  = errors.New("exitspeed: the test server did not answer")
)

const (
	DefaultDownload = "https://speed.cloudflare.com/__down?bytes=25000000"
	DefaultUpload   = "https://speed.cloudflare.com/__up"
	MaxDownload     = 25 << 20
	MaxUpload       = 10 << 20
	PhaseTime       = 10 * time.Second
	dnsTimeout      = 5 * time.Second
	maxURL          = 2048
	maxResolvers    = 4
)

var FallbackResolvers = []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("9.9.9.9")}

type Dialer func(ctx context.Context, network, addr string) (net.Conn, error)

type Options struct {
	Dial          Dialer
	Resolvers     []netip.Addr
	Download      string
	Upload        string
	DownloadBytes int64
	UploadBytes   int64
	PhaseTime     time.Duration
	Roots         *x509.CertPool
	Now           func() time.Time
	AfterFunc     func(d time.Duration, f func()) (stop func() bool)
}

type Throughput struct {
	DownloadBps   int64 `json:"downloadBps" doc:"Bits per second received through the exit"`
	DownloadBytes int64 `json:"downloadBytes"`
	DownloadMs    int64 `json:"downloadMs"`
	UploadBps     int64 `json:"uploadBps" doc:"Bits per second sent through the exit; 0 when no upload address is set"`
	UploadBytes   int64 `json:"uploadBytes"`
	UploadMs      int64 `json:"uploadMs"`
}

func CheckURL(raw string) (*url.URL, error) {
	if raw == "" || len(raw) > maxURL {
		return nil, ErrTarget
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Hostname() == "" || u.Fragment != "" || u.Opaque != "" {
		return nil, ErrTarget
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return nil, ErrTarget
		}
	}
	if _, err := netip.ParseAddr(u.Hostname()); err != nil {
		if _, ok := traffic.DNSName(u.Hostname()); !ok {
			return nil, ErrTarget
		}
	}
	return u, nil
}

func Run(ctx context.Context, o Options) (Throughput, error) {
	if o.Dial == nil {
		return Throughput{}, ErrFailed
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.AfterFunc == nil {
		o.AfterFunc = func(d time.Duration, f func()) func() bool { return time.AfterFunc(d, f).Stop }
	}
	if o.PhaseTime <= 0 || o.PhaseTime > PhaseTime {
		o.PhaseTime = PhaseTime
	}
	if o.DownloadBytes <= 0 || o.DownloadBytes > MaxDownload {
		o.DownloadBytes = MaxDownload
	}
	if o.UploadBytes <= 0 || o.UploadBytes > MaxUpload {
		o.UploadBytes = MaxUpload
	}
	if len(o.Resolvers) == 0 {
		o.Resolvers = FallbackResolvers
	}
	if len(o.Resolvers) > maxResolvers {
		o.Resolvers = o.Resolvers[:maxResolvers]
	}
	down, err := CheckURL(o.Download)
	if err != nil {
		return Throughput{}, err
	}
	var up *url.URL
	if o.Upload != "" {
		if up, err = CheckURL(o.Upload); err != nil {
			return Throughput{}, err
		}
	}
	tr := &http.Transport{
		Proxy:                  nil,
		DialContext:            o.dialHost,
		TLSClientConfig:        &tls.Config{RootCAs: o.Roots, MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:    o.PhaseTime,
		ResponseHeaderTimeout:  o.PhaseTime,
		MaxResponseHeaderBytes: 16 << 10,
		DisableCompression:     true,
		MaxIdleConns:           1,
		MaxConnsPerHost:        1,
	}
	defer tr.CloseIdleConnections()
	ctx, cancel := context.WithTimeoutCause(ctx, 4*o.PhaseTime, ErrFailed)
	defer cancel()
	client := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var res Throughput
	if res.DownloadBytes, res.DownloadMs, err = o.download(ctx, client, down); err != nil {
		return Throughput{}, err
	}
	res.DownloadBps = bps(res.DownloadBytes, res.DownloadMs)
	if up != nil {
		if res.UploadBytes, res.UploadMs, err = o.upload(ctx, client, up); err != nil {
			return Throughput{}, err
		}
		res.UploadBps = bps(res.UploadBytes, res.UploadMs)
	}
	return res, nil
}

func bps(n, ms int64) int64 {
	if n <= 0 {
		return 0
	}
	return n * 8 * 1000 / max(ms, 1)
}

func since(now func() time.Time, start time.Time) int64 {
	return max(now().Sub(start).Milliseconds(), 1)
}

func (o Options) download(ctx context.Context, c *http.Client, u *url.URL) (int64, int64, error) {
	pctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(pctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return 0, 0, ErrTarget
	}
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := c.Do(req)
	if err != nil {
		return 0, 0, failure(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, 0, ErrFailed
	}
	start := o.Now()
	stop := o.AfterFunc(o.PhaseTime, cancel)
	defer stop()
	n, err := io.Copy(io.Discard, io.LimitReader(resp.Body, o.DownloadBytes))
	ms := since(o.Now, start)
	switch {
	case ctx.Err() != nil:
		return 0, 0, context.Cause(ctx)
	case err != nil && (n == 0 || pctx.Err() == nil):
		return 0, 0, failure(ctx, err)
	}
	return n, ms, nil
}

type zeros struct {
	left  int64
	stop  atomic.Bool
	read  atomic.Int64
	first atomic.Int64
	now   func() time.Time
}

func (z *zeros) Read(p []byte) (int, error) {
	z.first.CompareAndSwap(0, z.now().UnixNano())
	if z.left <= 0 || z.stop.Load() {
		return 0, io.EOF
	}
	n := int(min(int64(len(p)), z.left))
	clear(p[:n])
	z.left -= int64(n)
	z.read.Add(int64(n))
	return n, nil
}

func (o Options) upload(ctx context.Context, c *http.Client, u *url.URL) (int64, int64, error) {
	pctx, cancel := context.WithCancel(ctx)
	defer cancel()
	body := &zeros{left: o.UploadBytes, now: o.Now}
	req, err := http.NewRequestWithContext(pctx, http.MethodPost, u.String(), body)
	if err != nil {
		return 0, 0, ErrTarget
	}
	req.ContentLength = -1
	req.Header.Set("Content-Type", "application/octet-stream")
	stop := o.AfterFunc(2*o.PhaseTime, cancel)
	defer stop()
	watch := o.AfterFunc(o.PhaseTime, func() {
		if body.read.Load() > 0 {
			body.stop.Store(true)
		}
	})
	defer watch()
	resp, err := c.Do(req)
	end := o.Now()
	sent, first := body.read.Load(), body.first.Load()
	if resp != nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		_ = resp.Body.Close()
	}
	switch {
	case ctx.Err() != nil:
		return 0, 0, context.Cause(ctx)
	case err != nil:
		return 0, 0, failure(ctx, err)
	case resp.StatusCode < 200 || resp.StatusCode > 299 || sent == 0:
		return 0, 0, ErrFailed
	}
	return sent, max(end.Sub(time.Unix(0, first)).Milliseconds(), 1), nil
}

func failure(ctx context.Context, err error) error {
	switch {
	case ctx.Err() != nil:
		return context.Cause(ctx)
	case errors.Is(err, ErrResolve):
		return ErrResolve
	case errors.Is(err, ErrTarget):
		return ErrTarget
	case errors.Is(err, exits.ErrDown):
		return exits.ErrDown
	case errors.Is(err, exits.ErrUnknown):
		return exits.ErrUnknown
	}
	return ErrFailed
}

func (o Options) dialHost(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, ErrTarget
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		if ip, err = o.resolve(ctx, host); err != nil {
			return nil, err
		}
	}
	return o.Dial(ctx, "tcp", net.JoinHostPort(ip.Unmap().String(), port))
}

func (o Options) resolve(ctx context.Context, host string) (netip.Addr, error) {
	name, ok := traffic.DNSName(host)
	if !ok {
		return netip.Addr{}, ErrTarget
	}
	for _, t := range []uint16{traffic.DNSTypeA, traffic.DNSTypeAAAA} {
		for _, r := range o.Resolvers {
			a, err := o.lookup(ctx, r, traffic.DNSQuestion{Name: name, Type: t, Class: 1})
			if err == nil {
				return a, nil
			}
			if !errors.Is(err, ErrResolve) {
				return netip.Addr{}, err
			}
			if ctx.Err() != nil {
				return netip.Addr{}, ctx.Err()
			}
		}
	}
	return netip.Addr{}, ErrResolve
}

func (o Options) lookup(ctx context.Context, server netip.Addr, q traffic.DNSQuestion) (netip.Addr, error) {
	ctx, cancel := context.WithTimeout(ctx, dnsTimeout)
	defer cancel()
	c, err := o.Dial(ctx, "tcp", netip.AddrPortFrom(server, 53).String())
	if errors.Is(err, exits.ErrDown) || errors.Is(err, exits.ErrUnknown) {
		return netip.Addr{}, err
	}
	if err != nil {
		return netip.Addr{}, ErrResolve
	}
	defer c.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(dl)
	}
	var idb [2]byte
	_, _ = rand.Read(idb[:])
	id := binary.BigEndian.Uint16(idb[:])
	query, err := q.Query(id)
	if err != nil {
		return netip.Addr{}, ErrResolve
	}
	msg := make([]byte, 2+len(query))
	binary.BigEndian.PutUint16(msg, uint16(len(query))) //nolint:gosec // a query is far below 64 KiB
	copy(msg[2:], query)
	if _, err := c.Write(msg); err != nil {
		return netip.Addr{}, ErrResolve
	}
	var hdr [2]byte
	if _, err := io.ReadFull(c, hdr[:]); err != nil {
		return netip.Addr{}, ErrResolve
	}
	body := make([]byte, binary.BigEndian.Uint16(hdr[:]))
	if _, err := io.ReadFull(c, body); err != nil {
		return netip.Addr{}, ErrResolve
	}
	ans, err := traffic.ParseDNSAnswer(body, traffic.DNSMaxMessage, q, id)
	if err != nil || ans.Rcode != traffic.RcodeSuccess || ans.Truncated {
		return netip.Addr{}, ErrResolve
	}
	for _, a := range ans.Addrs {
		if (q.Type == traffic.DNSTypeA) == a.Is4() && !a.IsUnspecified() && !a.IsLoopback() {
			return a, nil
		}
	}
	return netip.Addr{}, ErrResolve
}
