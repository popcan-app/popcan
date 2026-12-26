package wgnet

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/netip"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

// steady joins two ends that read several packets at once. A packet takes delay, and pass says whether one with data arrives.
func steady(t *testing.T, delay time.Duration, pass func(packet []byte) bool) (a, b *Tun) {
	t.Helper()
	var ends [2]*Tun
	for i, addr := range []netip.Addr{left, right} {
		end, err := New([]netip.Addr{addr}, 1280)
		if err != nil {
			t.Fatal(err)
		}
		if err := end.Steady(); err != nil {
			t.Fatal(err)
		}
		ends[i] = end
	}
	join(t, ends, delay, pass)
	return ends[0], ends[1]
}

func join(t *testing.T, ends [2]*Tun, delay time.Duration, pass func(packet []byte) bool) {
	t.Helper()
	for _, end := range ends {
		t.Cleanup(func() { _ = end.Close() })
	}
	type sent struct {
		packet []byte
		due    time.Time
	}
	for i, from := range ends {
		line := make(chan sent, 1<<16)
		go func() {
			for p := range line {
				time.Sleep(time.Until(p.due))
				_, _ = ends[1-i].Write([][]byte{p.packet}, 0)
			}
		}()
		go func() {
			defer close(line)
			const batch = 8
			bufs, sizes := make([][]byte, batch), make([]int, batch)
			for j := range bufs {
				bufs[j] = make([]byte, 1500)
			}
			for {
				n, err := from.Read(bufs, sizes, 0)
				if err != nil {
					return
				}
				for j := range n {
					if p := bufs[j][:sizes[j]]; i == 1 || len(p) < 1000 || pass(p) {
						line <- sent{packet: slices.Clone(p), due: time.Now().Add(delay)}
					}
				}
			}
		}()
	}
}

func stream(t *testing.T, a, b *Tun, streams, size int) {
	t.Helper()
	at := netip.AddrPortFrom(right, 7430)
	l, err := b.Listen(at)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	done := make(chan error, streams)
	for range streams {
		out, err := a.Dial(ctx, at)
		if err != nil {
			t.Fatal(err)
		}
		in, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		go func() { _, _ = out.Write(make([]byte, size)) }()
		go func(in net.Conn) { _, err := io.CopyN(io.Discard, in, int64(size)); done <- err }(in)
	}
	for range streams {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

func TestPacketsOfAConnectionLeaveInOrder(t *testing.T) {
	t.Parallel()
	next, late := map[uint16]uint32{}, atomic.Int64{}
	a, b := steady(t, 0, func(p []byte) bool {
		port, seq := binary.BigEndian.Uint16(p[20:]), binary.BigEndian.Uint32(p[24:])
		if last, ok := next[port]; ok && int32(seq-last) < 0 {
			late.Add(1)
		}
		next[port] = seq
		return true
	})
	stream(t, a, b, 8, 4<<20)
	if n, again := late.Load(), a.Stack().Stats().TCP.Retransmits.Value(); n > int64(again) {
		t.Fatalf("%d packets left behind a later one of their connection, %d of them were sent again", n, again)
	}
}
