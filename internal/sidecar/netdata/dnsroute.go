package netdata

import (
	"context"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

func (p *Plane) routeDNS(ctx context.Context, dc *dnsCtx) []byte {
	st := dc.st
	d := p.decide(st, netplan.Conn{UID: dc.uid, Host: dc.q.Name, Time: dc.start})
	dc.ev.Exit = d.Exit
	if len(d.Packages) > 0 {
		dc.ev.Package = d.Packages[0]
	}
	switch d.Exit {
	case routing.ExitBlock:
		return p.reply(dc, traffic.RcodeRefused)
	case routing.ExitDirect:
		return p.direct(ctx, dc)
	}
	if dc.q.Type == traffic.DNSTypeAAAA {
		return p.reply(dc, traffic.RcodeSuccess)
	}
	servers := st.exitDNS[d.Exit]
	if !st.cfg.DNS.VPNDNS || len(servers) == 0 {
		return p.direct(ctx, dc)
	}
	res, err := p.exitDNS(ctx, st, d.Exit, servers, dc.q)
	if err == nil {
		p.remember(dc, res)
		return p.relay(dc, res)
	}
	ref, ok := errors.AsType[*Refusal](err)
	if !ok {
		return p.reply(dc, traffic.RcodeServFail)
	}
	dc.ev.Exit = st.ix.AfterRefusal(ref.Reason)
	if dc.ev.Exit != routing.ExitDirect {
		return p.reply(dc, traffic.RcodeRefused)
	}
	return p.direct(ctx, dc)
}

func (p *Plane) direct(ctx context.Context, dc *dnsCtx) []byte {
	res, err := p.resolve(ctx, dc.st, dc.q)
	if err != nil {
		return p.reply(dc, traffic.RcodeServFail)
	}
	p.remember(dc, res)
	return p.relay(dc, res)
}

func (p *Plane) remember(dc *dnsCtx, res dnsResult) {
	if dc.uid < 0 || len(res.ans.Addrs) == 0 {
		return
	}
	ttl := min(max(time.Duration(res.ans.TTL)*time.Second, minNameTTL), maxNameTTL)
	exp := p.now().Add(ttl)
	for _, a := range res.ans.Addrs {
		p.names.put(nameKey{dc.uid, a.Unmap()}, dc.q.Name, exp)
	}
}
