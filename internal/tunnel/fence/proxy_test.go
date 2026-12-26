package fence

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

type proxyRig struct {
	at      string
	hc      *http.Client
	inside  chan error
	outside chan error
	cut     func()
	dialled atomic.Int32
}

func startProxy(t *testing.T, a Addresses) *proxyRig {
	t.Helper()
	r := &proxyRig{inside: make(chan error, 1), outside: make(chan error, 1)}
	dial := a.Dial
	if dial == nil {
		dial = func(ctx context.Context, address string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", address)
		}
	}
	a.Dial = func(ctx context.Context, address string) (net.Conn, error) {
		r.dialled.Add(1)
		return dial(ctx, address)
	}
	up := make(chan struct{})
	a.Ready = func() { close(up) }
	toIn, fromOut := io.Pipe()
	toOut, fromIn := io.Pipe()
	r.cut = func() { _ = fromOut.Close() }
	ln := listenAny(t)
	r.at = ln.Addr().String()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	go func() { r.inside <- proxy(ctx, toIn, fromIn, ln) }()
	go func() {
		r.outside <- a.Serve(ctx, struct {
			io.Reader
			io.Writer
			io.Closer
		}{toOut, fromOut, closers{toOut, fromOut}})
	}()
	<-up
	tr := &http.Transport{Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: r.at}), TLSClientConfig: &tls.Config{InsecureSkipVerify: true}} //nolint:gosec // the test's own server
	t.Cleanup(tr.CloseIdleConnections)
	r.hc = &http.Client{Transport: tr}
	return r
}

func echoBody(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	_, _ = io.WriteString(w, r.Method+" "+r.Host+" "+r.Header.Get("X-Forwarded-For")+" "+string(b))
}

func TestTheProxyReachesItsAddressesAndNoOther(t *testing.T) {
	t.Parallel()
	place, plain := httptest.NewTLSServer(http.HandlerFunc(echoBody)), httptest.NewServer(http.HandlerFunc(echoBody))
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("reached") }))
	for _, s := range []*httptest.Server{place, plain, other} {
		t.Cleanup(s.Close)
	}
	r := startProxy(t, Addresses{Allowed: []string{place.Listener.Addr().String(), "PLACE.example:80"}, Dial: func(ctx context.Context, address string) (net.Conn, error) {
		if address == "place.example:80" {
			address = plain.Listener.Addr().String()
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", address)
	}})
	big := strings.Repeat("x", 3<<20)
	for _, at := range []string{place.URL, "http://place.example"} {
		for range 2 {
			res, err := r.hc.Post(at+"/a", "text/plain", strings.NewReader(big))
			if err != nil {
				t.Fatal(err)
			}
			b, err := io.ReadAll(res.Body)
			_ = res.Body.Close()
			want := "POST " + strings.TrimPrefix(strings.TrimPrefix(at, "https://"), "http://") + "  " + big
			if err != nil || string(b) != want {
				t.Fatalf("%s: %d bytes, %v", at, len(b), err)
			}
		}
	}
	before := r.dialled.Load()
	host, port, _ := net.SplitHostPort(place.Listener.Addr().String())
	for _, line := range []string{
		"CONNECT " + other.Listener.Addr().String(), "CONNECT " + host + ":22", "CONNECT " + host, "CONNECT localhost:" + port, "CONNECT place.example:443", "CONNECT :80",
		"GET " + other.URL + "/", "GET https://" + host + ":" + port + "/", "GET /", "GET http://place.example:81/", "GET ftp://place.example/",
	} {
		c := dial(t, r.at)
		h := "x"
		if m, at, _ := strings.Cut(line, " "); m == "CONNECT" {
			h = at
		}
		_, _ = io.WriteString(c, line+" HTTP/1.1\r\nHost: "+h+"\r\nConnection: close\r\n\r\n")
		res, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil {
			t.Fatal(line, err)
		}
		_ = res.Body.Close()
		if res.StatusCode < 400 {
			t.Errorf("%s: %d", line, res.StatusCode)
		}
	}
	if r.dialled.Load() != before {
		t.Error("something else was dialled")
	}
	r.cut()
	for _, c := range []chan error{r.inside, r.outside} {
		if err := <-c; !errors.Is(err, ErrEnded) {
			t.Error(err)
		}
	}
}

func TestTheProxyKeepsToTheHomeNetworkAndTheInternet(t *testing.T) {
	t.Parallel()
	here := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("reached") }))
	t.Cleanup(here.Close)
	at := here.Listener.Addr().String()
	a := Addresses{Allowed: []string{at, "169.254.169.254:80"}, Away: time.Hour}
	toIn, fromOut := io.Pipe()
	toOut, fromIn := io.Pipe()
	ln := listenAny(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() { _ = proxy(ctx, toIn, fromIn, ln) }()
	go func() {
		_ = a.Serve(ctx, struct {
			io.Reader
			io.Writer
			io.Closer
		}{toOut, fromOut, closers{toOut, fromOut}})
	}()
	for _, to := range a.Allowed {
		c := dial(t, ln.Addr().String())
		_, _ = io.WriteString(c, "CONNECT "+to+" HTTP/1.1\r\nHost: "+to+"\r\n\r\n")
		res, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusBadGateway {
			t.Error(to, res.StatusCode)
		}
	}
}

func TestAPlaceThatIsAwayEndsTheWork(t *testing.T) {
	t.Parallel()
	const at = "place.example:443"
	r := startProxy(t, Addresses{Allowed: []string{at}, Away: 50 * time.Millisecond, Dial: func(context.Context, string) (net.Conn, error) { return nil, io.EOF }})
	if _, err := r.hc.Get("https://" + at); err == nil {
		t.Fatal("answered")
	}
	if err := <-r.outside; !errors.Is(err, ErrAway) {
		t.Fatal(err)
	}
	if err := <-r.inside; !errors.Is(err, ErrEnded) {
		t.Fatal(err)
	}
}

func TestSilence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var ended atomic.Bool
		s := &silence{limit: time.Minute, end: func() { ended.Store(true) }}
		a, b := net.Pipe()
		defer b.Close()
		c := heard{a, s}
		defer c.Close()
		go func() { _, _ = io.Copy(io.Discard, b) }()
		s.begin()
		time.Sleep(50 * time.Second)
		s.begin()
		_, _ = c.Write([]byte("x"))
		time.Sleep(time.Hour)
		if ended.Load() {
			t.Fatal("ended while bytes moved")
		}
		s.begin()
		time.Sleep(59 * time.Second)
		s.begin()
		if synctest.Wait(); ended.Load() {
			t.Fatal("too early")
		}
		time.Sleep(time.Second)
		if synctest.Wait(); !ended.Load() {
			t.Fatal("a later try starts the minute again")
		}
	})
}
