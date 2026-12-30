package netdata

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/mitm"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

var errBlocked = errors.New("netdata: connection refused by policy")

func (p *Plane) serveMitm(ctx context.Context, ln net.Listener) { p.accept(ctx, ln, p.handleMitm) }

// chosen is what holds for an app of an Android profile: the choice for it there, else the one for the app, else the default.
func (st *state) chosen(pkg string, user int) (traffic.Mode, bool) {
	for _, target := range []string{deviceapi.FormatAppTarget(pkg, user), pkg} {
		if mode, ok := st.decrypt[target]; ok {
			return mode, true
		}
		if st.never[target] {
			return traffic.Never, false
		}
	}
	return traffic.Always, st.all
}

// readable says whether the owner still lets Popcan read what these apps send. A window that ended or a pin changes nothing here.
func (st *state) readable(uid int, pkgs []string) bool {
	if now, ok := st.ix.Packages(uid); ok {
		pkgs = now
	}
	return st.ca != nil && !slices.ContainsFunc(pkgs, func(pkg string) bool {
		_, ok := st.chosen(pkg, uid/100000)
		return !ok
	})
}

func (p *Plane) decrypt(st *state, uid int, pkgs []string, host string) traffic.Decision {
	if st.ca == nil {
		return traffic.Decision{Reason: "policy"}
	}
	if len(pkgs) == 0 {
		return traffic.Decision{Reason: "uid"}
	}
	now, user := p.now(), uid/100000
	reason := "always"
	for _, pkg := range pkgs {
		mode, ok := st.chosen(pkg, user)
		if !ok {
			return traffic.Decision{Reason: "policy"}
		}
		if why := cmp.Or(st.pins[[2]string{pkg, host}], p.pinning.Reason(pkg, host)); why != "" {
			return traffic.Decision{Reason: why}
		}
		if mode == traffic.Always {
			continue
		}
		until, ok := st.windows[deviceapi.FormatAppTarget(pkg, user)]
		if !ok {
			until, ok = st.windows[pkg]
		}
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
			return p.decrypt(st, uid, pkgs, mc2.PinHost())
		},
		Slot: func() bool {
			decrypting = p.acquire(p.decrypts)
			return decrypting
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
				if decrypting {
					lc.read = pkgs
				}
				if !p.track(lc) {
					r.exit, r.why, up = routing.ExitBlock, ReasonChanged, nil
				}
			}
			mc.mu.Lock()
			mc.r, mc.set = r, true
			mc.mu.Unlock()
			if up == nil {
				resetOnClose(raw)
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
				p.pinning.Alert(pkg, mc2.PinHost(), alert)
			}
			p.o.Emit(traffic.Event{Alert: &traffic.Alert{Package: first(pkgs), UID: uid, Host: mc2.PinHost(), Code: alert}})
		},
		Closed: func(mc2 mitm.Conn) {
			for _, pkg := range pkgs {
				p.pinning.Closed(pkg, mc2.PinHost())
			}
			p.o.Emit(traffic.Event{Alert: &traffic.Alert{Package: first(pkgs), UID: uid, Host: mc2.PinHost(), Closed: true}})
		},
		Upstream: func(mc2 mitm.Conn) {
			for _, pkg := range pkgs {
				p.pinning.Upstream(pkg, mc2.PinHost())
			}
			p.o.Emit(traffic.Event{Alert: &traffic.Alert{Package: first(pkgs), UID: uid, Host: mc2.PinHost(), Upstream: true}})
		},
		Log:     p.o.Log,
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
