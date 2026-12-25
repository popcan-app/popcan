package netdata

import (
	"context"
	"net/netip"
	"time"

	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

const (
	minNameTTL = 30 * time.Second
	maxNameTTL = time.Hour
)

type dnsCtx struct {
	st    *state
	q     traffic.DNSQuestion
	tcp   bool
	uid   int
	start time.Time
	ev    traffic.DNSQuery
}

func (p *Plane) answer(ctx context.Context, kind dnsKind, msg []byte, peer, dst netip.AddrPort, tcp bool) []byte {
	st := p.cur.Load()
	limit := traffic.DNSMaxUDP
	if tcp {
		limit = traffic.DNSMaxMessage
	}
	q, err := traffic.ParseDNSQuestion(msg, limit)
	if err != nil {
		return nil
	}
	if st == nil {
		return q.Reply(traffic.RcodeRefused, false)
	}
	var uid int
	var ok bool
	if tcp {
		uid, ok = p.o.Owners.TCP(peer, dst)
	} else {
		uid, ok = p.o.Owners.UDP(peer)
	}
	uid = p.owner(uid, ok, "")
	dc := &dnsCtx{st: st, q: q, tcp: tcp, uid: uid, start: p.now()}
	dc.ev = traffic.DNSQuery{UID: uid, Name: q.Name, Type: q.Type, Exit: routing.ExitDirect, Time: dc.start}
	if pk, known := st.ix.Packages(uid); known {
		dc.ev.Package = first(pk)
	}
	var out []byte
	if id := p.listed(st, q.Name); id != "" {
		dc.ev.Blocked = id
		out = p.reply(dc, traffic.RcodeNXDomain)
	} else if kind == dnsSteer && systemUID(uid) {
		out = p.steerDNS(ctx, dc)
	} else {
		out = p.routeDNS(ctx, dc)
	}
	return out
}

func systemUID(uid int) bool { return uid >= 0 && uid%100000 < 10000 }

func (p *Plane) listed(st *state, name string) string {
	if st.allow.Match(name) {
		return ""
	}
	for _, b := range st.lists {
		if b.Match(name) {
			return b.ID
		}
	}
	return ""
}

func (p *Plane) reply(dc *dnsCtx, rcode int) []byte {
	dc.ev.Rcode = rcode
	p.emitDNS(dc)
	return dc.q.Reply(rcode, false)
}

func (p *Plane) relay(dc *dnsCtx, res dnsResult) []byte {
	dc.ev.Rcode = res.ans.Rcode
	p.emitDNS(dc)
	if !dc.tcp && len(res.msg) > traffic.DNSMaxUDP {
		return dc.q.Reply(traffic.RcodeSuccess, true)
	}
	return traffic.WithDNSID(res.msg, dc.q.ID)
}

func (p *Plane) emitDNS(dc *dnsCtx) {
	ms := int(p.now().Sub(dc.start) / time.Millisecond)
	dc.ev.Ms = min(max(ms, 0), 60_000)
	ev := dc.ev
	p.o.Emit(traffic.Event{DNS: &ev})
}

func (p *Plane) steerDNS(ctx context.Context, dc *dnsCtx) []byte {
	res, err := p.resolve(ctx, dc.st, dc.q)
	if err != nil {
		return p.reply(dc, traffic.RcodeServFail)
	}
	return p.relay(dc, res)
}
