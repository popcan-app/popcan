package mitm

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/traffic"
)

type Owner struct {
	UID        int
	Package    string
	Decrypting bool
}

type Conn struct {
	UID        int
	Package    string
	Decrypting bool
	Dst        string
	Host       string
	ALPN       []string
}

// PinHost is the name evidence against decrypting this connection is kept under.
func (c Conn) PinHost() string { return traffic.PinHost(c.Host, c.Dst) }

type Proxy struct {
	OrigDst func(net.Conn) (string, error)
	Owner   func(net.Conn) Owner
	Decide  func(Conn) traffic.Decision
	// Slot is asked right before a connection is decrypted; one without a slot passes through.
	Slot   func() bool
	CA     *traffic.CA
	Roots  *x509.CertPool
	Dial   func(ctx context.Context, addr string) (net.Conn, error)
	Record func(traffic.Flow)
	Alert  func(c Conn, alert uint8)
	Closed func(c Conn)
	// Upstream hears of a server that refused the connection opened in the app's place.
	Upstream func(c Conn)
	Self     func(dst string) bool
	Log      *slog.Logger
	Timeout  time.Duration
}

func (p *Proxy) Serve(ln net.Listener) error {
	var wg sync.WaitGroup
	var mu sync.Mutex
	live := map[net.Conn]struct{}{}
	for {
		c, err := ln.Accept()
		if err != nil {
			mu.Lock()
			for x := range live {
				_ = x.Close()
			}
			mu.Unlock()
			wg.Wait()
			return err
		}
		mu.Lock()
		live[c] = struct{}{}
		mu.Unlock()
		wg.Go(func() {
			defer func() {
				mu.Lock()
				delete(live, c)
				mu.Unlock()
			}()
			defer p.survive()
			p.handle(c)
		})
	}
}

// survive ends one connection where the whole process would end: the proxy carries every app of the phone.
func (p *Proxy) survive() {
	if r := recover(); r != nil && p.Log != nil {
		p.Log.Error("a connection of the proxy ended in a panic", "stack", string(debug.Stack()))
	}
}

type peeked struct {
	net.Conn
	r io.Reader
}

func (c *peeked) Read(b []byte) (int, error) { return c.r.Read(b) }

func (p *Proxy) dial(ctx context.Context, addr string) (net.Conn, error) {
	if p.Dial != nil {
		return p.Dial(ctx, addr)
	}
	d := net.Dialer{Timeout: 10 * time.Second}
	return d.DialContext(ctx, "tcp", addr)
}

func (p *Proxy) timeout() time.Duration {
	if p.Timeout > 0 {
		return p.Timeout
	}
	return 30 * time.Second
}

func (p *Proxy) handle(raw net.Conn) {
	defer func() { _ = raw.Close() }()
	dst, err := p.OrigDst(raw)
	if err != nil || (p.Self != nil && p.Self(dst)) {
		return
	}
	c := Conn{Dst: dst, UID: -1}
	if p.Owner != nil {
		o := p.Owner(raw)
		c.UID, c.Package, c.Decrypting = o.UID, o.Package, o.Decrypting
	}
	_ = raw.SetReadDeadline(time.Now().Add(p.timeout()))
	br := bufio.NewReaderSize(raw, 16*1024+5)
	hello, herr := peekHello(br)
	_ = raw.SetReadDeadline(time.Time{})
	client := &peeked{Conn: raw, r: br}
	flow := traffic.Flow{UID: c.UID, Package: c.Package, Dst: dst, Start: time.Now()}
	if herr == nil {
		c.Host, c.ALPN = hello.SNI, hello.ALPN
	}
	flow.Host = c.Host
	if flow.Host == "" {
		flow.Host, _, _ = net.SplitHostPort(dst)
	}
	d := traffic.Decision{Reason: "plain"}
	if herr == nil {
		d = p.Decide(c)
	}
	var leaf *tls.Certificate
	if d.Decrypt = d.Decrypt && p.CA != nil; d.Decrypt {
		if leaf, d.Reason, err = p.prepare(c, d.Reason); err != nil {
			flow.Reason, flow.Decrypted, flow.Error = d.Reason, true, "leaf"
			p.finish(&flow)
			return
		}
	}
	flow.Reason = d.Reason
	if leaf == nil {
		p.splice(client, &flow)
		return
	}
	flow.Decrypted = true
	p.intercept(client, c, leaf, &flow)
}

