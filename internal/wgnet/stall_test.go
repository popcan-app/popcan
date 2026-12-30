package wgnet

import (
	"fmt"
	"io"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip/stack"
	upstream "gvisor.dev/gvisor/pkg/tcpip/transport/tcp"

	"github.com/popcan-app/popcan/internal/wgnet/tcp"
)

const stalled = 8

// stalls is the version of gVisor that was seen to stall. Another one is measured until its name stands here.
const stalls = "v0.0.0-20250503011706-39ed1f5ac29c"

// timeouts sends size bytes over a line of 14 ms that loses everything for a while, and counts how often the sender
// waited for its timeout. It stops at stalled.
func timeouts(t *testing.T, protocol stack.TransportProtocolFactory, steady bool, cut time.Duration, size int64) uint64 {
	t.Helper()
	var ends [2]*Tun
	for i, addr := range []netip.Addr{left, right} {
		end, err := newTun([]netip.Addr{addr}, 1280, protocol)
		if err != nil {
			t.Fatal(err)
		}
		if steady {
			if err := end.Steady(); err != nil {
				t.Fatal(err)
			}
		}
		ends[i] = end
	}
	sent, until := 0, time.Time{}
	join(t, ends, 14*time.Millisecond, func([]byte) bool {
		if sent++; sent == 300 {
			until = time.Now().Add(cut)
		}
		return time.Now().After(until)
	})
	at := netip.AddrPortFrom(right, 7430)
	l, err := ends[1].Listen(at)
	if err != nil {
		t.Fatal(err)
	}
	out, err := ends[0].Dial(t.Context(), at)
	if err != nil {
		t.Fatal(err)
	}
	in, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = out.Write(make([]byte, size)) }()
	done := make(chan error, 1)
	go func() { _, err := io.CopyN(io.Discard, in, size); done <- err }()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for count := ends[0].Stack().Stats().TCP.Timeouts; ; {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			return count.Value()
		case <-tick.C:
			if n := count.Value(); n >= stalled {
				return n
			}
		}
	}
}

func TestAShortCutDoesNotStallAConnection(t *testing.T) {
	t.Parallel()
	for _, steady := range []bool{true, false} {
		for _, cut := range []time.Duration{40 * time.Millisecond, 100 * time.Millisecond} {
			t.Run(fmt.Sprintf("steady %v, %v", steady, cut), func(t *testing.T) {
				t.Parallel()
				if n := timeouts(t, tcp.NewProtocol, steady, cut, 16<<20); n >= stalled {
					t.Fatalf("%d timeouts", n)
				}
			})
		}
	}
}

func TestGVisorStillStallsWithoutThePatch(t *testing.T) {
	t.Parallel()
	mod, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(mod), "gvisor.dev/gvisor "+stalls+"\n") {
		t.Skip("this version stalls")
	}
	for range 5 {
		if timeouts(t, upstream.NewProtocol, false, 100*time.Millisecond, 4<<20) >= stalled {
			return
		}
	}
	t.Fatal("gVisor mended its stall: remove internal/wgnet/tcp and scripts/gvisor-tcp.sh, and import gVisor's own package")
}
