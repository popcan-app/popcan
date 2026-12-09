package siptest

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"

	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"

	"github.com/popcan-app/popcan/internal/voice/voicetest"
)

type Target struct {
	Port      int
	User      string
	Transport string
	AuthUser  string
	Password  string
}

func (p *Provider) Call(ctx context.Context, c voicetest.Call) (voicetest.Outbound, error) {
	b, err := p.binding(ctx)
	if err != nil {
		return nil, err
	}
	return p.invite(ctx, b.uri, b.source, b.transport, c, "", "")
}

func (p *Provider) Invite(ctx context.Context, to Target, c voicetest.Call) (voicetest.Outbound, error) {
	dest := net.JoinHostPort("127.0.0.1", strconv.Itoa(to.Port))
	return p.invite(ctx, sip.Uri{Scheme: "sip", User: to.User, Host: "127.0.0.1", Port: to.Port}, dest, to.Transport, c, to.AuthUser, to.Password)
}

func (p *Provider) invite(ctx context.Context, ruri sip.Uri, dest, transport string, c voicetest.Call, user, pass string) (*outbound, error) {
	conn, err := listen()
	if err != nil {
		return nil, err
	}
	tlsT := strings.EqualFold(transport, "TLS")
	secure := tlsT && !c.Plain
	var key []byte
	proto := protoAVP
	if secure {
		key, proto = newKey(), protoSAVP
	}
	body := buildSDP(portOf(conn), proto, []format{{"PCMA", 8}, {"PCMU", 0}}, offerTE, key, 3)
	req := sip.NewRequest(sip.INVITE, *ruri.Clone())
	req.SetTransport(strings.ToUpper(transport))
	req.SetDestination(dest)
	from := &sip.FromHeader{DisplayName: c.Name, Address: sip.Uri{Scheme: "sip", User: c.From, Host: Domain}, Params: sip.NewParams()}
	if c.Anonymous {
		from = &sip.FromHeader{DisplayName: "Anonymous", Address: sip.Uri{Scheme: "sip", User: "anonymous", Host: "anonymous.invalid"}, Params: sip.NewParams()}
		req.AppendHeader(sip.NewHeader("Privacy", "id"))
	}
	from.Params.Add("tag", sip.GenerateTagN(12))
	req.AppendHeader(from)
	req.AppendHeader(&sip.ToHeader{Address: sip.Uri{Scheme: "sip", User: c.To, Host: Domain}, Params: sip.NewParams()})
	req.AppendHeader(p.contact(transport))
	req.AppendHeader(sip.NewHeader("Content-Type", "application/sdp"))
	req.SetBody(body)
	sess, err := p.dc.WriteInvite(ctx, req)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	p.mu.Lock()
	p.lastInvite = req.String()
	p.mu.Unlock()
	wctx, cancel := context.WithCancel(context.Background())
	out := &outbound{sess: sess, conn: conn, key: key, secure: secure, ringing: make(chan struct{}), result: make(chan result, 1), cancel: cancel}
	go out.wait(wctx, user, pass)
	return out, nil
}

func (p *Provider) contact(transport string) *sip.ContactHeader {
	c := &sip.ContactHeader{Address: sip.Uri{Scheme: "sip", User: "far", Host: "127.0.0.1", Port: p.UDPPort()}}
	if strings.EqualFold(transport, "TLS") {
		c.Address.Port = p.TLSPort()
		c.Address.UriParams = sip.NewParams()
		c.Address.UriParams.Add("transport", "tls")
	}
	return c
}

type result struct {
	leg  voicetest.Leg
	code int
	err  error
}

type outbound struct {
	sess    *sipgo.DialogClientSession
	conn    *net.UDPConn
	key     []byte
	secure  bool
	ringing chan struct{}
	ringed  sync.Once
	result  chan result
	cancel  context.CancelFunc
	gotMu   sync.Mutex
	got     *result
}

