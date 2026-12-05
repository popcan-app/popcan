package traffic

import (
	"bytes"
	"errors"
	"net/netip"
	"strings"

	"golang.org/x/net/dns/dnsmessage"
)

const (
	DNSMaxUDP      = 512
	DNSMaxMessage  = 65535
	DNSMaxAnswers  = 64
	DNSMaxTTL      = 86400
	dnsMaxSections = 128
	maxHTTPHead    = 16 << 10
)

const (
	RcodeSuccess  = 0
	RcodeFormErr  = 1
	RcodeServFail = 2
	RcodeNXDomain = 3
	RcodeRefused  = 5
)

const (
	DNSTypeA    uint16 = 1
	DNSTypeAAAA uint16 = 28
)

var (
	ErrDNS      = errors.New("traffic: bad dns message")
	ErrHTTPHost = errors.New("traffic: no http host")
)

type DNSQuestion struct {
	ID    uint16
	Name  string
	Type  uint16
	Class uint16
}

type DNSAnswer struct {
	Rcode     int
	Addrs     []netip.Addr
	TTL       uint32
	Truncated bool
}

func DNSName(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSuffix(s, "."))
	if s == "" || len(s) > 253 {
		return "", false
	}
	label := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '.':
			if label == 0 {
				return "", false
			}
			label = 0
			continue
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '_':
		default:
			return "", false
		}
		label++
		if label > 63 {
			return "", false
		}
	}
	return s, label > 0
}

func ParseDNSQuestion(b []byte, limit int) (DNSQuestion, error) {
	var q DNSQuestion
	if len(b) < 12 || len(b) > limit || limit > DNSMaxMessage {
		return q, ErrDNS
	}
	var p dnsmessage.Parser
	h, err := p.Start(b)
	if err != nil || h.Response || h.OpCode != 0 {
		return q, ErrDNS
	}
	if b[4] != 0 || b[5] != 1 || b[6] != 0 || b[7] != 0 || b[8] != 0 || b[9] != 0 || b[10] != 0 || b[11] > 1 {
		return q, ErrDNS
	}
	qq, err := p.Question()
	if err != nil {
		return q, ErrDNS
	}
	name, ok := DNSName(qq.Name.String())
	if !ok || qq.Class != dnsmessage.ClassINET {
		return q, ErrDNS
	}
	return DNSQuestion{ID: h.ID, Name: name, Type: uint16(qq.Type), Class: uint16(qq.Class)}, nil
}

func (q DNSQuestion) question() (dnsmessage.Question, error) {
	n, err := dnsmessage.NewName(q.Name + ".")
	if err != nil {
		return dnsmessage.Question{}, ErrDNS
	}
	return dnsmessage.Question{Name: n, Type: dnsmessage.Type(q.Type), Class: dnsmessage.Class(q.Class)}, nil
}

func (q DNSQuestion) Query(id uint16) ([]byte, error) {
	qq, err := q.question()
	if err != nil {
		return nil, err
	}
	b := dnsmessage.NewBuilder(make([]byte, 0, 64), dnsmessage.Header{ID: id, RecursionDesired: true})
	if b.StartQuestions() != nil || b.Question(qq) != nil {
		return nil, ErrDNS
	}
	return b.Finish()
}

func (q DNSQuestion) Reply(rcode int, truncated bool) []byte {
	h := dnsmessage.Header{
		ID: q.ID, Response: true, RecursionDesired: true, RecursionAvailable: true,
		RCode: dnsmessage.RCode(rcode), Truncated: truncated,
	}
	b := dnsmessage.NewBuilder(make([]byte, 0, 64), h)
	if qq, err := q.question(); err == nil && b.StartQuestions() == nil && b.Question(qq) == nil {
		if out, err := b.Finish(); err == nil {
			return out
		}
	}
	return []byte{byte(q.ID >> 8), byte(q.ID), 0x81, 0x80 | byte(rcode&0x0f), 0, 0, 0, 0, 0, 0, 0, 0}
}

