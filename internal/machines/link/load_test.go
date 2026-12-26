//go:build load

package link

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

// BenchmarkCopy sends for five seconds from a helper to the main machine over loopback, which tc can make slow. On two
// processors a clean line should carry more than 400 Mbit/s over UDP and 200 over the WebSocket.
func BenchmarkCopy(b *testing.B) {
	for _, way := range []Way{UDP, Web} {
		for _, streams := range []int{1, 8, 16} {
			b.Run(fmt.Sprintf("%s/%d", way, streams), func(b *testing.B) {
				m, h := overSockets(b, way)
				copying(b, m, h, streams, 5*time.Second)
			})
		}
	}
}

// BenchmarkLossyLine does the same over a line in memory that takes 20 ms and loses 1 % of the packets each way. The
// real clock runs, so the number depends little on the processor. One stream should carry 3 Mbit/s, eight 20 and
// sixteen 40.
func BenchmarkLossyLine(b *testing.B) {
	for _, streams := range []int{1, 8, 16} {
		b.Run(strconv.Itoa(streams), func(b *testing.B) {
			n := machinetest.NewNet(1)
			main, helper := pair(b, MainOptions{Bind: n.Bind(mainAt)}, HelperOptions{Bind: n.Bind(helperAt), UDP: []string{mainAt.String()}})
			until(b, "the helper is heard", func() bool { return !helper.State().Away(time.Now()) && helper.State().In > 0 })
			n.Delay(20 * time.Millisecond)
			n.Lose(1)
			copying(b, main, helper, streams, 10*time.Second)
		})
	}
}

func pair(b *testing.B, mo MainOptions, ho HelperOptions) (*Main, *Helper) {
	b.Helper()
	key, own := machinetest.NewKey(b), machinetest.NewKey(b)
	desk := machinetest.NewDesk(key.Public(), machinetest.NewClock())
	joined, err := desk.Join(b.Context(), desk.NewCode(b).Key(key.Public()).Public(), wire.Join{Protocol: wire.Protocol, Key: own.Public(), Facts: wire.Facts{Protocol: wire.Protocol}})
	if err != nil {
		b.Fatal(err)
	}
	mo.Key, mo.Desk, mo.Allow = key, desk, func(string, uint16) bool { return true }
	m, err := Serve(mo)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = m.Close() })
	if ho.UDP == nil {
		srv := httptest.NewServer(m)
		b.Cleanup(srv.Close)
		ho.Panel = srv.URL
	}
	ho.Key, ho.Address, ho.Main = own, joined.Address, joined.Main
	h, err := Connect(ho)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = h.Close() })
	return m, h
}

func overSockets(b *testing.B, way Way) (*Main, *Helper) {
	b.Helper()
	probe, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		b.Fatal(err)
	}
	at := probe.LocalAddr().(*net.UDPAddr)
	_ = probe.Close()
	var o HelperOptions
	if way == UDP {
		o.UDP = []string{at.String()}
	}
	return pair(b, MainOptions{Port: uint16(at.Port)}, o)
}

func copying(b *testing.B, m *Main, h *Helper, streams int, lasts time.Duration) {
	at := netip.AddrPortFrom(wire.Main, wire.PortCopies)
	l, err := m.Listen(at)
	if err != nil {
		b.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(b.Context(), dialIn)
	defer cancel()
	for b.Loop() {
		var in []net.Conn
		for range streams {
			out, err := h.Dial(ctx, at)
			if err != nil {
				b.Fatal(err)
			}
			defer func() { _ = out.Close() }()
			s, err := l.Accept()
			if err != nil {
				b.Fatal(err)
			}
			in = append(in, s)
			go func() { _, _ = io.Copy(out, endless{}) }()
		}
		before, began := spent(b), time.Now()
		got := make(chan int64, streams)
		for _, s := range in {
			_ = s.SetReadDeadline(began.Add(lasts))
			go func() { n, _ := io.Copy(io.Discard, s); got <- n }()
		}
		sum := int64(0)
		for range streams {
			sum += <-got
		}
		gb := float64(sum) / 1e9
		b.ReportMetric(gb*8000/time.Since(began).Seconds(), "Mbit/s")
		b.ReportMetric((spent(b)-before).Seconds()/gb, "cpu-s/GB")
	}
}

func spent(b *testing.B) time.Duration {
	var r syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &r); err != nil {
		b.Fatal(err)
	}
	return time.Duration(r.Utime.Nano() + r.Stime.Nano())
}