func (o *outbound) wait(ctx context.Context, user, pass string) {
	err := o.sess.WaitAnswer(ctx, sipgo.AnswerOptions{
		Username: user, Password: pass,
		OnResponse: func(r *sip.Response) error {
			if r.StatusCode == 180 {
				o.ringed.Do(func() { close(o.ringing) })
			}
			return nil
		},
	})
	var de *sipgo.ErrDialogResponse
	switch {
	case err == nil:
	case errors.As(err, &de):
		_ = o.conn.Close()
		o.result <- result{code: de.Res.StatusCode}
		return
	case ctx.Err() != nil:
		_ = o.conn.Close()
		code := 0
		if r := o.sess.InviteResponse; r != nil {
			code = r.StatusCode
		}
		o.result <- result{code: code}
		return
	default:
		_ = o.conn.Close()
		o.result <- result{err: err}
		return
	}
	if err := o.sess.Ack(context.Background()); err != nil {
		_ = o.conn.Close()
		o.result <- result{err: err}
		return
	}
	ans, err := parseSDP(o.sess.InviteResponse.Body())
	if err != nil {
		_ = o.conn.Close()
		o.result <- result{err: err}
		return
	}
	var sendKey, recvKey []byte
	if o.secure {
		if ans.key == nil {
			_ = o.conn.Close()
			o.result <- result{err: errors.New("answer without crypto")}
			return
		}
		sendKey, recvKey = o.key, ans.key
	}
	l, err := newLeg(o.conn, ans.remote, ans.audio[0], ans.te, sendKey, recvKey, o.sess.Context().Done(), o.sess.Bye)
	o.result <- result{leg: l, code: 200, err: err}
}

func (o *outbound) Ringing() <-chan struct{} { return o.ringing }

func (o *outbound) Result(ctx context.Context) (voicetest.Leg, int, error) {
	o.gotMu.Lock()
	defer o.gotMu.Unlock()
	if o.got == nil {
		select {
		case r := <-o.result:
			o.got = &r
		case <-ctx.Done():
			return nil, 0, ctx.Err()
		}
	}
	return o.got.leg, o.got.code, o.got.err
}

func (o *outbound) Cancel(context.Context) error {
	o.cancel()
	return nil
}

type inbound struct {
	p     *Provider
	req   *sip.Request
	dlg   *sipgo.DialogServerSession
	final chan struct{}
	once  sync.Once
}

func (in *inbound) To() string   { return in.req.Recipient.User }
func (in *inbound) From() string { return in.req.From().Address.User }

func (in *inbound) Ring(context.Context) error {
	return in.dlg.Respond(180, "Ringing", nil)
}

func (in *inbound) Cancelled() <-chan struct{} { return in.dlg.Context().Done() }

func (in *inbound) Reject(_ context.Context, code int) error {
	defer in.once.Do(func() { close(in.final) })
	return in.dlg.Respond(code, "Rejected", nil)
}

func (in *inbound) Answer(context.Context) (voicetest.Leg, error) {
	defer in.once.Do(func() { close(in.final) })
	offer, err := parseSDP(in.req.Body())
	if err != nil {
		return nil, err
	}
	conn, err := listen()
	if err != nil {
		return nil, err
	}
	plain := in.p.plain.Load()
	var key, recvKey []byte
	proto := offer.proto
	if offer.key != nil && !plain {
		key, recvKey = newKey(), offer.key
	}
	if plain {
		proto = protoAVP
	}
	body := buildSDP(portOf(conn), proto, offer.audio[:1], offer.te, key, 1)
	if err := in.dlg.Respond(200, "OK", body, sip.NewHeader("Content-Type", "application/sdp"), in.p.contact(in.req.Transport())); err != nil && in.dlg.Context().Err() == nil {
		_ = conn.Close()
		return nil, err
	}
	return newLeg(conn, offer.remote, offer.audio[0], offer.te, key, recvKey, in.dlg.Context().Done(), in.dlg.Bye)
}
