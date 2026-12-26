package fence

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type rig struct {
	at    map[string]string
	ready chan int
	ended chan error
	cut   func()
}

func listenAny(t *testing.T) net.Listener {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln
}

func start(t *testing.T, e Ends, readyURL string) *rig {
	t.Helper()
	r := &rig{at: map[string]string{}, ready: make(chan int, 16), ended: make(chan error, 2)}
	e.Ready = func(n int) { r.ready <- n }
	toIn, fromOut := io.Pipe()
	toOut, fromIn := io.Pipe()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	r.cut = func() { _ = fromOut.Close() }
	var wg sync.WaitGroup
	wg.Add(len(listens))
	var mu sync.Mutex
	listeners := map[string]net.Listener{}
	for name := range listens {
		listeners[name] = listenAny(t)
	}
	go func() {
		r.ended <- inside(ctx, toIn, fromIn, func(name string) (net.Listener, error) {
			defer wg.Done()
			mu.Lock()
			defer mu.Unlock()
			r.at[name] = listeners[name].Addr().String()
			return listeners[name], nil
		}, readyURL)
	}()
	go func() {
		r.ended <- Outside(ctx, struct {
			io.Reader
			io.Writer
			io.Closer
		}{toOut, fromOut, closers{toOut, fromOut}}, e)
	}()
	wg.Wait()
	return r
}

type closers []io.Closer

func (c closers) Close() error {
	for _, x := range c {
		_ = x.Close()
	}
	return nil
}

func dial(t *testing.T, at string) net.Conn {
	t.Helper()
	c, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", at)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.SetDeadline(time.Now().Add(20 * time.Second))
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func echo(t *testing.T) string {
	t.Helper()
	ln := listenAny(t)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				_, _ = io.Copy(c, c)
				_ = c.Close()
			}()
		}
	}()
	return ln.Addr().String()
}

func TestTheHelperReachesTheThreePorts(t *testing.T) {
	t.Parallel()
	site := func(name string) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, name+" "+r.Host) }))
		t.Cleanup(s.Close)
		return s.Listener.Addr().String()
	}
	r := start(t, Ends{Panel: site("panel"), Pages: site("pages"), Apps: site("apps")}, "http://127.0.0.1:1/ready")
	for _, name := range []string{Panel, Pages, Apps} {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+r.at[name]+"/", nil)
		req.Host = "panel.example.com"
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if string(b) != name+" panel.example.com" {
			t.Fatalf("%s answers %q", name, b)
		}
	}
}

func TestStreamsRunBothWaysAndEndApart(t *testing.T) {
	t.Parallel()
	r := start(t, Ends{Panel: echo(t)}, "http://127.0.0.1:1/ready")
	idle := dial(t, r.at[Panel])
	sent := bytes.Repeat([]byte("0123456789abcdef"), 128<<10)
	var wg sync.WaitGroup
	for range 4 {
		c := dial(t, r.at[Panel])
		wg.Go(func() {
			_, _ = c.Write(sent)
			_ = c.(*net.TCPConn).CloseWrite()
		})
		wg.Go(func() {
			if got, err := io.ReadAll(c); err != nil || !bytes.Equal(got, sent) {
				t.Errorf("%d of %d bytes came back: %v", len(got), len(sent), err)
			}
		})
	}
	wg.Wait()
	b := make([]byte, 4)
	if _, err := idle.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(idle, b); err != nil || string(b) != "ping" {
		t.Fatalf("the open connection: %q %v", b, err)
	}
}

func TestTheEdgeIsNamedByTheServerAlone(t *testing.T) {
	t.Parallel()
	far := echo(t)
	asked := make(chan string, 2)
	r := start(t, Ends{dial: func(ctx context.Context, address string) (net.Conn, error) {
		asked <- address
		return (&net.Dialer{}).DialContext(ctx, "tcp", far)
	}}, "http://127.0.0.1:1/ready")
	for _, name := range []string{EdgeA, EdgeB} {
		c := dial(t, r.at[name])
		_, _ = c.Write([]byte("hi"))
		b := make([]byte, 2)
		if _, err := io.ReadFull(c, b); err != nil {
			t.Fatal(err)
		}
		if at := <-asked; at != edges[name] || !strings.HasSuffix(at, ".argotunnel.com:7844") {
			t.Fatalf("%s goes to %s", name, at)
		}
	}
}

func TestNothingElseCanBeOpened(t *testing.T) {
	t.Parallel()
	e := Ends{Panel: "127.0.0.1:1", dial: func(context.Context, string) (net.Conn, error) { t.Error("dialled"); return nil, io.EOF }}
	for _, end := range []string{"", Pages, Apps, "192.168.1.1:80", "127.0.0.1:22", "edge", "region1.v2.argotunnel.com:7844", "api", "../panel"} {
		if _, err := e.connect(t.Context(), end); err != ErrRefused { //nolint:errorlint // the very value
			t.Errorf("%q: %v", end, err)
		}
	}
	r := start(t, Ends{hc: http.DefaultClient, api: "http://127.0.0.1:1"}, "http://127.0.0.1:1/ready")
	for _, line := range []string{"GET /v1/bootstrap", "POST /v1/root-ca", "GET /client/v4/zones", "POST /open/panel", "GET /v1/root-ca/../../open/panel"} {
		c := dial(t, r.at[api])
		_, _ = io.WriteString(c, line+" HTTP/1.1\r\nHost: x\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		res, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode < 300 || res.StatusCode == http.StatusBadGateway {
			t.Errorf("%s: %d", line, res.StatusCode)
		}
	}
}

func TestTheHelpersQuestionsReachCloudflare(t *testing.T) {
	t.Parallel()
	cf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path == "/v1/root-ca" {
			_, _ = w.Write(bytes.Repeat([]byte("x"), apiBytes+1))
			return
		}
		w.WriteHeader(http.StatusTeapot)
		_, _ = io.WriteString(w, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization")+" "+r.Header.Get("X-Other")+string(b))
	}))
	t.Cleanup(cf.Close)
	r := start(t, Ends{hc: cf.Client(), api: cf.URL}, "http://127.0.0.1:1/ready")
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+r.at[api]+"/v1/bootstrap", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer k")
	req.Header.Set("X-Other", "secret")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusTeapot || string(b) != "POST /v1/bootstrap Bearer k {}" {
		t.Fatalf("%d %q", res.StatusCode, b)
	}
	req, _ = http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+r.at[api]+"/v1/root-ca", nil)
	if res, err = http.DefaultClient.Do(req); err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusBadGateway {
		t.Fatalf("an answer without end: %d", res.StatusCode)
	}
}

func TestReadinessAndTheEnd(t *testing.T) {
	t.Parallel()
	health := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"status":503,"readyConnections":2,"connectorId":"x"}`)
	}))
	t.Cleanup(health.Close)
	r := start(t, Ends{}, health.URL)
	for _, want := range []int{0, 2} {
		select {
		case n := <-r.ready:
			if n != want {
				t.Fatalf("%d connections, not %d", n, want)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("no word of the helper")
		}
	}
	r.cut()
	for range 2 {
		select {
		case err := <-r.ended:
			if err != ErrEnded { //nolint:errorlint // the very value
				t.Fatal(err)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("a side goes on after the link ended")
		}
	}
}

func TestBadWordsOfTheHelperCountAsNothing(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{"text": "hello", "negative": `{"readyConnections":-1}`, "huge": `{"readyConnections":99999999999}`} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }))
		if n := connections(t.Context(), s.Client(), s.URL); n != 0 {
			t.Errorf("%s: %d", name, n)
		}
		s.Close()
	}
}
