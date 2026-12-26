package fence

import (
	"context"
	"io"
	"net"
	"testing"
	"time"
)

func TestVisitorsLeaveRoomForTheEdge(t *testing.T) {
	t.Parallel()
	far := echo(t)
	r := start(t, Ends{Panel: echo(t), Pages: echo(t), Apps: echo(t), dial: func(ctx context.Context, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", far)
	}}, "http://127.0.0.1:1/ready")
	ping := func(name string) bool {
		c := dial(t, r.at[name])
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))
		_, _ = c.Write([]byte("ping"))
		b := make([]byte, 4)
		_, err := io.ReadFull(c, b)
		return err == nil
	}
	for range 520 {
		dial(t, r.at[Panel])
	}
	for _, name := range []string{EdgeA, EdgeB, Pages, Apps} {
		if !ping(name) {
			t.Errorf("%s gets no connection while visitors hold the panel's", name)
		}
	}
}

func TestStalledStreamsNeverCloseTheLink(t *testing.T) {
	t.Parallel()
	held := 0
	for _, n := range slots {
		held += n * streamHeld
	}
	if held > linkHeld {
		t.Fatalf("streams may hold %d bytes, the link takes %d", held, linkHeld)
	}
}
