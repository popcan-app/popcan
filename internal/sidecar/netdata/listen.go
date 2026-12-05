package netdata

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/traffic"
)

const (
	dnsTCPIdle    = 10 * time.Second
	dnsTCPQueries = 64
)

type listeners struct {
	closers []io.Closer
	wg      sync.WaitGroup
}

func (l *listeners) close() {
	for _, c := range l.closers {
		_ = c.Close()
	}
	l.wg.Wait()
}

func network(a netip.Addr, proto string) string {
	if a.Is4() {
		return proto + "4"
	}
	return proto + "6"
}

type dnsKind int

const (
	dnsSteer dnsKind = iota
	dnsRoute
)

func (p *Plane) listen(ports netplan.Listeners) *listeners {
	l := &listeners{}
	lc := net.ListenConfig{}
	tcp := func(part string, port int, serve func(net.Listener)) {
		up, code := false, ""
		for _, a := range p.o.Loopback {
			ln, err := lc.Listen(p.ctx, network(a, "tcp"), netip.AddrPortFrom(a, uint16(port)).String()) //nolint:gosec // validated port
			if err != nil {
				if a.Is4() {
					code = "listen"
				}
				continue
			}
			up = true
			l.closers = append(l.closers, ln)
			l.wg.Go(func() { serve(ln) })
		}
		p.setHealth(part, up && code == "", code)
	}
	udp := func(part string, port int, kind dnsKind) {
		code := ""
		for _, a := range p.o.Loopback {
			pc, err := lc.ListenPacket(p.ctx, network(a, "udp"), netip.AddrPortFrom(a, uint16(port)).String()) //nolint:gosec // validated port
			if err != nil {
				if a.Is4() {
					code = "listen"
				}
				continue
			}
			l.closers = append(l.closers, pc)
			l.wg.Go(func() { p.serveUDP(pc, kind) })
		}
		if code != "" {
			p.setHealth(part, false, code)
		}
	}
	udp("dns", ports.DNS, dnsSteer)
	tcp("dns", ports.DNS, func(ln net.Listener) { p.serveDNSTCP(ln, dnsSteer) })
	udp("dns-route", ports.RouteDNS, dnsRoute)
	tcp("dns-route", ports.RouteDNS, func(ln net.Listener) { p.serveDNSTCP(ln, dnsRoute) })
	tcp("tcp", ports.TCP, p.serveTCP)
	tcp("mitm", ports.Mitm, p.serveMitm)
	return l
}

func (p *Plane) accept(ln net.Listener, handle func(net.Conn)) {
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		if !p.acquire(p.conns) {
			reset(c)
			continue
		}
		wg.Go(func() {
			defer func() { <-p.conns }()
			defer func() { _ = recover() }()
			handle(c)
		})
	}
}

func reset(c net.Conn) {
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.SetLinger(0)
	}
	_ = c.Close()
}

func addrPort(a net.Addr) netip.AddrPort {
	switch v := a.(type) {
	case *net.TCPAddr:
		return v.AddrPort()
	case *net.UDPAddr:
		return v.AddrPort()
	}
	ap, _ := netip.ParseAddrPort(a.String())
	return ap
}

func (p *Plane) serveUDP(pc net.PacketConn, kind dnsKind) {
	buf := make([]byte, 4096)
	for {
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			return
		}
		if n > traffic.DNSMaxUDP || !p.acquire(p.queries) {
			continue
		}
		msg := append([]byte(nil), buf[:n]...)
		peer := addrPort(from)
		go func() {
			defer func() { <-p.queries }()
			defer func() { _ = recover() }()
			ctx, cancel := context.WithTimeout(p.ctx, 2*p.o.Timeout)
			defer cancel()
			if out := p.answer(ctx, kind, msg, peer, netip.AddrPort{}, false); out != nil {
				_, _ = pc.WriteTo(out, from)
			}
		}()
	}
}

func (p *Plane) serveDNSTCP(ln net.Listener, kind dnsKind) {
	p.accept(ln, func(c net.Conn) {
		defer c.Close()
		peer := addrPort(c.RemoteAddr())
		var dst netip.AddrPort
		if kind == dnsRoute {
			dst, _ = p.o.OrigDst(c)
		}
		for range dnsTCPQueries {
			_ = c.SetDeadline(time.Now().Add(dnsTCPIdle))
			var hdr [2]byte
			if _, err := io.ReadFull(c, hdr[:]); err != nil {
				return
			}
			n := int(binary.BigEndian.Uint16(hdr[:]))
			if n < 12 {
				return
			}
			msg := make([]byte, n)
			if _, err := io.ReadFull(c, msg); err != nil {
				return
			}
			ctx, cancel := context.WithTimeout(p.ctx, 2*p.o.Timeout)
			out := p.answer(ctx, kind, msg, peer, dst, true)
			cancel()
			if out == nil {
				return
			}
			if _, err := c.Write(frame(out)); err != nil {
				return
			}
		}
	})
}

func frame(b []byte) []byte {
	out := make([]byte, 2+len(b))
	binary.BigEndian.PutUint16(out, uint16(len(b))) //nolint:gosec // DNS messages are capped at 65535
	copy(out[2:], b)
	return out
}
