package sipua

import (
	"context"
	"math/rand/v2"
	"net/netip"
	"time"

	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"

	"github.com/popcan-app/popcan/internal/voice"
)

const cancelWait = 3 * time.Second

type target struct {
	route
	ruri   sip.Uri
	from   sip.Uri
	to     sip.Uri
	auth   *sipgo.DigestAuth
	secure bool
	peer   netip.Addr
}

func (p *Phone) invite(ctx context.Context, t target) (*leg, int, error) {
	media := p.media()
	conn, err := p.route()
	if err != nil {
		return nil, 0, voice.ErrFailed
	}
	st := newStream(conn, p.log)
	local := media.PublicIP
	if !local.IsValid() {
		local = localIPFor(t.peer)
	}
	var key []byte
	if t.secure {
		key = newKey()
	}
	body := buildSDP(offerSpec(rand.Uint64N(1<<62), local, conn.Port(), key))
	tag := newID()
	callID := newID()

	req := sip.NewRequest(sip.INVITE, *t.ruri.Clone())
	req.AppendHeader(t.via())
	from := &sip.FromHeader{Address: t.from, Params: sip.NewParams()}
	from.Params.Add("tag", tag)
	cid := sip.CallIDHeader(callID)
	mf := sip.MaxForwardsHeader(70)
	req.AppendHeader(from)
	req.AppendHeader(&sip.ToHeader{Address: t.to, Params: sip.NewParams()})
	req.AppendHeader(&cid)
	req.AppendHeader(&sip.CSeqHeader{SeqNo: uint32(1 + rand.IntN(1<<15)), MethodName: sip.INVITE})
	req.AppendHeader(&mf)
	req.AppendHeader(t.contact.Clone())
	req.AppendHeader(sip.NewHeader("Allow", allowMethods))
	req.AppendHeader(sip.NewHeader("User-Agent", userAgent))
	req.AppendHeader(sip.NewHeader("Content-Type", "application/sdp"))
	req.SetBody(body)
	t.prepare(req)

	sctx, scancel := context.WithTimeout(context.Background(), attemptTimeout)
	defer scancel()
	tx, err := t.cli.TransactionRequest(sctx, req, keep)
	if err != nil {
		st.close()
		if connectError(err) == voice.RegCertificate {
			return nil, 0, voice.ErrCertificate
		}
		return nil, 0, voice.ErrUnreachable
	}
	limit := time.NewTimer(p.opts.DialLimit)
	defer limit.Stop()
	authTried := false
	for {
		select {
		case res := <-tx.Responses():
			switch {
			case res.IsProvisional():
				continue
			case res.IsSuccess():
				l, err := p.established(t, req, res, tx, st, body, key)
				return l, res.StatusCode, err
			case (res.StatusCode == sip.StatusUnauthorized || res.StatusCode == sip.StatusProxyAuthRequired) && t.auth != nil && !authTried:
				authTried = true
				ntx, err := t.cli.TransactionDigestAuth(sctx, req, res, *t.auth)
				if err != nil {
					st.close()
					return nil, res.StatusCode, voice.ErrAuth
				}
				tx = ntx
			default:
				st.close()
				return nil, res.StatusCode, statusError(res.StatusCode)
			}
		case <-tx.Done():
			st.close()
			return nil, 0, voice.ErrUnreachable
		case <-ctx.Done():
			p.cancelInvite(t, req, tx, body)
			st.close()
			return nil, 0, ctx.Err()
		case <-limit.C:
			p.cancelInvite(t, req, tx, body)
			st.close()
			return nil, 0, voice.ErrNoAnswer
		}
	}
}

