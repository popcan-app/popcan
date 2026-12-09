package sipua

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"

	"github.com/popcan-app/popcan/internal/voice"
)

const maxRoutes = 8

type route struct {
	cli       *sipgo.Client
	dest      string
	transport string
	laddr     sip.Addr
	viaHost   string
	viaPort   int
	contact   sip.ContactHeader
}

func (r route) via() *sip.ViaHeader {
	v := &sip.ViaHeader{ProtocolName: "SIP", ProtocolVersion: "2.0", Transport: r.transport, Host: r.viaHost, Port: r.viaPort, Params: sip.NewParams()}
	v.Params.Add("branch", sip.GenerateBranchN(16))
	v.Params.Add("rport", "")
	return v
}

func (r route) prepare(req *sip.Request) {
	req.SetTransport(r.transport)
	req.SetDestination(r.dest)
	if r.laddr.IP != nil {
		r.laddr.Copy(&req.Laddr)
	}
}

type dialog struct {
	route
	callID    string
	localTag  string
	remoteTag string
	local     sip.Uri
	remote    sip.Uri
	target    sip.Uri
	routes    []string
	localSDP  []byte
	cseq      atomic.Uint32
	inviteSeq uint32
	leg       *leg

	ackOnce sync.Once
	acked   chan struct{}
}

func keep(*sipgo.Client, *sip.Request) error { return nil }

func (d *dialog) key() string { return d.callID + "\x00" + d.localTag }

func (d *dialog) request(method sip.RequestMethod, seq uint32) *sip.Request {
	req := sip.NewRequest(method, *d.target.Clone())
	req.AppendHeader(d.via())
	from := &sip.FromHeader{Address: d.local, Params: sip.NewParams()}
	from.Params.Add("tag", d.localTag)
	to := &sip.ToHeader{Address: d.remote, Params: sip.NewParams()}
	to.Params.Add("tag", d.remoteTag)
	cid := sip.CallIDHeader(d.callID)
	mf := sip.MaxForwardsHeader(70)
	req.AppendHeader(from)
	req.AppendHeader(to)
	req.AppendHeader(&cid)
	req.AppendHeader(&sip.CSeqHeader{SeqNo: seq, MethodName: method})
	req.AppendHeader(&mf)
	for _, r := range d.routes {
		req.AppendHeader(sip.NewHeader("Route", r))
	}
	req.AppendHeader(d.contact.Clone())
	req.SetBody(nil)
	d.prepare(req)
	return req
}

func (d *dialog) ack() {
	d.ackOnce.Do(func() { close(d.acked) })
}

func (d *dialog) sendAck() {
	_ = d.cli.WriteRequest(d.request(sip.ACK, d.inviteSeq), keep)
}

func (d *dialog) bye(ctx context.Context) {
	_, _ = d.cli.Do(ctx, d.request(sip.BYE, d.cseq.Add(1)), keep)
}

func (d *dialog) info(ctx context.Context, digit rune) error {
	req := d.request(sip.INFO, d.cseq.Add(1))
	req.AppendHeader(sip.NewHeader("Content-Type", "application/dtmf-relay"))
	req.SetBody([]byte("Signal=" + string(digit) + "\r\nDuration=160\r\n"))
	res, err := d.cli.Do(ctx, req, keep)
	if err != nil {
		return voice.ErrFailed
	}
	if !res.IsSuccess() {
		return voice.ErrFailed
	}
	return nil
}

func routeSet(hs []sip.Header, reverse bool) []string {
	var out []string
	for _, h := range hs {
		for v := range strings.SplitSeq(h.Value(), ",") {
			v = strings.TrimSpace(v)
			if v != "" && len(out) < maxRoutes {
				out = append(out, v)
			}
		}
	}
	if reverse {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out
}

func toTag(req *sip.Request) string {
	if to := req.To(); to != nil {
		t, _ := to.Params.Get("tag")
		return t
	}
	return ""
}

func fromTag(m interface{ From() *sip.FromHeader }) string {
	if f := m.From(); f != nil {
		t, _ := f.Params.Get("tag")
		return t
	}
	return ""
}

func (p *Phone) inDialog(req *sip.Request, tx sip.ServerTransaction) {
	d := p.lookup(req)
	if d == nil {
		if !req.IsAck() {
			reply(tx, req, sip.StatusCallTransactionDoesNotExists, "Call Does Not Exist")
		}
		return
	}
	switch req.Method {
	case sip.ACK:
		d.ack()
	case sip.BYE:
		reply(tx, req, sip.StatusOK, "OK")
		if d.leg != nil {
			go d.leg.end(context.Background(), false)
		}
	case sip.INFO:
		reply(tx, req, sip.StatusOK, "OK")
		if d.leg != nil {
			if r, ok := parseInfoDigit(req); ok {
				d.leg.digit(r)
			}
		}
	case sip.INVITE, sip.UPDATE:
		res := sip.NewResponseFromRequest(req, sip.StatusOK, "OK", d.localSDP)
		res.AppendHeader(sip.NewHeader("Content-Type", "application/sdp"))
		res.AppendHeader(d.contact.Clone())
		_ = tx.Respond(res)
	default:
		reply(tx, req, sip.StatusMethodNotAllowed, "Method Not Allowed")
	}
}

func (p *Phone) lookup(req *sip.Request) *dialog {
	cid := req.CallID()
	if cid == nil {
		return nil
	}
	p.mu.Lock()
	d := p.dialogs[string(*cid)+"\x00"+toTag(req)]
	p.mu.Unlock()
	if d == nil || d.remoteTag != fromTag(req) {
		return nil
	}
	return d
}

func (p *Phone) remember(d *dialog) {
	p.mu.Lock()
	p.dialogs[d.key()] = d
	p.mu.Unlock()
}

func (p *Phone) forget(d *dialog) {
	p.mu.Lock()
	if p.dialogs[d.key()] == d {
		delete(p.dialogs, d.key())
	}
	p.mu.Unlock()
}
