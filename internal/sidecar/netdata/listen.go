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
	ctx    context.Context
	cancel context.CancelFunc
	ports  netplan.Listeners
	parts  map[string]*listenPart
	wg     sync.WaitGroup
}

type listenPart struct {
	closers []io.Closer
	ok      bool
}

func (l *listeners) shutdown() {
	l.cancel()
	for _, pt := range l.parts {
		pt.close()
	}
}

func (l *listeners) wait() { l.wg.Wait() }

func (pt *listenPart) close() {
	for _, c := range pt.closers {
		_ = c.Close()
	}
	pt.closers = nil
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

var listenParts = []string{"dns", "dns-route", "tcp", "mitm"}

func (p *Plane) listen(ports netplan.Listeners) *listeners {
	ctx, cancel := context.WithCancel(p.ctx)
	l := &listeners{ctx: ctx, cancel: cancel, ports: ports, parts: map[string]*listenPart{}}
	for _, name := range listenParts {
		l.parts[name] = &listenPart{}
		p.bind(l, name)
	}
	return l
}

func (p *Plane) retry(l *listeners) {
	for _, name := range listenParts {
		if !l.parts[name].ok {
			p.bind(l, name)
		}
	}
}

func (p *Plane) bind(l *listeners, name string) {
	pt := l.parts[name]
	pt.close()
	lc := net.ListenConfig{}
	code := ""
	tcp := func(port int, serve func(context.Context, net.Listener)) {
		up := false
		for _, a := range p.o.Loopback {
			ln, err := lc.Listen(l.ctx, network(a, "tcp"), netip.AddrPortFrom(a, uint16(port)).String()) //nolint:gosec // validated port
			if err != nil {
				if a.Is4() {
					code = "listen"
				}
				continue
			}
			up = true
			pt.closers = append(pt.closers, ln)
			l.wg.Go(func() { serve(l.ctx, ln) })
		}
		if !up {
			code = "listen"
		}
	}
	udp := func(port int, kind dnsKind) {
		for _, a := range p.o.Loopback {
			pc, err := lc.ListenPacket(l.ctx, network(a, "udp"), netip.AddrPortFrom(a, uint16(port)).String()) //nolint:gosec // validated port
			if err != nil {
				if a.Is4() {
					code = "listen"
				}
				continue
			}
			pt.closers = append(pt.closers, pc)
			l.wg.Go(func() { p.serveUDP(l.ctx, pc, kind) })
		}
	}
	switch name {
	case "dns":
		udp(l.ports.DNS, dnsSteer)
		tcp(l.ports.DNS, func(ctx context.Context, ln net.Listener) { p.serveDNSTCP(ctx, ln, dnsSteer) })
	case "dns-route":
		udp(l.ports.RouteDNS, dnsRoute)
		tcp(l.ports.RouteDNS, func(ctx context.Context, ln net.Listener) { p.serveDNSTCP(ctx, ln, dnsRoute) })
	case "tcp":
		tcp(l.ports.TCP, p.serveTCP)
	case "mitm":
		tcp(l.ports.Mitm, p.serveMitm)
	}
	pt.ok = code == ""
	p.setHealth(name, pt.ok, code)
}

func (p *Plane) accept(ctx context.Context, ln net.Listener, handle func(context.Context, net.Conn)) {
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
			defer context.AfterFunc(ctx, func() { _ = c.Close() })()
			handle(ctx, c)
		})
	}
}

type ctxConn struct {
	net.Conn
	stop func() bool
}

func closeOnDone(ctx context.Context, c net.Conn) net.Conn {
	return &ctxConn{Conn: c, stop: context.AfterFunc(ctx, func() { _ = c.Close() })}
}

func (c *ctxConn) Close() error {
	c.stop()
	return c.Conn.Close()
}

func (c *ctxConn) CloseWrite() error {
	closeWrite(c.Conn)
	return nil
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

func (p *Plane) serveUDP(lctx context.Context, pc net.PacketConn, kind dnsKind) {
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
			ctx, cancel := context.WithTimeout(lctx, 2*p.o.Timeout)
			defer cancel()
			if out := p.answer(ctx, kind, msg, peer, netip.AddrPort{}, false); out != nil {
				_, _ = pc.WriteTo(out, from)
			}
		}()
	}
}

func (p *Plane) serveDNSTCP(lctx context.Context, ln net.Listener, kind dnsKind) {
	p.accept(lctx, ln, func(hctx context.Context, c net.Conn) {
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
			ctx, cancel := context.WithTimeout(hctx, 2*p.o.Timeout)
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
