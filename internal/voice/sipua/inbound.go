package sipua

import (
	"context"
	"math/rand/v2"
	"net/netip"
	"sync"
	"time"

	"github.com/emiago/sipgo/sip"

	"github.com/popcan-app/popcan/internal/voice"
)

type inbound struct {
	account string
	from    voice.Party
	to      string
	secure  bool
	peer    netip.Addr
	route   route
}

type offerState int

const (
	offerRinging offerState = iota
	offerAnswered
	offerEnded
)

type offer struct {
	p    *Phone
	id   string
	in   inbound
	req  *sip.Request
	tx   sip.ServerTransaction
	st   *stream
	sess session
	dlg  *dialog
	desc description

	mu       sync.Mutex
	state    offerState
	ringed   bool
	gone     chan struct{}
	finished chan struct{}
}

func (p *Phone) inbound(req *sip.Request, tx sip.ServerTransaction, in inbound) {
	if !p.firstSight(req) {
		reply(tx, req, sip.StatusLoopDetected, "Loop Detected")
		return
	}
	desc, err := parseSDP(req.Body())
	if err != nil {
		reply(tx, req, sip.StatusNotAcceptableHere, "Not Acceptable Here")
		return
	}
	media := p.media()
	conn, err := listenRTP(media, in.peer.Is6())
	if err != nil {
		reply(tx, req, sip.StatusServiceUnavailable, "Service Unavailable")
		return
	}
	local := media.PublicIP
	if !local.IsValid() {
		local = localIPFor(in.peer)
	}
	var key []byte
	if in.secure || desc.proto == protoSAVP {
		key = newKey()
	}
	sess, sp, err := answerOffer(desc, in.secure, rand.Uint64N(1<<62), local, localPort(conn), key)
	if err != nil {
		_ = conn.Close()
		reply(tx, req, sip.StatusNotAcceptableHere, "Not Acceptable Here")
		return
	}
	if err := p.acquire(); err != nil {
		_ = conn.Close()
		reply(tx, req, sip.StatusBusyHere, "Busy Here")
		return
	}
	target := req.From().Address
	if c := req.Contact(); c != nil && validTarget(c.Address) {
		target = c.Address
	}
	d := &dialog{
		route:     in.route,
		callID:    string(*req.CallID()),
		localTag:  newID(),
		remoteTag: fromTag(req),
		local:     req.To().Address,
		remote:    req.From().Address,
		target:    *target.Clone(),
		routes:    routeSet(req.GetHeaders("Record-Route"), false),
		localSDP:  buildSDP(sp),
		acked:     make(chan struct{}),
	}
	d.cseq.Store(uint32(rand.IntN(1 << 16)))
	o := &offer{p: p, id: newID(), in: in, req: req, tx: tx, st: newStream(conn, p.log), sess: sess, dlg: d, desc: desc, gone: make(chan struct{}), finished: make(chan struct{})}

	p.mu.Lock()
	queued := false
	if !p.closed {
		select {
		case p.incoming <- o:
			p.offers[o] = struct{}{}
			queued = true
		default:
		}
	}
	p.mu.Unlock()
	if !queued {
		o.st.close()
		p.release()
		reply(tx, req, sip.StatusBusyHere, "Busy Here")
		p.log.Info("sipua: offer refused", "reason", "queue")
		return
	}
	p.log.Info("sipua: offer", "offer", o.id, "account", in.account)
	if !tx.OnCancel(func(*sip.Request) { go o.end(0) }) {
		o.end(0)
	}
	timer := time.NewTimer(p.opts.RingLimit)
	defer timer.Stop()
	select {
	case <-o.finished:
	case <-timer.C:
		o.end(voice.RejectUnavailable)
	case <-tx.Done():
		o.end(0)
	}
}

func validTarget(u sip.Uri) bool {
	return (u.Scheme == "sip" || u.Scheme == "sips") && u.Host != "" && u.Port >= 0 && u.Port <= 65535 && len(u.Host) <= 253
}

