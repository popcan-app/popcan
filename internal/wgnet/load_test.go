//go:build load

package wgnet

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strconv"
	"syscall"
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
)

// BenchmarkStreams sends 32 MB an operation from one stack to another through WireGuard and UDP on loopback. On Linux it
// should give more than 500 Mbit/s with -cpu 2.
func BenchmarkStreams(b *testing.B) {
	for _, streams := range []int{1, 8} {
		b.Run(strconv.Itoa(streams), func(b *testing.B) { throughput(b, streams) })
	}
}

func throughput(b *testing.B, streams int) {
	const size = 32 << 20
	from, to := overWireGuard(b)
	l, err := to.Listen(netip.AddrPortFrom(right, 1))
	if err != nil {
		b.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(b.Context(), 10*time.Second)
	defer cancel()
	var out, in []net.Conn
	for range streams {
		c, err := from.Dial(ctx, netip.AddrPortFrom(right, 1))
		if err != nil {
			b.Fatal(err)
		}
		s, err := l.Accept()
		if err != nil {
			b.Fatal(err)
		}
		out, in = append(out, c), append(in, s)
	}
	b.SetBytes(size)
	before, began := spent(b), time.Now()
	for b.Loop() {
		done := make(chan error, streams)
		for i := range streams {
			go func() { _, _ = io.CopyN(out[i], zeros{}, int64(size/streams)) }()
			go func() { _, err := io.CopyN(io.Discard, in[i], int64(size/streams)); done <- err }()
		}
		for range streams {
			if err := <-done; err != nil {
				b.Fatal(err)
			}
		}
	}
	gb := float64(b.N) * size / 1e9
	b.ReportMetric(gb*8000/time.Since(began).Seconds(), "Mbit/s")
	b.ReportMetric((spent(b)-before).Seconds()/gb, "cpu-s/GB")
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { return len(p), nil }

func spent(b *testing.B) time.Duration {
	var r syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &r); err != nil {
		b.Fatal(err)
	}
	return time.Duration(r.Utime.Nano() + r.Stime.Nano())
}

func overWireGuard(b *testing.B) (from, to *Tun) {
	var keys [2]*ecdh.PrivateKey
	var tuns [2]*Tun
	var devs [2]*device.Device
	addrs := []netip.Addr{left, right}
	for i := range 2 {
		var err error
		if keys[i], err = ecdh.X25519().GenerateKey(rand.Reader); err != nil {
			b.Fatal(err)
		}
		if tuns[i], err = New([]netip.Addr{addrs[i]}, 1280); err != nil {
			b.Fatal(err)
		}
		if err = tuns[i].Steady(); err != nil {
			b.Fatal(err)
		}
		devs[i] = device.NewDevice(tuns[i], conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
		b.Cleanup(devs[i].Close)
	}
	port := 0
	for _, i := range []int{1, 0} {
		text := fmt.Sprintf("private_key=%s\npublic_key=%s\nallowed_ip=%s/32\n", hex.EncodeToString(keys[i].Bytes()), hex.EncodeToString(keys[1-i].PublicKey().Bytes()), addrs[1-i])
		if i == 0 {
			text += fmt.Sprintf("endpoint=127.0.0.1:%d\n", port)
		}
		if err := devs[i].IpcSet(text); err != nil {
			b.Fatal(err)
		}
		if err := devs[i].Up(); err != nil {
			b.Fatal(err)
		}
		got, err := devs[i].IpcGet()
		if err != nil {
			b.Fatal(err)
		}
		_, _ = fmt.Sscanf(got[len("private_key=")+65:], "listen_port=%d", &port)
	}
	return tuns[0], tuns[1]
}
