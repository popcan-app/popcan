package netdata

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"syscall"
	"time"

	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/traffic"
)

const (
	dnsTCPIdle    = 10 * time.Second
	dnsTCPQueries = 64
	acceptPause   = 50 * time.Millisecond
)

type listeners struct {
	ctx    context.Context
	cancel context.CancelFunc
	ports  netplan.Listeners
	parts  map[string]*listenPart
	wg     sync.WaitGroup
}

type listenPart struct{ socks []*listenSock }

type listenSock struct {
	open func(context.Context) (io.Closer, error)
	tcp  bool
	v4   bool
	c    io.Closer
}

func (l *listeners) shutdown() {
	l.cancel()
	for _, pt := range l.parts {
		pt.close()
	}
}

func (l *listeners) wait() { l.wg.Wait() }

func (pt *listenPart) close() {
	for _, so := range pt.socks {
		if so.c != nil {
			_ = so.c.Close()
		}
	}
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
		l.parts[name] = p.part(l, name)
		p.bind(l, name)
	}
	return l
}

func (p *Plane) retry(l *listeners) {
	for _, name := range listenParts {
		p.bind(l, name)
	}
}

func (p *Plane) part(l *listeners, name string) *listenPart {
	pt := &listenPart{}
	lc := net.ListenConfig{}
	tcp := func(port int, serve func(context.Context, net.Listener)) {
		for _, a := range p.o.Loopback {
			pt.socks = append(pt.socks, &listenSock{tcp: true, v4: a.Is4(), open: func(ctx context.Context) (io.Closer, error) {
				ln, err := lc.Listen(ctx, network(a, "tcp"), netip.AddrPortFrom(a, uint16(port)).String()) //nolint:gosec // validated port
				if err != nil {
					return nil, err
				}
				l.wg.Go(func() { serve(ctx, ln) })
				return ln, nil
			}})
		}
	}
	dns := func(port int, kind dnsKind) {
		for _, a := range p.o.Loopback {
			pt.socks = append(pt.socks, &listenSock{v4: a.Is4(), open: func(ctx context.Context) (io.Closer, error) {
				pc, err := lc.ListenPacket(ctx, network(a, "udp"), netip.AddrPortFrom(a, uint16(port)).String()) //nolint:gosec // validated port
				if err != nil {
					return nil, err
				}
				l.wg.Go(func() { p.serveUDP(ctx, pc, kind) })
				return pc, nil
			}})
		}
		tcp(port, func(ctx context.Context, ln net.Listener) { p.serveDNSTCP(ctx, ln, kind) })
	}
	switch name {
	case "dns":
		dns(l.ports.DNS, dnsSteer)
	case "dns-route":
		dns(l.ports.RouteDNS, dnsRoute)
	case "tcp":
		tcp(l.ports.TCP, p.serveTCP)
	case "mitm":
		tcp(l.ports.Mitm, p.serveMitm)
	}
	return pt
}

func (p *Plane) bind(l *listeners, name string) {
	code, up := "", false
	for _, so := range l.parts[name].socks {
		if so.c == nil {
			c, err := so.open(l.ctx)
			if err != nil {
				if so.v4 || !noAddress(err) {
					code = "listen"
				}
				continue
			}
			so.c = c
		}
		up = up || so.tcp
	}
	if !up {
		code = "listen"
	}
	p.setHealth(name, code == "", code)
}

func noAddress(err error) bool {
	return errors.Is(err, syscall.EADDRNOTAVAIL) || errors.Is(err, syscall.EAFNOSUPPORT)
}

func stopped(ctx context.Context, err error) bool {
	if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
		return true
	}
	t := time.NewTimer(acceptPause)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return true
	case <-t.C:
		return false
	}
}

func (p *Plane) accept(ctx context.Context, ln net.Listener, handle func(context.Context, net.Conn)) {
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		c, err := ln.Accept()
		if err != nil {
			if stopped(ctx, err) {
				return
			}
			continue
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
	resetOnClose(c)
	_ = c.Close()
}

func resetOnClose(c net.Conn) {
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.SetLinger(0)
	}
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
			if stopped(lctx, err) {
				return
			}
			continue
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
		dst, _ := p.o.OrigDst(c)
		uid, ok := p.o.Owners.TCP(peer, dst)
		if !ok {
			uid = -1
		}
		if !p.uids.take(uid, p.o.MaxPerUID) {
			reset(c)
			return
		}
		defer p.uids.release(uid)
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