func (o *offer) ID() string            { return o.id }
func (o *offer) Account() string       { return o.in.account }
func (o *offer) From() voice.Party     { return o.in.from }
func (o *offer) To() string            { return o.in.to }
func (o *offer) Gone() <-chan struct{} { return o.gone }

func (o *offer) response(code int, reason string, body []byte) *sip.Response {
	res := sip.NewResponseFromRequest(o.req, code, reason, body)
	if to := res.To(); to != nil {
		to.Params.Add("tag", o.dlg.localTag)
	}
	res.AppendHeader(o.dlg.contact.Clone())
	if body != nil {
		res.AppendHeader(sip.NewHeader("Content-Type", "application/sdp"))
	}
	return res
}

func (o *offer) Ring(context.Context) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.state != offerRinging {
		return voice.ErrClosed
	}
	if !o.ringed {
		if err := o.tx.Respond(o.response(sip.StatusRinging, "Ringing", nil)); err != nil {
			return voice.ErrClosed
		}
		o.ringed = true
	}
	return nil
}

func (o *offer) Answer(context.Context) (voice.Leg, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.state != offerRinging {
		return nil, voice.ErrClosed
	}
	l := newLeg(o.p, o.st, o.dlg)
	if err := o.st.start(o.sess, []netip.Addr{o.in.peer, o.desc.addr}, l.digit); err != nil {
		o.closeLocked(sip.StatusNotAcceptableHere, "Not Acceptable Here")
		return nil, err
	}
	o.p.remember(o.dlg)
	res := o.response(sip.StatusOK, "OK", o.dlg.localSDP)
	if err := o.tx.Respond(res); err != nil {
		o.p.forget(o.dlg)
		o.closeLocked(0, "")
		return nil, voice.ErrClosed
	}
	o.state = offerAnswered
	o.p.mu.Lock()
	delete(o.p.offers, o)
	o.p.mu.Unlock()
	close(o.finished)
	go o.awaitAck(res, l)
	o.p.log.Info("sipua: call connected", "leg", l.id, "offer", o.id, "direction", "in")
	return l, nil
}

func (o *offer) Reject(_ context.Context, r voice.Rejection) error {
	switch r {
	case voice.RejectBusy, voice.RejectDecline, voice.RejectUnavailable:
	default:
		return voice.ErrInvalid
	}
	if !o.end(r) {
		return voice.ErrClosed
	}
	return nil
}

func (o *offer) finish(r voice.Rejection) { o.end(r) }

func (o *offer) end(r voice.Rejection) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.state != offerRinging {
		return false
	}
	reason := map[voice.Rejection]string{voice.RejectBusy: "Busy Here", voice.RejectDecline: "Decline", voice.RejectUnavailable: "Temporarily Unavailable"}[r]
	o.closeLocked(int(r), reason)
	return true
}

func (o *offer) closeLocked(code int, reason string) {
	if code != 0 {
		_ = o.tx.Respond(o.response(code, reason, nil))
	}
	o.state = offerEnded
	o.st.close()
	o.p.release()
	o.p.mu.Lock()
	delete(o.p.offers, o)
	o.p.mu.Unlock()
	close(o.gone)
	close(o.finished)
	o.p.log.Info("sipua: offer ended", "offer", o.id, "code", code)
}

func (o *offer) awaitAck(res *sip.Response, l *leg) {
	interval := sip.T1
	deadline := time.NewTimer(64 * sip.T1)
	defer deadline.Stop()
	resend := time.NewTimer(interval)
	defer resend.Stop()
	reliable := sip.IsReliable(o.req.Transport())
	for {
		select {
		case <-o.dlg.acked:
			return
		case <-o.tx.Acks():
			o.dlg.ack()
			return
		case <-l.done:
			return
		case <-resend.C:
			if !reliable {
				_ = o.tx.Respond(res)
			}
			interval = min(2*interval, sip.T2)
			resend.Reset(interval)
		case <-deadline.C:
			l.end(context.Background(), true)
			return
		}
	}
}