const (
	ReasonProtocol = "protocol"
	ReasonName     = "name"
	ReasonBusy     = "busy"
)

// prepare returns the certificate for the app, or none and the reason why the connection has to pass through.
func (p *Proxy) prepare(c Conn, reason string) (*tls.Certificate, string, error) {
	if len(c.ALPN) > 0 && !slices.Contains(c.ALPN, "http/1.1") {
		return nil, ReasonProtocol, nil
	}
	leaf, err := p.CA.Leaf(c.name())
	if errors.Is(err, traffic.ErrCA) {
		return nil, ReasonName, nil
	}
	if err != nil {
		return nil, reason, err
	}
	if p.Slot != nil && !p.Slot() {
		return nil, ReasonBusy, nil
	}
	return leaf, reason, nil
}

func (c Conn) name() string {
	if c.Host != "" {
		return c.Host
	}
	h, _, _ := net.SplitHostPort(c.Dst)
	return h
}

func peekHello(br *bufio.Reader) (traffic.Hello, error) {
	head, err := br.Peek(5)
	if err != nil {
		return traffic.Hello{}, err
	}
	if head[0] != 0x16 {
		return traffic.Hello{}, traffic.ErrNotTLS
	}
	n := int(head[3])<<8 | int(head[4])
	if n > 16*1024 {
		return traffic.Hello{}, traffic.ErrNotTLS
	}
	rec, err := br.Peek(5 + n)
	if err != nil {
		return traffic.Hello{}, err
	}
	return traffic.ParseClientHello(rec)
}

func (p *Proxy) finish(f *traffic.Flow) {
	f.Duration = time.Since(f.Start)
	if p.Record != nil {
		p.Record(*f)
	}
}

const copyBuffer = 16 << 10

var buffers = sync.Pool{New: func() any { return new([copyBuffer]byte) }}

func Copy(dst io.Writer, src io.Reader) (int64, error) {
	b, _ := buffers.Get().(*[copyBuffer]byte)
	defer buffers.Put(b)
	return io.CopyBuffer(struct{ io.Writer }{dst}, struct{ io.Reader }{src}, b[:])
}

func pipe(a, b net.Conn) (up, down int64) {
	var wg sync.WaitGroup
	wg.Go(func() {
		defer func() {
			if recover() != nil {
				_, _ = a.Close(), b.Close()
			}
		}()
		up, _ = Copy(b, a)
		if cw, ok := b.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
	})
	down, _ = Copy(a, b)
	_ = a.SetReadDeadline(time.Now())
	wg.Wait()
	return up, down
}

func (p *Proxy) splice(client net.Conn, f *traffic.Flow) {
	ctx, cancel := context.WithTimeout(context.Background(), p.timeout())
	up, err := p.dial(ctx, f.Dst)
	cancel()
	if err != nil {
		f.Error = "dial"
		p.finish(f)
		return
	}
	defer func() { _ = up.Close() }()
	f.ReqSize, f.RespSize = pipe(client, up)
	p.finish(f)
}

var alertNames = map[string]uint8{
	"bad certificate":               42,
	"unsupported certificate":       43,
	"revoked certificate":           44,
	"expired certificate":           45,
	"unknown certificate":           46,
	"unknown certificate authority": 48,
}

func clientAlert(err error) (uint8, bool) {
	_, name, found := strings.Cut(err.Error(), "remote error: tls: ")
	if !found {
		return 0, false
	}
	a, ok := alertNames[name]
	return a, ok
}

