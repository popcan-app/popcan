// Package fence is the way between the tunnel's helper, which has no network but its own loopback, and the server.
package fence

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"sync"
	"time"
)

// The ends of the fence: the three ports of Popcan and two servers of Cloudflare's edge.
const (
	Panel = "panel"
	Pages = "pages"
	Apps  = "apps"
	EdgeA = "edge-a"
	EdgeB = "edge-b"

	api = "api"
)

// Where the helper finds them on its loopback.
const (
	PanelURL = "http://127.0.0.1:8080"
	PagesURL = "http://127.0.0.1:8081"
	AppsURL  = "http://127.0.0.1:8082"
	readyAt  = "127.0.0.1:7842"
)

var listens = map[string]string{Panel: "127.0.0.1:8080", Pages: "127.0.0.1:8081", Apps: "127.0.0.1:8082", api: "127.0.0.1:7843", EdgeA: "127.0.0.1:7844", EdgeB: "127.0.0.2:7844"}

// HelperArgs are the arguments of cloudflared inside the fence, with the file that holds the tunnel's key.
func HelperArgs(keyFile string) []string {
	return []string{
		"tunnel", "--no-autoupdate", "--no-prechecks", "--protocol", "http2",
		"--edge", listens[EdgeA], "--edge", listens[EdgeB], "--tunnel-api-url", "http://" + listens[api], "--metrics", readyAt,
		"run", "--token-file", keyFile,
	}
}

// slots are the connections each end may have at once. The edge has its own, so that visitors never take them.
var slots = map[string]int{Panel: 240, Pages: 240, Apps: 240, EdgeA: 16, EdgeB: 16}

const (
	maxStreams = 1000
	readyEvery = 2 * time.Second
	readyBytes = 4 << 10
	pingEvery  = 30 * time.Second
	streamHeld = 128 << 10
	// linkHeld has room for what every slot may hold, so that stalled streams never close the link for the others.
	linkHeld = 104 << 20
	host     = "http://popcan"
)

var ErrEnded = errors.New("fence: the link ended")

// link makes a net.Conn of the two streams a container has.
type link struct {
	io.Reader
	io.Writer
	once  sync.Once
	close func() error
	done  chan struct{}
}

func newLink(r io.Reader, w io.Writer, closing func() error) *link {
	return &link{Reader: r, Writer: w, close: closing, done: make(chan struct{})}
}

func (l *link) Read(b []byte) (int, error) {
	n, err := l.Reader.Read(b)
	if err != nil {
		_ = l.Close()
	}
	return n, err
}

func (l *link) Close() error {
	var err error
	l.once.Do(func() {
		close(l.done)
		err = l.close()
	})
	return err
}

func (*link) LocalAddr() net.Addr              { return &net.UnixAddr{Name: "fence", Net: "unix"} }
func (*link) RemoteAddr() net.Addr             { return &net.UnixAddr{Name: "fence", Net: "unix"} }
func (*link) SetDeadline(time.Time) error      { return nil }
func (*link) SetReadDeadline(time.Time) error  { return nil }
func (*link) SetWriteDeadline(time.Time) error { return nil }

func protocols() *http.Protocols {
	var p http.Protocols
	p.SetUnencryptedHTTP2(true)
	return &p
}

// Inside runs in the container the helper shares its network with. It hands what the helper opens on the loopback to the
// server over in and out, and ends with them.
func Inside(ctx context.Context, in io.ReadCloser, out io.WriteCloser) error {
	return inside(ctx, in, out, func(name string) (net.Listener, error) {
		return (&net.ListenConfig{}).Listen(ctx, "tcp", listens[name])
	}, "http://"+readyAt+"/ready")
}

type inner struct {
	rt *http.Transport
}

// join makes the inner side of the link.
func join(in io.ReadCloser, out io.WriteCloser) (*inner, *link) {
	l := newLink(in, out, func() error { return errors.Join(in.Close(), out.Close()) })
	conn := make(chan net.Conn, 1)
	conn <- l
	return &inner{rt: &http.Transport{
		Protocols: protocols(), DisableCompression: true, HTTP2: &http.HTTP2Config{MaxReceiveBufferPerStream: streamHeld, SendPingTimeout: pingEvery, PingTimeout: pingEvery},
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			select {
			case c := <-conn:
				return c, nil
			default:
				return nil, ErrEnded
			}
		},
	}}, l
}

func (f *inner) leave(l *link) {
	f.rt.CloseIdleConnections()
	_ = l.Close()
}

func inside(ctx context.Context, in io.ReadCloser, out io.WriteCloser, listen func(string) (net.Listener, error), ready string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	f, l := join(in, out)
	defer f.leave(l)
	// The first request opens the link before the helper starts to use it.
	if err := f.say(ctx, 0); err != nil {
		return ErrEnded
	}
	for name := range listens {
		ln, err := listen(name)
		if err != nil {
			return err
		}
		defer func() { _ = ln.Close() }()
		if name == api {
			to, _ := url.Parse(host + "/api")
			srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: &httputil.ReverseProxy{Transport: f.rt, Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(to) }}}
			go func() { _ = srv.Serve(ln) }()
			continue
		}
		go f.accept(ctx, ln, name)
	}
	go f.watch(ctx, ready)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-l.done:
		return ErrEnded
	}
}

func (f *inner) accept(ctx context.Context, ln net.Listener, name string) {
	free := make(chan struct{}, slots[name])
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		select {
		case free <- struct{}{}:
			go func() {
				defer func() { <-free }()
				f.carry(ctx, c, name)
			}()
		default:
			_ = c.Close()
		}
	}
}

// half ends only the reading side, so an answer still reaches a caller that is done sending.
type half struct{ net.Conn }

func (h half) Close() error {
	if c, ok := h.Conn.(interface{ CloseRead() error }); ok {
		return c.CloseRead()
	}
	return h.Conn.Close()
}

func (f *inner) carry(ctx context.Context, c net.Conn, name string) {
	defer func() { _ = c.Close() }()
	if res, err := f.open(ctx, half{c}, name); err == nil {
		defer func() { _ = res.Close() }()
		_, _ = io.Copy(c, res)
	}
}

// open asks the server for one of its ends and sends it what comes from out.
func (f *inner) open(ctx context.Context, out io.ReadCloser, name string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, host+"/open/"+url.PathEscape(name), out)
	if err != nil {
		return nil, err
	}
	req.ContentLength = -1
	res, err := f.rt.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		_ = res.Body.Close()
		return nil, ErrRefused
	}
	return res.Body, nil
}

func (f *inner) say(ctx context.Context, n int) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, host+"/ready/"+strconv.Itoa(n), nil)
	if err != nil {
		return err
	}
	res, err := f.rt.RoundTrip(req)
	if err != nil {
		return err
	}
	return res.Body.Close()
}

func (f *inner) watch(ctx context.Context, ready string) {
	hc := &http.Client{Timeout: readyEvery}
	defer hc.CloseIdleConnections()
	t := time.NewTicker(readyEvery)
	defer t.Stop()
	last := 0
	for {
		if n := connections(ctx, hc, ready); n != last && f.say(ctx, n) == nil {
			last = n
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func connections(ctx context.Context, hc *http.Client, at string) int {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, at, nil)
	if err != nil {
		return 0
	}
	res, err := hc.Do(req)
	if err != nil {
		return 0
	}
	defer func() { _ = res.Body.Close() }()
	var v struct {
		Ready uint8 `json:"readyConnections"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, readyBytes)).Decode(&v) != nil {
		return 0
	}
	return int(v.Ready)
}
