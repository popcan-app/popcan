package fence

import (
	"context"
	"io"
	"net"
	"testing"
	"time"
)

func TestStalledStreamsDoNotHoldUpTheOthers(t *testing.T) {
	t.Parallel()
	const stalled = 20
	far := make(chan net.Conn, stalled)
	r := start(t, Ends{Panel: echo(t), dial: func(context.Context, string) (net.Conn, error) {
		near, end := net.Pipe()
		far <- end
		return near, nil
	}}, "http://127.0.0.1:1/ready")
	for range stalled {
		c := dial(t, r.at[EdgeA])
		go func() { _, _ = c.Write(make([]byte, 16<<20)) }()
	}
	for range stalled {
		end := <-far
		defer func() { _ = end.Close() }()
	}
	time.Sleep(500 * time.Millisecond)
	c := dial(t, r.at[Panel])
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = c.Write([]byte("ping"))
	b := make([]byte, 4)
	if _, err := io.ReadFull(c, b); err != nil || string(b) != "ping" {
		t.Fatalf("%q %v", b, err)
	}
}
