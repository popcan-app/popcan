package netdata

import (
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

const ReasonChanged = "policy-changed"

type liveConn struct {
	conn   netplan.Conn
	r      route
	client net.Conn
	up     net.Conn
	// read are the apps whose content is read here; nil when the connection passes through.
	read []string
}

type liveSet struct {
	mu sync.Mutex
	m  map[*liveConn]struct{}
}

func (l *liveSet) remove(lc *liveConn) {
	l.mu.Lock()
	delete(l.m, lc)
	l.mu.Unlock()
}

func (p *Plane) track(lc *liveConn) bool {
	p.live.mu.Lock()
	p.live.m[lc] = struct{}{}
	p.live.mu.Unlock()
	if p.stands(p.cur.Load(), lc) {
		return true
	}
	p.live.remove(lc)
	reset(lc.up)
	return false
}

func (p *Plane) recheck() {
	st := p.cur.Load()
	p.live.mu.Lock()
	open := make([]*liveConn, 0, len(p.live.m))
	for lc := range p.live.m {
		open = append(open, lc)
	}
	p.live.mu.Unlock()
	for _, lc := range open {
		if !p.stands(st, lc) {
			reset(lc.client)
			reset(lc.up)
		}
	}
}

func (p *Plane) recheckTimed() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if st := p.cur.Load(); st != nil && p.ctx.Err() == nil && timed(st.cfg.Rules) {
		p.recheck()
	}
}

func timed(r routing.Rules) bool {
	return slices.ContainsFunc(r.Rules, func(r routing.Rule) bool {
		return r.Enabled && slices.ContainsFunc(r.Conditions, func(c routing.Condition) bool { return c.Kind == "time" })
	})
}

func (p *Plane) stands(st *state, lc *liveConn) bool {
	if st.cfg.Guarded(lc.conn.Addr) || p.self(lc.conn.Addr) {
		return false
	}
	if lc.read != nil && !st.readable(lc.conn.UID, lc.read) {
		return false
	}
	c := lc.conn
	c.Time = p.now()
	d := st.ix.Decide(c)
	now, was := d.Exit, lc.r.d.Exit
	if now == lc.r.exit {
		return true
	}
	return lc.r.exit != was && now == was && st.ix.Refused(d, lc.r.why) == lc.r.exit
}

type uidSlots struct {
	mu sync.Mutex
	n  map[int]int
}

func (u *uidSlots) take(uid, limit int) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.n[uid] >= limit {
		return false
	}
	u.n[uid]++
	return true
}

func (u *uidSlots) release(uid int) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.n[uid]--; u.n[uid] <= 0 {
		delete(u.n, uid)
	}
}

func (p *Plane) refuseBusy(c net.Conn, st *state, uid int, dst netip.AddrPort, start time.Time) {
	reset(c)
	pkgs, _ := st.ix.Packages(uid)
	p.o.Emit(traffic.Event{Flow: &traffic.Flow{
		UID: uid, Package: first(pkgs), Dst: dst.String(),
		Exit: routing.ExitBlock, Reason: netplan.ReasonBusy, Start: start,
	}})
}