func ParseDNSAnswer(b []byte, limit int, q DNSQuestion, id uint16) (DNSAnswer, error) {
	var a DNSAnswer
	if len(b) < 12 || len(b) > limit || limit > DNSMaxMessage {
		return a, ErrDNS
	}
	var p dnsmessage.Parser
	h, err := p.Start(b)
	if err != nil || !h.Response || h.ID != id || h.OpCode != 0 {
		return a, ErrDNS
	}
	a.Rcode, a.Truncated = int(h.RCode), h.Truncated
	if b[4] != 0 || b[5] != 1 {
		return a, ErrDNS
	}
	qq, err := p.Question()
	if err != nil {
		return a, ErrDNS
	}
	name, ok := DNSName(qq.Name.String())
	if !ok || name != q.Name || uint16(qq.Type) != q.Type || uint16(qq.Class) != q.Class {
		return a, ErrDNS
	}
	if err := p.SkipAllQuestions(); err != nil {
		return a, ErrDNS
	}
	if a.Truncated {
		return a, nil
	}
	ttl := uint32(DNSMaxTTL)
	for n := 0; ; n++ {
		rh, err := p.AnswerHeader()
		if errors.Is(err, dnsmessage.ErrSectionDone) {
			break
		}
		if err != nil || n >= DNSMaxAnswers {
			return DNSAnswer{}, ErrDNS
		}
		switch {
		case rh.Type == dnsmessage.TypeA && rh.Class == dnsmessage.ClassINET:
			r, err := p.AResource()
			if err != nil {
				return DNSAnswer{}, ErrDNS
			}
			a.Addrs = append(a.Addrs, netip.AddrFrom4(r.A))
		case rh.Type == dnsmessage.TypeAAAA && rh.Class == dnsmessage.ClassINET:
			r, err := p.AAAAResource()
			if err != nil {
				return DNSAnswer{}, ErrDNS
			}
			a.Addrs = append(a.Addrs, netip.AddrFrom16(r.AAAA))
		default:
			if p.SkipAnswer() != nil {
				return DNSAnswer{}, ErrDNS
			}
		}
		ttl = min(ttl, rh.TTL)
	}
	for n := 0; ; n++ {
		if n > dnsMaxSections {
			return DNSAnswer{}, ErrDNS
		}
		_, err := p.AuthorityHeader()
		if errors.Is(err, dnsmessage.ErrSectionDone) {
			break
		}
		if err != nil || p.SkipAuthority() != nil {
			return DNSAnswer{}, ErrDNS
		}
	}
	a.TTL = ttl
	return a, nil
}

func WithDNSID(b []byte, id uint16) []byte {
	if len(b) < 2 {
		return nil
	}
	out := bytes.Clone(b)
	out[0], out[1] = byte(id>>8), byte(id)
	return out
}

func HTTPHost(b []byte) (string, error) {
	if len(b) > maxHTTPHead {
		b = b[:maxHTTPHead]
	}
	line, rest, ok := bytes.Cut(b, []byte("\r\n"))
	if !ok {
		return "", ErrHTTPHost
	}
	method, _, ok := bytes.Cut(line, []byte(" "))
	if !ok || len(method) == 0 || len(method) > 16 {
		return "", ErrHTTPHost
	}
	for _, c := range method {
		if c < 'A' || c > 'Z' {
			return "", ErrHTTPHost
		}
	}
	for len(rest) > 0 {
		line, rest, ok = bytes.Cut(rest, []byte("\r\n"))
		if !ok || len(line) == 0 {
			return "", ErrHTTPHost
		}
		k, v, found := bytes.Cut(line, []byte(":"))
		if !found || !strings.EqualFold(string(k), "host") {
			continue
		}
		h := strings.TrimSpace(string(v))
		if strings.HasPrefix(h, "[") {
			return "", ErrHTTPHost
		}
		if i := strings.LastIndexByte(h, ':'); i >= 0 {
			h = h[:i]
		}
		name, ok := DNSName(h)
		if !ok {
			return "", ErrHTTPHost
		}
		return name, nil
	}
	return "", ErrHTTPHost
}
