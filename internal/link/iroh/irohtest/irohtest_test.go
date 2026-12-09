package irohtest

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
)

func dial(t *testing.T, r *Relay, line string) (*net.TCPConn, *bufio.Reader) {
	t.Helper()
	c, err := net.Dial("tcp", r.ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	_, _ = fmt.Fprintln(c, line)
	return c.(*net.TCPConn), bufio.NewReader(c)
}

func TestRelayPairsByEndpointAndALPN(t *testing.T) {
	r, err := NewRelay()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	in, inr := dial(t, r, "WAIT bb popcan/mesh/1")
	_, wrong := dial(t, r, "DIAL aa bb popcan/join/1")
	out, outr := dial(t, r, "DIAL aa bb popcan/mesh/1")
	if l, _ := outr.ReadString('\n'); l != "OK\n" {
		t.Fatalf("dial answer %q", l)
	}
	if l, _ := inr.ReadString('\n'); l != "GO aa\n" {
		t.Fatalf("accept answer %q", l)
	}
	_, _ = io.WriteString(out, "ping")
	_ = out.CloseWrite()
	if b, _ := io.ReadAll(inr); string(b) != "ping" {
		t.Fatalf("got %q", b)
	}
	_, _ = io.WriteString(in, "pong")
	_ = in.CloseWrite()
	if b, _ := io.ReadAll(outr); string(b) != "pong" {
		t.Fatalf("got %q", b)
	}
	if l, _ := wrong.ReadString('\n'); l != "NO\n" {
		t.Fatalf("other ALPN answered %q", l)
	}
	if r.Dials() != 2 || !strings.HasPrefix(r.URL(), "https://127.0.0.1:") {
		t.Fatalf("%d dials, %s", r.Dials(), r.URL())
	}
}
