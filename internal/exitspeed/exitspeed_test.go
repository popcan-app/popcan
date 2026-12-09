package exitspeed

import (
	"context"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/popcan-app/popcan/internal/exits"
)

var (
	resolver = netip.MustParseAddr("192.0.2.53")
	testHost = netip.MustParseAddr("192.0.2.10")
)

type world struct {
	srv   *httptest.Server
	dns   net.Listener
	names map[string]netip.Addr
	roots *x509.CertPool

	chunk, stall int
	cutPhases    bool
	phases       atomic.Int32
	read         atomic.Int64
	arrived      chan struct{}
	arrivedOnce  sync.Once
	upReached    chan struct{}
	fired        chan struct{}
	received     atomic.Int64

	mu    sync.Mutex
	dials []string
}

func newWorld(t *testing.T, chunk, stall int) *world {
	t.Helper()
	w := &world{
		names: map[string]netip.Addr{"speed.example.com": testHost}, chunk: chunk, stall: stall,
		arrived: make(chan struct{}), upReached: make(chan struct{}, 1), fired: make(chan struct{}),
	}
	w.srv = httptest.NewUnstartedServer(http.HandlerFunc(w.serve))
	w.srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	w.srv.StartTLS()
	t.Cleanup(w.srv.Close)
	w.roots = x509.NewCertPool()
	w.roots.AddCert(w.srv.Certificate())
	var err error
	if w.dns, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.dns.Close() })
	go w.serveDNS()
	return w
}

func (w *world) serve(rw http.ResponseWriter, r *http.Request) {
	buf := make([]byte, w.chunk)
	switch r.URL.Path {
	case "/down":
		for i := 0; ; i++ {
			if w.stall > 0 && i == w.stall {
				<-r.Context().Done()
				return
			}
			if _, err := rw.Write(buf); err != nil {
				return
			}
			if f, ok := rw.(http.Flusher); ok {
				f.Flush()
			}
		}
	case "/up":
		signalled := false
		for {
			n, err := r.Body.Read(buf)
			w.received.Add(int64(n))
			if err != nil {
				if !errors.Is(err, io.EOF) {
					return
				}
				break
			}
			if w.stall > 0 && !signalled && w.received.Load() >= int64(w.stall*w.chunk) {
				signalled = true
				w.upReached <- struct{}{}
				select {
				case <-w.fired:
				case <-r.Context().Done():
					return
				}
			}
		}
		rw.WriteHeader(http.StatusOK)
	case "/moved":
		http.Redirect(rw, r, "/down", http.StatusFound)
	default:
		http.NotFound(rw, r)
	}
}

func (w *world) after(phase time.Duration) func(time.Duration, func()) func() bool {
	return func(d time.Duration, f func()) func() bool {
		stopped := make(chan struct{})
		var once sync.Once
		stop := func() bool { once.Do(func() { close(stopped) }); return true }
		if !w.cutPhases || d != phase {
			return stop
		}
		wait, upload := w.arrived, w.phases.Add(1) == 2
		if upload {
			wait = w.upReached
		}
		go func() {
			select {
			case <-wait:
				f()
				if upload {
					close(w.fired)
				}
			case <-stopped:
			}
		}()
		return stop
	}
}

type countConn struct {
	net.Conn
	w *world
}

func (c countConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if c.w.stall > 0 && c.w.read.Add(int64(n)) >= int64(c.w.stall*c.w.chunk) {
		c.w.arrivedOnce.Do(func() { close(c.w.arrived) })
	}
	return n, err
}

func (w *world) serveDNS() {
	for {
		c, err := w.dns.Accept()
		if err != nil {
			return
		}
		go func() {
			defer c.Close()
			var hdr [2]byte
			if _, err := io.ReadFull(c, hdr[:]); err != nil {
				return
			}
			msg := make([]byte, binary.BigEndian.Uint16(hdr[:]))
			if _, err := io.ReadFull(c, msg); err != nil {
				return
			}
			var p dnsmessage.Parser
			h, err := p.Start(msg)
			if err != nil {
				return
			}
			q, err := p.Question()
			if err != nil {
				return
			}
			name := q.Name.String()
			addr, ok := w.names[name[:len(name)-1]]
			rh := dnsmessage.Header{ID: h.ID, Response: true, RecursionAvailable: true}
			if !ok {
				rh.RCode = dnsmessage.RCodeNameError
			}
			b := dnsmessage.NewBuilder(nil, rh)
			_ = b.StartQuestions()
			_ = b.Question(q)
			_ = b.StartAnswers()
			if ok && q.Type == dnsmessage.TypeA && addr.Is4() {
				_ = b.AResource(dnsmessage.ResourceHeader{Name: q.Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 60}, dnsmessage.AResource{A: addr.As4()})
			}
			out, err := b.Finish()
			if err != nil {
				return
			}
			_, _ = c.Write(append([]byte{byte(len(out) >> 8), byte(len(out))}, out...))
		}()
	}
}

func (w *world) dial(down bool) Dialer {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		w.mu.Lock()
		w.dials = append(w.dials, network+" "+addr)
		w.mu.Unlock()
		if down {
			return nil, exits.ErrDown
		}
		ap, err := netip.ParseAddrPort(addr)
		if err != nil {
			return nil, errors.New("not an ip literal")
		}
		var to string
		switch {
		case ap.Addr() == resolver && ap.Port() == 53:
			to = w.dns.Addr().String()
		case ap.Addr() == testHost && ap.Port() == 443:
			to = w.srv.Listener.Addr().String()
		default:
			return nil, errors.New("unreachable")
		}
		var d net.Dialer
		c, err := d.DialContext(ctx, "tcp", to)
		if err != nil || ap.Port() != 443 {
			return c, err
		}
		return countConn{c, w}, nil
	}
}

