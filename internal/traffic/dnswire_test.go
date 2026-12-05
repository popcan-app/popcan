package traffic

import (
	"bytes"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

func buildAnswer(t testing.TB, id uint16, name string, qtype dnsmessage.Type, n int, mutate func(*dnsmessage.Header)) []byte {
	t.Helper()
	h := dnsmessage.Header{ID: id, Response: true, RecursionAvailable: true}
	if mutate != nil {
		mutate(&h)
	}
	b := dnsmessage.NewBuilder(nil, h)
	b.EnableCompression()
	nm := dnsmessage.MustNewName(name)
	_ = b.StartQuestions()
	_ = b.Question(dnsmessage.Question{Name: nm, Type: qtype, Class: dnsmessage.ClassINET})
	_ = b.StartAnswers()
	_ = b.CNAMEResource(dnsmessage.ResourceHeader{Name: nm, Class: dnsmessage.ClassINET, TTL: 600}, dnsmessage.CNAMEResource{CNAME: dnsmessage.MustNewName("cdn.example.net.")})
	for i := range n {
		_ = b.AResource(dnsmessage.ResourceHeader{Name: nm, Class: dnsmessage.ClassINET, TTL: uint32(60 + i)}, dnsmessage.AResource{A: [4]byte{192, 0, 2, byte(i)}})
	}
	out, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestDNSQuestionRoundTrip(t *testing.T) {
	q := DNSQuestion{ID: 7, Name: "Www.Example.COM", Type: DNSTypeA, Class: 1}
	q.Name, _ = DNSName(q.Name)
	b, err := q.Query(0x1234)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseDNSQuestion(b, DNSMaxUDP)
	if err != nil || got.ID != 0x1234 || got.Name != "www.example.com" || got.Type != DNSTypeA {
		t.Fatal(got, err)
	}
	r := got.Reply(RcodeRefused, false)
	var p dnsmessage.Parser
	h, err := p.Start(r)
	if err != nil || !h.Response || h.RCode != dnsmessage.RCodeRefused || h.ID != 0x1234 {
		t.Fatal(h, err)
	}
	if tr := got.Reply(RcodeSuccess, true); tr[2]&0x02 == 0 {
		t.Fatal("truncated bit missing")
	}
}

func TestDNSQuestionHostile(t *testing.T) {
	ok, _ := DNSQuestion{Name: "example.com", Type: DNSTypeA, Class: 1}.Query(1)
	two := bytes.Clone(ok)
	two[5] = 2
	resp := bytes.Clone(ok)
	resp[2] |= 0x80
	opcode := bytes.Clone(ok)
	opcode[2] |= 0x10
	withAnswer := bytes.Clone(ok)
	withAnswer[7] = 1
	class := bytes.Clone(ok)
	class[len(class)-1] = 3
	big := append(bytes.Clone(ok), make([]byte, DNSMaxUDP)...)
	loop := []byte{0, 1, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0xc0, 12, 0, 1, 0, 1}
	bad, _ := dnsmessage.NewName("ex ample.com.")
	bb := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: 1})
	_ = bb.StartQuestions()
	_ = bb.Question(dnsmessage.Question{Name: bad, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET})
	space, _ := bb.Finish()
	for name, b := range map[string][]byte{
		"empty": nil, "short": ok[:11], "two questions": two, "response": resp, "opcode": opcode,
		"answer in query": withAnswer, "class": class, "oversized": big, "pointer loop": loop, "space": space,
		"truncated": ok[:len(ok)-2],
	} {
		if _, err := ParseDNSQuestion(b, DNSMaxUDP); !errors.Is(err, ErrDNS) {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := ParseDNSQuestion(ok, DNSMaxMessage+1); err == nil {
		t.Fatal("limit above the cap accepted")
	}
}

func TestDNSName(t *testing.T) {
	for in, want := range map[string]string{"Example.COM.": "example.com", "_dmarc.example.org": "_dmarc.example.org"} {
		if got, ok := DNSName(in); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"", ".", "a..b", ".a", "a b", "é.example", strings.Repeat("a", 64) + ".com", strings.Repeat("a.", 127) + "aa"} {
		if _, ok := DNSName(in); ok {
			t.Errorf("%q accepted", in)
		}
	}
}

func TestParseDNSAnswer(t *testing.T) {
	q := DNSQuestion{ID: 9, Name: "example.com", Type: DNSTypeA, Class: 1}
	b := buildAnswer(t, 77, "example.com.", dnsmessage.TypeA, 3, nil)
	a, err := ParseDNSAnswer(b, DNSMaxUDP, q, 77)
	if err != nil || len(a.Addrs) != 3 || a.TTL != 60 || a.Addrs[2] != netip.MustParseAddr("192.0.2.2") {
		t.Fatal(a, err)
	}
	if _, err := ParseDNSAnswer(b, DNSMaxUDP, q, 78); err == nil {
		t.Fatal("wrong id accepted")
	}
	other := q
	other.Name = "example.org"
	if _, err := ParseDNSAnswer(b, DNSMaxUDP, other, 77); err == nil {
		t.Fatal("answer for another name accepted")
	}
	aaaa := q
	aaaa.Type = DNSTypeAAAA
	if _, err := ParseDNSAnswer(b, DNSMaxUDP, aaaa, 77); err == nil {
		t.Fatal("answer for another type accepted")
	}
	many := buildAnswer(t, 1, "example.com.", dnsmessage.TypeA, DNSMaxAnswers+1, nil)
	if _, err := ParseDNSAnswer(many, DNSMaxMessage, q, 1); err == nil {
		t.Fatal("too many answers accepted")
	}
	if _, err := ParseDNSAnswer(many, DNSMaxUDP, q, 1); err == nil {
		t.Fatal("oversized udp answer accepted")
	}
	tc := buildAnswer(t, 2, "example.com.", dnsmessage.TypeA, 0, func(h *dnsmessage.Header) { h.Truncated = true })
	if a, err := ParseDNSAnswer(tc, DNSMaxUDP, q, 2); err != nil || !a.Truncated {
		t.Fatal(a, err)
	}
	nx := buildAnswer(t, 3, "example.com.", dnsmessage.TypeA, 0, func(h *dnsmessage.Header) { h.RCode = dnsmessage.RCodeNameError })
	if a, err := ParseDNSAnswer(nx, DNSMaxUDP, q, 3); err != nil || a.Rcode != RcodeNXDomain {
		t.Fatal(a, err)
	}
	if got := WithDNSID(b, 5); got[0] != 0 || got[1] != 5 || b[1] != 77 {
		t.Fatal("WithDNSID")
	}
}

func TestHTTPHost(t *testing.T) {
	for in, want := range map[string]string{
		"GET / HTTP/1.1\r\nHost: Example.com:8080\r\n\r\n":           "example.com",
		"POST /x HTTP/1.1\r\nUser-Agent: a\r\nhost: example.org\r\n": "example.org",
	} {
		if got, err := HTTPHost([]byte(in)); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"", "GET / HTTP/1.1", "\x16\x03\x01", "get / HTTP/1.1\r\nHost: a\r\n", "GET / HTTP/1.1\r\nHost: [::1]\r\n", "GET / HTTP/1.1\r\nHost: a b\r\n", "GET / HTTP/1.1\r\n\r\nHost: example.com\r\n"} {
		if _, err := HTTPHost([]byte(in)); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
}

func FuzzDNSWire(f *testing.F) {
	q, _ := DNSQuestion{Name: "example.com", Type: DNSTypeA, Class: 1}.Query(1)
	f.Add(q)
	f.Add(buildAnswer(f, 1, "example.com.", dnsmessage.TypeA, 2, nil))
	f.Add([]byte("GET / HTTP/1.1\r\nHost: example.com\r\n\r\n"))
	f.Add([]byte{0, 1, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0xc0, 12, 0, 1, 0, 1})
	f.Fuzz(func(t *testing.T, b []byte) {
		for _, limit := range []int{DNSMaxUDP, DNSMaxMessage} {
			qq, err := ParseDNSQuestion(b, limit)
			if err == nil {
				if _, ok := DNSName(qq.Name); !ok {
					t.Fatal("invalid name accepted")
				}
				if _, err := qq.Query(qq.ID); err != nil {
					t.Fatal(err)
				}
				_ = qq.Reply(RcodeRefused, false)
			}
			a, err := ParseDNSAnswer(b, limit, DNSQuestion{Name: "example.com", Type: DNSTypeA, Class: 1}, 1)
			if err == nil && len(a.Addrs) > DNSMaxAnswers {
				t.Fatal("answer cap")
			}
		}
		if h, err := HTTPHost(b); err == nil {
			if _, ok := DNSName(h); !ok {
				t.Fatal("bad host")
			}
		}
	})
}
