package exitstest_test

import (
	"net"
	"testing"

	"github.com/popcan-app/popcan/internal/exits/exitstest"
)

func TestEchoServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	exitstest.EchoServer(t, ln)
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	exitstest.Echo(t, c)
}
