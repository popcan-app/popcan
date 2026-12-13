package netdata

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/mitm"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

var errBlocked = errors.New("netdata: connection refused by policy")

func (p *Plane) serveMitm(ctx context.Context, ln net.Listener) { p.accept(ctx, ln, p.handleMitm) }

func (p *Plane) decrypt(st *state, pkgs []string, host string) traffic.Decision {
	if st.ca == nil {
		return traffic.Decision{Reason: "policy"}
	}
	if len(pkgs) == 0 {
		return traffic.Decision{Reason: "uid"}
	}
	now := p.now()
	reason := "always"
	for _, pkg := range pkgs {
		mode, ok := st.decrypt[pkg]
		if !ok && st.all && !st.never[pkg] {
			mode, ok = traffic.Always, true
		}
		if !ok {
			return traffic.Decision{Reason: "policy"}
		}
		if st.pins[[2]string{pkg, host}] || p.pinning.Pinned(st.cfg.Device, pkg, host) {
			return traffic.Decision{Reason: "pinned"}
		}
		if mode == traffic.Always {
			continue
		}
		until, ok := st.windows[pkg]
		if mode != traffic.Task || !ok || !now.Before(until) {
			return traffic.Decision{Reason: "no-window"}
		}
		reason = "window"
	}
	return traffic.Decision{Decrypt: true, Reason: reason}
}

type mitmConn struct {
	mu   sync.Mutex
	host string
	r    route
	set  bool
}

func (p *Plane) handleMitm(hctx context.Context, c net.Conn) {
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
	peer := addrPort(c.RemoteAddr())
	uid, found := p.o.Owners.TCP(peer, dst)
	uid = p.owner(uid, found, dst.String())
	if !p.uids.take(uid, p.o.MaxPerUID) {
		p.refuseBusy(c, st, uid, dst, p.now())
		return
	}
	defer p.uids.release(uid)
	pkgs, _ := st.ix.Packages(uid)
	head, host := p.sniff(c)
	if host == "" {
		host, _ = p.names.get(nameKey{uid, dst.Addr().Unmap()}, p.now())
	}
	raw := c
	c = &bufConn{Conn: c, r: io.MultiReader(bytes.NewReader(head), c)}
	mc := &mitmConn{host: host}
	var lc *liveConn
	decrypting := false
	defer func() {
		p.live.remove(lc)
		if decrypting {
			<-p.decrypts
		}
	}()
	px := &mitm.Proxy{
		Device:  st.cfg.Device,
		OrigDst: func(net.Conn) (string, error) { return dst.String(), nil },
		Owner: func(net.Conn) mitm.Owner {
			return mitm.Owner{UID: uid, Package: first(pkgs), Decrypting: st.ca != nil}
		},
		Decide: func(mc2 mitm.Conn) traffic.Decision {
			if mc2.Host != "" {
				mc.mu.Lock()
				mc.host = mc2.Host
				mc.mu.Unlock()
			}
			d := p.decrypt(st, pkgs, mc2.Host)
			if d.Decrypt {
				if decrypting = p.acquire(p.decrypts); !decrypting {
					return traffic.Decision{Reason: netplan.ReasonBusy}
				}
			}
			return d
		},
		CA:    st.ca,
		Roots: p.o.Roots,
		Dial: func(ctx context.Context, _ string) (net.Conn, error) {
			mc.mu.Lock()
			host := mc.host
			mc.mu.Unlock()
			nc := netplan.Conn{UID: uid, Addr: dst.Addr().Unmap(), Host: host, Time: p.now()}
			r, up := p.connect(ctx, st, nc, dst)
			if up != nil {
				lc = &liveConn{conn: nc, r: r, client: raw, up: up}
				if !p.track(lc) {
					r.exit, r.why, up = routing.ExitBlock, ReasonChanged, nil
				}
			}
			mc.mu.Lock()
			mc.r, mc.set = r, true
			mc.mu.Unlock()
			if up == nil {
				return nil, errBlocked
			}
			return closeOnDone(hctx, up), nil
		},
		Record: func(f traffic.Flow) {
			mc.mu.Lock()
			r, set := mc.r, mc.set
			mc.mu.Unlock()
			if set {
				f.Exit, f.Rule, f.Reason = r.exit, r.d.Rule, reasonOf(r)+":"+f.Reason
				if r.exit == routing.ExitBlock {
					f.Error = ""
				}
			}
			if len(f.Reason) > 64 {
				f.Reason = f.Reason[:64]
			}
			p.finish(&f)
		},
		Alert: func(mc2 mitm.Conn, alert uint8) {
			for _, pkg := range pkgs {
				p.pinning.Alert(st.cfg.Device, pkg, mc2.Host, alert)
			}
			p.o.Emit(traffic.Event{Alert: &traffic.Alert{Package: first(pkgs), UID: uid, Host: mc2.Host, Code: alert}})
		},
		Closed: func(mc2 mitm.Conn) {
			for _, pkg := range pkgs {
				p.pinning.Closed(st.cfg.Device, pkg, mc2.Host)
			}
			p.o.Emit(traffic.Event{Alert: &traffic.Alert{Package: first(pkgs), UID: uid, Host: mc2.Host, Closed: true}})
		},
		Timeout: 30 * time.Second,
	}
	ln := newOneConn(c)
	_ = px.Serve(ln)
}

type oneConn struct {
	c      net.Conn
	once   sync.Once
	closed chan struct{}
	served bool
	mu     sync.Mutex
}

type trackedConn struct {
	net.Conn
	l *oneConn
}

func (t *trackedConn) Close() error {
	err := t.Conn.Close()
	t.l.once.Do(func() { close(t.l.closed) })
	return err
}

func (t *trackedConn) CloseWrite() error {
	if cw, ok := t.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return nil
}

func newOneConn(c net.Conn) *oneConn { return &oneConn{c: c, closed: make(chan struct{})} }

func (l *oneConn) Accept() (net.Conn, error) {
	l.mu.Lock()
	if !l.served {
		l.served = true
		l.mu.Unlock()
		return &trackedConn{Conn: l.c, l: l}, nil
	}
	l.mu.Unlock()
	<-l.closed
	return nil, net.ErrClosed
}

func (l *oneConn) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *oneConn) Addr() net.Addr {
	return net.TCPAddrFromAddrPort(netip.AddrPortFrom(netip.IPv4Unspecified(), 0))
}
