package siptest

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"
)

type Registration struct {
	Port          int
	AOR           string
	User          string
	Password      string
	Transport     string
	Agent         string
	Authorization string
}

type Registered struct {
	Code          int
	Authorization string
	Challenge     string
}

func (p *Provider) Register(ctx context.Context, r Registration) (Registered, error) {
	if r.Transport == "" {
		r.Transport = "UDP"
	}
	req := sip.NewRequest(sip.REGISTER, sip.Uri{Scheme: "sip", Host: "127.0.0.1", Port: r.Port})
	req.SetTransport(r.Transport)
	from := &sip.FromHeader{Address: sip.Uri{Scheme: "sip", User: r.AOR, Host: "popcan.test"}, Params: sip.NewParams()}
	from.Params.Add("tag", newID())
	req.AppendHeader(from)
	req.AppendHeader(&sip.ToHeader{Address: sip.Uri{Scheme: "sip", User: r.AOR, Host: "popcan.test"}, Params: sip.NewParams()})
	c := &sip.ContactHeader{Address: sip.Uri{Scheme: "sip", User: "dev" + strconv.Itoa(p.UDPPort()), Host: "127.0.0.1", Port: p.UDPPort()}}
	if strings.EqualFold(r.Transport, "TLS") {
		c.Address.Port = p.TLSPort()
		c.Address.UriParams = sip.NewParams()
		c.Address.UriParams.Add("transport", "tls")
	}
	req.AppendHeader(c)
	req.AppendHeader(sip.NewHeader("Expires", "600"))
	if r.Agent != "" {
		req.AppendHeader(sip.NewHeader("User-Agent", r.Agent))
	}
	if r.Authorization != "" {
		req.AppendHeader(sip.NewHeader("Authorization", r.Authorization))
	}
	res, err := p.cli.Do(ctx, req)
	if err != nil {
		return Registered{}, err
	}
	if res.StatusCode == sip.StatusUnauthorized && r.Authorization == "" {
		if res, err = p.cli.DoDigestAuth(ctx, req, res, sipgo.DigestAuth{Username: r.User, Password: r.Password}); err != nil {
			return Registered{}, err
		}
	}
	out := Registered{Code: res.StatusCode}
	if h := req.GetHeader("Authorization"); h != nil {
		out.Authorization = h.Value()
	}
	if h := res.GetHeader("WWW-Authenticate"); h != nil {
		out.Challenge = h.Value()
	}
	return out, nil
}

func (p *Provider) raw(ctx context.Context, msgs ...string) error {
	b, err := p.binding(ctx)
	if err != nil {
		return err
	}
	var d net.Dialer
	c, err := d.DialContext(ctx, "udp", b.source)
	if err != nil {
		return err
	}
	defer c.Close()
	for _, m := range msgs {
		if _, err := c.Write([]byte(m)); err != nil {
			return err
		}
	}
	return nil
}

func (p *Provider) rawInvite(user, extraHeaders, body string) string {
	p.mu.Lock()
	var b binding
	for _, v := range p.bindings {
		b = v
	}
	p.mu.Unlock()
	host := net.JoinHostPort(b.uri.Host, strconv.Itoa(b.uri.Port))
	return "INVITE sip:" + user + "@" + host + " SIP/2.0\r\n" +
		"Via: SIP/2.0/UDP 127.0.0.1:9;branch=z9hG4bK" + newID() + ";rport\r\n" +
		"From: <sip:+15550100@far.example>;tag=" + newID() + "\r\n" +
		"To: <sip:+15550199@far.example>\r\n" +
		"Call-ID: " + newID() + "\r\n" +
		"CSeq: 1 INVITE\r\n" +
		"Max-Forwards: 70\r\n" +
		"Contact: <sip:x@127.0.0.1:9>\r\n" +
		"Content-Type: application/sdp\r\n" +
		extraHeaders +
		"Content-Length: " + strconv.Itoa(len(body)) + "\r\n\r\n" + body
}

const goodSDP = "v=0\r\no=x 1 1 IN IP4 127.0.0.1\r\ns=x\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio 40000 RTP/AVP 0\r\n"

func flip(tok string) string {
	if tok == "" {
		return "x"
	}
	const hexd = "0123456789abcdef"
	last := tok[len(tok)-1]
	return tok[:len(tok)-1] + string(hexd[(strings.IndexByte(hexd, last)+1)%16])
}

func (p *Provider) Stranger(ctx context.Context) error {
	tok := p.Token()
	return p.raw(ctx,
		p.rawInvite("intruder", "", goodSDP),
		p.rawInvite(flip(tok), "", goodSDP),
		p.rawInvite(strings.ToUpper(tok), "", goodSDP),
		p.rawInvite("", "", goodSDP),
	)
}

func (p *Provider) Replay(ctx context.Context) error {
	p.mu.Lock()
	last := p.lastInvite
	p.mu.Unlock()
	if last == "" {
		return errors.New("nothing to replay")
	}
	return p.raw(ctx, last)
}

func (p *Provider) Malformed(ctx context.Context) error {
	tok := p.Token()
	good := p.rawInvite(tok, "", goodSDP)
	msgs := []string{
		"\x00\x01\x02garbage\r\n\r\n",
		strings.Replace(good, "Call-ID:", "X-Call-ID:", 1),
		strings.Replace(good, "Via:", "X-Via:", 1),
		strings.Replace(good, "CSeq: 1 INVITE", "CSeq: abc INVITE", 1),
		strings.Replace(good, "Content-Length: ", "Content-Length: 9", 1),
		p.rawInvite(tok, "", "v=0\r\nthis is not sdp\r\n"),
		p.rawInvite(tok, "", strings.Replace(goodSDP, "RTP/AVP 0", "RTP/AVP 18", 1)),
		p.rawInvite(tok, "", strings.Replace(goodSDP, "m=audio 40000", "m=video 40000", 1)),
		p.rawInvite(tok, "", strings.Repeat("m=audio 1 RTP/AVP 0\r\n", 100)),
		p.rawInvite(tok, "From: <sip:a@b>;tag=1\r\n", goodSDP),
		strings.Replace(good, "SIP/2.0\r\n", "SIP/3.0\r\n", 1),
		"INVITE tel:+1555 SIP/2.0\r\n\r\n",
	}
	return p.raw(ctx, msgs...)
}

func (p *Provider) Oversized(ctx context.Context) error {
	tok := p.Token()
	var many strings.Builder
	for i := range 100 {
		fmt.Fprintf(&many, "X-Pad-%d: x\r\n", i)
	}
	bigSDP := goodSDP + strings.Repeat("a=x-pad:"+strings.Repeat("y", 100)+"\r\n", 42)
	return p.raw(ctx,
		p.rawInvite(tok, "X-Big: "+strings.Repeat("z", 8500)+"\r\n", goodSDP),
		p.rawInvite(tok, many.String(), goodSDP),
		p.rawInvite(tok, "", bigSDP),
		p.rawInvite(tok, strings.Repeat("Via: SIP/2.0/UDP 127.0.0.1:9;branch=z9hG4bKx\r\n", 20), goodSDP),
	)
}
