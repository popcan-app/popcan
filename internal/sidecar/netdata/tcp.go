package netdata

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/mitm"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

const (
	sniffMax   = 16 << 10
	idleSplice = 5 * time.Minute
	ReasonSelf = "guarded"
)

type nameKey struct {
	uid  int
	addr netip.Addr
}

type route struct {
	d    netplan.Decision
	exit string
	why  string
}

func (p *Plane) owner(uid int, ok bool, dst string) int {
	if !ok {
		p.miss("owner", -1, dst)
		return -1
	}
	return uid
}

func (p *Plane) decide(st *state, c netplan.Conn) netplan.Decision {
	d := st.ix.Decide(c)
	if c.UID >= 0 && d.Source == netplan.SourceUID {
		p.miss("uid", c.UID, "")
	}
	return d
}

func (p *Plane) connect(ctx context.Context, st *state, c netplan.Conn, dst netip.AddrPort) (route, net.Conn) {
	d := p.decide(st, c)
	r := route{d: d, exit: d.Exit, why: d.Reason}
	if st.cfg.Guarded(dst.Addr()) || p.self(dst.Addr()) {
		r.exit, r.why = routing.ExitBlock, ReasonSelf
		return r, nil
	}
	switch d.Exit {
	case routing.ExitBlock:
		return r, nil
	case routing.ExitDirect:
		up, err := p.o.Dial(ctx, "tcp", dst.String())
		if err != nil {
			r.why = netplan.ReasonDial
			return r, nil
		}
		return r, up
	}
	up, err := p.egress(ctx, st, d.Exit, dst)
	if err == nil {
		return r, up
	}
	reason := reasonEgress
	if ref, ok := errors.AsType[*Refusal](err); ok {
		reason = ref.Reason
	}
	r.why = reason
	r.exit = st.ix.Refused(d, reason)
	if r.exit != routing.ExitDirect {
		return r, nil
	}
	up, err = p.o.Dial(ctx, "tcp", dst.String())
	if err != nil {
		return r, nil
	}
	return r, up
}

func (p *Plane) serveTCP(ctx context.Context, ln net.Listener) { p.accept(ctx, ln, p.handleTCP) }

func (p *Plane) handleTCP(hctx context.Context, c net.Conn) {
	st := p.cur.Load()
	if st == nil {
		reset(c)
		return
	}
	dst, err := p.o.OrigDst(c)
	if err != nil || !dst.IsValid() {
		reset(c)
		return
	}
	start := p.now()
	peer := addrPort(c.RemoteAddr())
	uid, found := p.o.Owners.TCP(peer, dst)
	uid = p.owner(uid, found, dst.String())
	if !p.uids.take(uid, p.o.MaxPerUID) {
		p.refuseBusy(c, st, uid, dst, start)
		return
	}
	defer p.uids.release(uid)
	head, host := p.sniff(c)
	if host == "" {
		host, _ = p.names.get(nameKey{uid, dst.Addr().Unmap()}, p.now())
	}
	ctx, cancel := context.WithTimeout(hctx, p.o.Timeout)
	nc := netplan.Conn{UID: uid, Addr: dst.Addr().Unmap(), Host: host, Time: start}
	r, up := p.connect(ctx, st, nc, dst)
	cancel()
	if up != nil {
		lc := &liveConn{conn: nc, r: r, client: c, up: up}
		defer p.live.remove(lc)
		if !p.track(lc) {
			r.exit, r.why, up = routing.ExitBlock, ReasonChanged, nil
		}
	}
	f := traffic.Flow{
		UID: uid, Package: first(r.d.Packages), Host: host, Dst: dst.String(),
		Exit: r.exit, Rule: r.d.Rule, Reason: reasonOf(r), Start: start,
	}
	if up == nil {
		if r.exit != routing.ExitBlock {
			f.Error = "dial"
		}
		reset(c)
		p.finish(&f)
		return
	}
	defer up.Close()
	defer c.Close()
	defer context.AfterFunc(hctx, func() { _ = up.Close() })()
	if len(head) > 0 {
		if _, err := up.Write(head); err != nil {
			f.Error = "write"
			p.finish(&f)
			return
		}
	}
	f.ReqSize, f.RespSize = splice(c, up)
	f.ReqSize += int64(len(head))
	p.finish(&f)
}

func reasonOf(r route) string {
	if r.why != "" {
		return r.why
	}
	return r.d.Source
}

func first(s []string) string {
	if len(s) > 0 {
		return s[0]
	}
	return ""
}

func (p *Plane) finish(f *traffic.Flow) {
	f.Duration = min(max(p.now().Sub(f.Start), 0), 24*time.Hour)
	if f.Host == "" {
		p.miss("host", f.UID, "")
	}
	p.o.Emit(traffic.Event{Flow: f})
}

func (p *Plane) sniff(c net.Conn) ([]byte, string) {
	buf := make([]byte, 0, 4096)
	deadline := time.Now().Add(p.o.Sniff)
	_ = c.SetReadDeadline(deadline)
	defer func() { _ = c.SetReadDeadline(time.Time{}) }()
	tmp := make([]byte, 4096)
	for len(buf) < sniffMax {
		n, err := c.Read(tmp[:min(len(tmp), sniffMax-len(buf))])
		buf = append(buf, tmp[:n]...)
		if len(buf) > 0 {
			if buf[0] == 0x16 {
				h, herr := traffic.ParseClientHello(buf)
				if herr == nil {
					return buf, h.SNI
				}
				if !errors.Is(herr, traffic.ErrShort) {
					return buf, ""
				}
			} else if host, herr := traffic.HTTPHost(buf); herr == nil {
				return buf, host
			}
		}
		if err != nil {
			return buf, ""
		}
	}
	return buf, ""
}

// pulse is when a connection last carried something, in either direction.
type pulse struct {
	start time.Time
	last  atomic.Int64
}

func (p *pulse) beat() { p.last.Store(int64(time.Since(p.start))) }

func (p *pulse) end() time.Time { return p.start.Add(time.Duration(p.last.Load()) + idleSplice) }

type idleConn struct {
	net.Conn
	pulse   *pulse
	mu      sync.Mutex
	stopped bool
}

func (c *idleConn) Read(b []byte) (int, error) {
	for {
		c.mu.Lock()
		if !c.stopped {
			_ = c.SetReadDeadline(c.pulse.end())
		}
		c.mu.Unlock()
		n, err := c.Conn.Read(b)
		if n > 0 {
			c.pulse.beat()
			return n, err
		}
		if !errors.Is(err, os.ErrDeadlineExceeded) || c.halted() || !time.Now().Before(c.pulse.end()) {
			return n, err
		}
	}
}

func (c *idleConn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	if n > 0 {
		c.pulse.beat()
	}
	return n, err
}

func (c *idleConn) halted() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stopped
}

func (c *idleConn) stop() {
	c.mu.Lock()
	c.stopped = true
	_ = c.SetReadDeadline(time.Now())
	c.mu.Unlock()
}

func splice(a, b net.Conn) (up, down int64) {
	p := &pulse{start: time.Now()}
	ia, ib := &idleConn{Conn: a, pulse: p}, &idleConn{Conn: b, pulse: p}
	var wg sync.WaitGroup
	wg.Go(func() {
		up, _ = mitm.Copy(ib, ia)
		closeWrite(b)
	})
	down, _ = mitm.Copy(ia, ib)
	closeWrite(a)
	ia.stop()
	wg.Wait()
	return up, down
}

func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
}
