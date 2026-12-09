package wireguard

import (
	"context"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/exits/exitstest"
)

func checksum(b []byte) (hi, lo byte) {
	var s uint32
	for i := 0; i+1 < len(b); i += 2 {
		s += uint32(b[i])<<8 | uint32(b[i+1])
	}
	for s>>16 != 0 {
		s = s&0xffff + s>>16
	}
	return byte(^s >> 8), byte(^s)
}

func ping(src, dst netip.Addr) []byte {
	p := make([]byte, 28)
	p[0], p[3], p[8], p[9] = 0x45, 28, 64, 1
	copy(p[12:], src.AsSlice())
	copy(p[16:], dst.AsSlice())
	p[10], p[11] = checksum(p[:20])
	p[20], p[25] = 8, 1
	p[22], p[23] = checksum(p[20:])
	return p
}

func within(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal(what)
	}
}

func TestTunClosesUnderPeerPackets(t *testing.T) {
	own := netip.MustParseAddr("10.9.0.2")
	pkt := ping(peerAddr, own)
	for round := range 50 {
		dev, err := newTun([]netip.Addr{own}, 1420)
		if err != nil {
			t.Fatal(err)
		}
		var read atomic.Int32
		var stop atomic.Bool
		var wg sync.WaitGroup
		wg.Go(func() {
			bufs, sizes := [][]byte{make([]byte, 1500)}, []int{0}
			for {
				if _, err := dev.Read(bufs, sizes, 0); err != nil {
					return
				}
				read.Add(1)
			}
		})
		for range 4 {
			wg.Go(func() {
				for !stop.Load() {
					_, _ = dev.Write([][]byte{pkt}, 0)
				}
			})
		}
		for read.Load() < 16 {
			time.Sleep(50 * time.Microsecond)
		}
		time.Sleep(time.Duration(round%5) * 100 * time.Microsecond)
		within(t, "Close hangs", func() { _, _ = dev.Close(), dev.Close() })
		stop.Store(true)
		within(t, "a reader or writer hangs after Close", wg.Wait)
	}
}

func TestTunClosesWithNobodyReading(t *testing.T) {
	dev, err := newTun([]netip.Addr{netip.MustParseAddr("10.9.0.2")}, 1420)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	wg.Go(func() { _, _ = dev.dial(ctx, netip.AddrPortFrom(peerAddr, 7)) })
	for len(dev.stack.RegisteredEndpoints()) == 0 && ctx.Err() == nil {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	within(t, "Close waits for a packet nobody reads", func() { _ = dev.Close() })
	cancel()
	within(t, "a dial hangs after Close", wg.Wait)
}

func TestCloseWithTrafficInFlight(t *testing.T) {
	p := New(Options{Tick: time.Hour})
	defer func() { _ = p.Close() }()
	for range 4 {
		t.Run("round", func(t *testing.T) { closeBusyExit(t, p) })
	}
}

func closeBusyExit(t *testing.T, p *Pool) {
	if err := p.Apply(t.Context(), []exits.Spec{liveSpec(t, "a")}); err != nil {
		t.Fatal(err)
	}
	exitstest.WaitUp(t, p, "a", 15*time.Second)
	var open []net.Conn
	for range 8 {
		c, err := p.Dial(t.Context(), "a", "tcp", target)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.Close() }()
		_ = c.SetDeadline(time.Now().Add(time.Minute))
		open = append(open, c)
	}
	var wg sync.WaitGroup
	var moved atomic.Int64
	for _, c := range open {
		for _, op := range []func([]byte) (int, error){c.Write, c.Read} {
			wg.Go(func() {
				for buf := make([]byte, 32<<10); ; {
					n, err := op(buf)
					if err != nil {
						return
					}
					moved.Add(int64(n))
				}
			})
		}
	}
	for moved.Load() < 1<<20 && t.Context().Err() == nil {
		time.Sleep(time.Millisecond)
	}
	within(t, "closing an exit hangs", func() {
		if err := p.Apply(t.Context(), nil); err != nil {
			t.Error(err)
		}
	})
	within(t, "connections of a closed exit stay open", wg.Wait)
}
