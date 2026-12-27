package mitm

import (
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/traffic"
)

type brokenConn struct{ net.Conn }

func (brokenConn) Read([]byte) (int, error) { panic("a broken connection") }

func TestAPanicEndsOneConnectionOnly(t *testing.T) {
	var logged strings.Builder
	var mu sync.Mutex
	broken := true
	r := newRig(t, true, func(p *Proxy) {
		decide := p.Decide
		p.Log = slog.New(slog.NewTextHandler(&logged, nil))
		p.Decide = func(c Conn) traffic.Decision {
			mu.Lock()
			defer mu.Unlock()
			if broken {
				broken = false
				panic("what the app sent")
			}
			return decide(c)
		}
	})
	if resp, err := r.client(r.pool).Get("https://shop.example.com/"); err == nil {
		_ = resp.Body.Close()
		t.Fatal("the connection that panicked was answered")
	}
	resp, err := r.client(r.pool).Get("https://shop.example.com/")
	if err != nil {
		t.Fatal("the proxy did not outlive the panic", err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if string(b) != "hello " {
		t.Fatalf("body %q", b)
	}
	if s := logged.String(); !strings.Contains(s, "panic") || strings.Contains(s, "what the app sent") {
		t.Fatalf("log %q", s)
	}
}

func TestAPanicOfASideEndsTheConnection(t *testing.T) {
	a, app := net.Pipe()
	b, server := net.Pipe()
	defer func() { _, _ = app.Close(), server.Close() }()
	pipe(brokenConn{a}, b)
	if _, err := server.Write([]byte("x")); err == nil {
		t.Fatal("the server's side stays open")
	}
	first := watchFirst(brokenConn{app})
	if _, err := first.Read(make([]byte, 1)); err == nil {
		t.Fatal("a broken first read says nothing")
	}
}