func (w *world) opts(down bool) Options {
	return Options{
		Dial:      w.dial(down),
		Resolvers: []netip.Addr{resolver},
		Download:  "https://speed.example.com/down",
		Upload:    "https://speed.example.com/up",
		Roots:     w.roots,
		PhaseTime: PhaseTime,
		AfterFunc: w.after(PhaseTime),
	}
}

func TestMeasuresThroughTheExitOnly(t *testing.T) {
	w := newWorld(t, 32<<10, 0)
	o := w.opts(false)
	o.DownloadBytes, o.UploadBytes = 512<<10, 256<<10
	res, err := Run(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if res.DownloadBytes != 512<<10 || res.UploadBytes != 256<<10 || res.DownloadBps <= 0 || res.UploadBps <= 0 || res.DownloadMs <= 0 || res.UploadMs <= 0 {
		t.Fatalf("%+v", res)
	}
	if res.DownloadBps != res.DownloadBytes*8000/res.DownloadMs {
		t.Fatalf("rate %+v", res)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, d := range w.dials {
		if d != "tcp 192.0.2.53:53" && d != "tcp 192.0.2.10:443" {
			t.Fatalf("dialed %q", d)
		}
	}
	if !slices.Contains(w.dials, "tcp 192.0.2.53:53") {
		t.Fatal("the name was not resolved through the exit", w.dials)
	}
}

func TestPhasesAreCut(t *testing.T) {
	w := newWorld(t, 4<<10, 16)
	w.cutPhases = true
	o := w.opts(false)
	o.PhaseTime = 3 * time.Second
	o.AfterFunc = w.after(o.PhaseTime)
	res, err := Run(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if res.DownloadBytes <= 0 || res.DownloadBytes > 64<<10 || res.DownloadBps <= 0 {
		t.Fatalf("download %+v", res)
	}
	if res.UploadBytes <= 0 || res.UploadBytes >= MaxUpload || res.UploadBps <= 0 {
		t.Fatalf("upload %+v", res)
	}
	if got := w.received.Load(); res.UploadBytes != got {
		t.Fatalf("reported %d bytes sent, the server received %d", res.UploadBytes, got)
	}
}

func TestCancel(t *testing.T) {
	w := newWorld(t, 4<<10, 16)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-w.arrived
		cancel()
	}()
	if _, err := Run(ctx, w.opts(false)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestWithoutUpload(t *testing.T) {
	w := newWorld(t, 32<<10, 0)
	o := w.opts(false)
	o.Upload, o.DownloadBytes = "", 1<<20
	res, err := Run(context.Background(), o)
	if err != nil || res.UploadBps != 0 || res.UploadBytes != 0 || res.DownloadBytes != 1<<20 {
		t.Fatal(res, err)
	}
}

func TestFailures(t *testing.T) {
	w := newWorld(t, 32<<10, 0)
	cases := map[string]struct {
		edit func(*Options)
		want error
	}{
		"exit down":     {func(o *Options) { o.Dial = w.dial(true) }, exits.ErrDown},
		"unknown name":  {func(o *Options) { o.Download = "https://nowhere.example.com/down" }, ErrResolve},
		"not found":     {func(o *Options) { o.Download = "https://speed.example.com/missing" }, ErrFailed},
		"redirect":      {func(o *Options) { o.Download = "https://speed.example.com/moved" }, ErrFailed},
		"upload 404":    {func(o *Options) { o.Upload = "https://speed.example.com/missing"; o.DownloadBytes = 1 << 16 }, ErrFailed},
		"untrusted tls": {func(o *Options) { o.Roots = x509.NewCertPool() }, ErrFailed},
		"no dialer":     {func(o *Options) { o.Dial = nil }, ErrFailed},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			o := w.opts(false)
			c.edit(&o)
			if _, err := Run(context.Background(), o); !errors.Is(err, c.want) {
				t.Fatal(err)
			}
		})
	}
}

func TestCheckURL(t *testing.T) {
	for _, ok := range []string{DefaultDownload, DefaultUpload, "http://192.0.2.10:8080/x", "https://[2001:db8::1]/down"} {
		if _, err := CheckURL(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "ftp://speed.example.com/x", "https://user:pw@speed.example.com/x", "https:///x", "https://speed.example.com:0/x", "https://speed.example.com:70000/x", "https://bad_host!.example/x", "mailto:a@example.com", "https://speed.example.com/x#frag", "https://speed.example.com/" + string(make([]byte, maxURL))} {
		if _, err := CheckURL(bad); !errors.Is(err, ErrTarget) {
			t.Errorf("%q accepted", bad)
		}
	}
	if _, err := Run(context.Background(), Options{Dial: func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("never") }, Download: "ftp://x.example"}); !errors.Is(err, ErrTarget) {
		t.Fatal(err)
	}
}

func TestResolverAnswersAreChecked(t *testing.T) {
	w := newWorld(t, 32<<10, 0)
	w.names["loop.example.com"] = netip.MustParseAddr("127.0.0.1")
	o := w.opts(false)
	o.Download = "https://loop.example.com/down"
	if _, err := Run(context.Background(), o); !errors.Is(err, ErrResolve) {
		t.Fatal(err)
	}
	if _, err := o.resolve(context.Background(), "speed.example.com"); err != nil {
		t.Fatal(err)
	}
}

func FuzzCheckURL(f *testing.F) {
	f.Add(DefaultDownload)
	f.Add("https://user@[::1]:0/#x")
	f.Fuzz(func(t *testing.T, raw string) {
		u, err := CheckURL(raw)
		if err != nil {
			return
		}
		if (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Hostname() == "" || len(raw) > maxURL {
			t.Fatal(raw)
		}
	})
}