func statusError(code int) error {
	switch code {
	case sip.StatusBusyHere, sip.StatusGlobalBusyEverywhere:
		return voice.ErrBusy
	case sip.StatusGlobalDecline:
		return voice.ErrDeclined
	case sip.StatusRequestTimeout, sip.StatusTemporarilyUnavailable, sip.StatusRequestTerminated:
		return voice.ErrNoAnswer
	case sip.StatusUnauthorized, sip.StatusProxyAuthRequired, sip.StatusForbidden:
		return voice.ErrAuth
	// Every server speaks G.711, so what it does not accept of an offer is its encryption, or that there is none.
	case sip.StatusNotAcceptableHere, sip.StatusGlobalNotAcceptable:
		return voice.ErrInsecure
	case sip.StatusUnsupportedMediaType, sip.StatusNotAcceptable:
		return voice.ErrCodec
	case sip.StatusNotFound, sip.StatusGone, sip.StatusAddressIncomplete, sip.StatusAmbiguous, sip.StatusGlobalDoesNotExistAnywhere:
		return voice.ErrNotFound
	case sip.StatusBadGateway, sip.StatusServiceUnavailable, sip.StatusGatewayTimeout:
		return voice.ErrUnreachable
	}
	return voice.ErrFailed
}

func (p *Phone) uacDialog(t target, req *sip.Request, res *sip.Response, body []byte) *dialog {
	remote := *t.ruri.Clone()
	if c := res.Contact(); c != nil && validTarget(c.Address) {
		remote = *c.Address.Clone()
	}
	d := &dialog{
		route:     t.route,
		callID:    string(*req.CallID()),
		localTag:  fromTag(req),
		remoteTag: fromTagOfTo(res),
		local:     t.from,
		remote:    t.to,
		target:    remote,
		routes:    routeSet(res.GetHeaders("Record-Route"), true),
		localSDP:  body,
		inviteSeq: req.CSeq().SeqNo,
		acked:     make(chan struct{}),
	}
	d.cseq.Store(req.CSeq().SeqNo)
	d.ack()
	return d
}

func fromTagOfTo(res *sip.Response) string {
	if to := res.To(); to != nil {
		t, _ := to.Params.Get("tag")
		return t
	}
	return ""
}

func (p *Phone) established(t target, req *sip.Request, res *sip.Response, tx sip.ClientTransaction, st *stream, body, key []byte) (*leg, error) {
	d := p.uacDialog(t, req, res, body)
	d.sendAck()
	tx.OnRetransmission(func(r *sip.Response) {
		if r.IsSuccess() {
			d.sendAck()
		}
	})
	fail := func(err error) (*leg, error) {
		st.close()
		ctx, cancel := context.WithTimeout(context.Background(), byeTimeout)
		defer cancel()
		d.bye(ctx)
		return nil, err
	}
	desc, err := parseSDP(res.Body())
	if err != nil {
		return fail(voice.ErrCodec)
	}
	sess, err := acceptAnswer(desc, t.secure, key)
	if err != nil {
		return fail(err)
	}
	l := newLeg(p, st, d)
	if err := st.start(sess, []netip.Addr{t.peer, desc.addr}, l.digit); err != nil {
		return fail(err)
	}
	p.remember(d)
	return l, nil
}

func (p *Phone) cancelInvite(t target, req *sip.Request, tx sip.ClientTransaction, body []byte) {
	c := sip.NewRequest(sip.CANCEL, *req.Recipient.Clone())
	c.AppendHeader(sip.HeaderClone(req.Via()))
	c.AppendHeader(sip.HeaderClone(req.From()))
	c.AppendHeader(sip.HeaderClone(req.To()))
	c.AppendHeader(sip.HeaderClone(req.CallID()))
	c.AppendHeader(&sip.CSeqHeader{SeqNo: req.CSeq().SeqNo, MethodName: sip.CANCEL})
	mf := sip.MaxForwardsHeader(70)
	c.AppendHeader(&mf)
	for _, r := range req.GetHeaders("Route") {
		c.AppendHeader(sip.HeaderClone(r))
	}
	c.SetBody(nil)
	t.prepare(c)
	ctx, cancel := context.WithTimeout(context.Background(), 2*cancelWait)
	defer cancel()
	cctx, ccancel := context.WithTimeout(ctx, cancelWait)
	_, _ = t.cli.Do(cctx, c, keep)
	ccancel()
	for {
		select {
		case res := <-tx.Responses():
			if res.IsProvisional() {
				continue
			}
			if res.IsSuccess() {
				d := p.uacDialog(t, req, res, body)
				d.sendAck()
				d.bye(ctx)
			}
			return
		case <-tx.Done():
			return
		case <-ctx.Done():
			return
		}
	}
}