// refusedUpstream tells a TLS refusal from a broken connection: resets, timeouts and hang-ups happen for many reasons.
func refusedUpstream(err error) bool {
	if _, ok := errors.AsType[tls.RecordHeaderError](err); ok {
		return false
	}
	s := err.Error()
	return strings.HasPrefix(s, "tls: ") || strings.HasPrefix(s, "remote error: tls: ")
}

func (p *Proxy) refused(c Conn) {
	if p.Upstream != nil {
		p.Upstream(c)
	}
}

func (p *Proxy) intercept(client net.Conn, c Conn, leaf *tls.Certificate, f *traffic.Flow) {
	ts := tls.Server(client, &tls.Config{Certificates: []tls.Certificate{*leaf}, NextProtos: []string{"http/1.1"}, MinVersion: tls.VersionTLS12})
	hctx, cancel := context.WithTimeout(context.Background(), p.timeout())
	err := ts.HandshakeContext(hctx)
	cancel()
	if err != nil {
		if a, ok := clientAlert(err); ok && p.Alert != nil {
			p.Alert(c, a)
		}
		f.Error = "client-handshake"
		p.finish(f)
		return
	}
	hs := time.Now()
	first := watchFirst(ts)
	defer func() {
		if f.Error == "" && first.silent(hs) {
			f.Error = "client-closed"
			if p.Closed != nil {
				p.Closed(c)
			}
			p.finish(f)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), p.timeout())
	raw, err := p.dial(ctx, c.Dst)
	if err != nil {
		cancel()
		f.Error = "dial"
		p.finish(f)
		return
	}
	us := tls.Client(raw, &tls.Config{ServerName: c.name(), RootCAs: p.Roots, NextProtos: []string{"http/1.1"}, MinVersion: tls.VersionTLS12})
	err = us.HandshakeContext(ctx)
	cancel()
	if err != nil {
		_ = raw.Close()
		if refusedUpstream(err) {
			p.refused(c)
		}
		f.Error = "upstream-handshake"
		p.finish(f)
		return
	}
	defer func() { _ = us.Close() }()
	p.http(first, us, c, *f)
}

const silentClose = 2 * time.Second

type firstRead struct {
	net.Conn
	done chan struct{}
	buf  []byte
	got  int
	err  error
	told bool
	at   time.Time
}

func watchFirst(c net.Conn) *firstRead {
	r := &firstRead{Conn: c, done: make(chan struct{})}
	go func() {
		defer close(r.done)
		defer func() {
			if recover() != nil {
				r.err, r.at = io.ErrUnexpectedEOF, time.Now()
			}
		}()
		b := make([]byte, 4096)
		n, err := c.Read(b)
		r.buf, r.got, r.err, r.at = b[:n], n, err, time.Now()
	}()
	return r
}

func (r *firstRead) Read(b []byte) (int, error) {
	<-r.done
	if len(r.buf) > 0 {
		n := copy(b, r.buf)
		r.buf = r.buf[n:]
		return n, nil
	}
	if r.err != nil && !r.told {
		r.told = true
		return 0, r.err
	}
	return r.Conn.Read(b)
}

func (r *firstRead) silent(hs time.Time) bool {
	select {
	case <-r.done:
	default:
		return false
	}
	var ne net.Error
	if r.got > 0 || r.err == nil || errors.As(r.err, &ne) && ne.Timeout() {
		return false
	}
	return r.at.Sub(hs) < silentClose
}

type capture struct {
	buf   bytes.Buffer
	total int64
}

func (c *capture) Write(b []byte) (int, error) {
	c.total += int64(len(b))
	if room := traffic.BodyCap + 1 - c.buf.Len(); room > 0 {
		c.buf.Write(b[:min(room, len(b))])
	}
	return len(b), nil
}

func headers(h http.Header) map[string]string {
	out := make(map[string]string, len(h))
	for k, v := range h {
		out[k] = strings.Join(v, ", ")
	}
	return out
}

const (
	maxHeader = 64 << 10
	writeSize = 32 << 10
)

// eager sends what is buffered before a read that may wait, so a stream reaches the app as it comes. The writer must not
// read from it by itself (bufio.Writer.ReadFrom), since a flush in the middle of that would lose bytes.
type eager struct {
	r   io.Reader
	out *bufio.Writer
}

func (e eager) Read(b []byte) (int, error) {
	if err := e.out.Flush(); err != nil {
		return 0, err
	}
	return e.r.Read(b)
}

var errHeader = errors.New("mitm: header too large")

type headReader struct {
	r    io.Reader
	head bool
	left int
}

func (h *headReader) begin(buffered int) { h.head, h.left = true, maxHeader-buffered }

func (h *headReader) end() bool {
	h.head = false
	return h.left > 0
}

func (h *headReader) Read(b []byte) (int, error) {
	if !h.head {
		return h.r.Read(b)
	}
	if h.left <= 0 {
		return 0, errHeader
	}
	n, err := h.r.Read(b[:min(len(b), h.left)])
	h.left -= n
	return n, err
}

func (h *headReader) fail(code string) string {
	if h.end() {
		return code
	}
	return "header-size"
}

func (p *Proxy) http(client, up net.Conn, c Conn, base traffic.Flow) {
	out := bufio.NewWriterSize(client, writeSize)
	ch, uh := &headReader{r: client}, &headReader{r: eager{up, out}}
	cr, ur := bufio.NewReader(ch), bufio.NewReader(uh)
	for {
		f := base
		f.Start = time.Now()
		_ = client.SetReadDeadline(time.Now().Add(2 * time.Minute))
		ch.begin(cr.Buffered())
		req, err := http.ReadRequest(cr)
		if err != nil {
			if f.Error = ch.fail(""); f.Error != "" {
				_, _ = io.WriteString(client, "HTTP/1.1 431 Request Header Fields Too Large\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
				p.finish(&f)
			}
			return
		}
		ch.end()
		_ = client.SetReadDeadline(time.Time{})
		f.Method, f.URL = req.Method, "https://"+req.Host+req.URL.RequestURI()
		f.ReqHead = headers(req.Header)
		uh.begin(ur.Buffered())
		sent := p.send(req, up)
		resp, wanted, err := response(out, ur, req)
		if err != nil {
			if strings.HasSuffix(err.Error(), "tls: certificate required") {
				p.refused(c)
			}
			f.Error = uh.fail("upstream-read")
			if serr := sent.end(client, up, true, 0); serr != nil && !errors.Is(serr, errCut) && f.Error == "upstream-read" {
				f.Error = "upstream-write"
			}
			p.finish(&f)
			return
		}
		uh.end()
		var respBody capture
		resp.Body = struct {
			io.Reader
			io.Closer
		}{io.TeeReader(resp.Body, &respBody), resp.Body}
		f.Status, f.RespHead = resp.StatusCode, headers(resp.Header)
		switching := resp.StatusCode == http.StatusSwitchingProtocols
		refused := !switching && !wanted && sent.asked(req)
		if refused {
			resp.Close = true
			resp.Header.Del("Connection")
		}
		werr := errors.Join(resp.Write(struct{ io.Writer }{out}), out.Flush())
		_ = resp.Body.Close()
		serr := sent.end(client, up, werr != nil || refused, p.timeout())
		f.ReqBody, f.ReqSize = sent.kept.buf.Bytes(), sent.kept.total
		f.RespBody, f.RespSize = respBody.buf.Bytes(), respBody.total
		p.finish(&f)
		if werr != nil || serr != nil {
			return
		}
		if switching {
			pipe(&peeked{Conn: client, r: cr}, &peeked{Conn: up, r: ur})
			return
		}
		if req.Close || resp.Close {
			return
		}
	}
}
