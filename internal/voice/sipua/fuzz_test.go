package sipua

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/emiago/sipgo/sip"

	"github.com/popcan-app/popcan/internal/voice"
)

func FuzzParseSDP(f *testing.F) {
	f.Add([]byte(sdpHead + "m=audio 4000 RTP/AVP 0 8 101\r\na=rtpmap:101 telephone-event/8000\r\n"))
	f.Add([]byte(sdpHead + "m=audio 4000 RTP/SAVP 97\r\na=rtpmap:97 PCMA/8000\r\na=crypto:1 AES_CM_128_HMAC_SHA1_80 inline:" + strings.Repeat("A", 40) + "\r\n"))
	f.Add([]byte("v=0\r\nm=audio 1 RTP/AVP 0\r\n"))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, b []byte) {
		d, err := parseSDP(b)
		if err != nil {
			return
		}
		if d.port <= 0 || d.port > 65535 || len(d.audio) > maxFormats || len(d.crypto) > maxCrypto {
			t.Fatalf("out of bounds %+v", d)
		}
		for _, c := range d.crypto {
			if len(c.key) != keySaltLen {
				t.Fatalf("key length %d", len(c.key))
			}
		}
		_, _, _ = answerOffer(d, true, 1, d.addr, 1, newKey())
		_, _ = acceptAnswer(d, true, newKey())
	})
}

func FuzzParseCrypto(f *testing.F) {
	f.Add("1 AES_CM_128_HMAC_SHA1_80 inline:" + strings.Repeat("A", 40) + "|2^20|1:4")
	f.Add("1 AES_CM_128_HMAC_SHA1_80 inline:;inline:")
	f.Fuzz(func(t *testing.T, s string) {
		if c, ok := parseCrypto(s); ok && len(c.key) != keySaltLen {
			t.Fatalf("key length %d", len(c.key))
		}
	})
}

func FuzzParseCredentials(f *testing.F) {
	f.Add(`Digest username="desk", realm="r", nonce="n", uri="sip:x", response="0123456789abcdef0123456789abcdef", qop=auth, nc=00000001, cnonce="c"`)
	f.Add(`Digest a="\`)
	f.Add(`Digest a=,,,b="x\"y"`)
	f.Fuzz(func(t *testing.T, s string) {
		m, err := parseCredentials(s)
		if err == nil && len(m) > maxAuthParams {
			t.Fatalf("%d params", len(m))
		}
	})
}

func FuzzDigestCheck(f *testing.F) {
	f.Add(`Digest username="desk", realm="popcan", nonce="n", uri="sip:x", response="0123456789abcdef0123456789abcdef", qop=auth, nc=00000001, cnonce="c"`)
	f.Add(`Digest username="desk", realm="popcan", nonce="n", uri="sip:x", response="0123456789abcdef0123456789abcdef"`)
	f.Fuzz(func(t *testing.T, s string) {
		d := newDigestServer("popcan", nowFixed)
		req := sip.NewRequest(sip.REGISTER, sip.Uri{Scheme: "sip", Host: "popcan.test"})
		req.AppendHeader(sip.NewHeader("Authorization", s))
		if _, res := d.check(req, "Authorization", func(string) (string, bool) { return "pw", true }); res == authOK {
			t.Fatal("forged credentials accepted")
		}
	})
}

func FuzzParseInfoDigit(f *testing.F) {
	f.Add("application/dtmf-relay", []byte("Signal=5\r\nDuration=160\r\n"))
	f.Add("application/dtmf", []byte("#"))
	f.Fuzz(func(t *testing.T, ct string, body []byte) {
		req := sip.NewRequest(sip.INFO, sip.Uri{})
		req.AppendHeader(sip.NewHeader("Content-Type", ct))
		req.SetBody(body)
		if r, ok := parseInfoDigit(req); ok && !voice.ValidDigit(r) {
			t.Fatalf("invalid digit %q", r)
		}
	})
}

func FuzzInvite(f *testing.F) {
	f.Add(inviteWith("From: \"Alex\" <sip:+15550100;verstat=TN-Validation-Passed@example.com>;tag=1\r\nP-Asserted-Identity: <sip:+15550111@example.com>, <tel:+15550111>\r\nPrivacy: id;header\r\nContact: <sip:x@192.0.2.9:5070>\r\nRecord-Route: <sip:p1@192.0.2.7;lr>, <sip:p2@192.0.2.8;lr>\r\n"))
	f.Add(inviteWith("From: <sip:anonymous@anonymous.invalid>;tag=1\r\n"))
	f.Fuzz(func(t *testing.T, raw string) {
		m, err := sip.ParseMessage([]byte(raw))
		if err != nil {
			return
		}
		req, ok := m.(*sip.Request)
		if !ok || !withinCaps(req) {
			return
		}
		p := trunkParty(req)
		if p.Number != "" && !voice.ValidToken(p.Number, maxNumber) {
			t.Fatalf("number %q", p.Number)
		}
		if !utf8.ValidString(p.Name) || utf8.RuneCountInString(p.Name) > maxName {
			t.Fatalf("name %q", p.Name)
		}
		if len(routeSet(req.GetHeaders("Record-Route"), true)) > maxRoutes {
			t.Fatal("route set not capped")
		}
		if c := req.Contact(); c != nil {
			if u, ok := cleanContact(c.Address); ok && len(u.UriParams) > 1 {
				t.Fatal("contact params kept")
			}
		}
		number, _ := splitUser(req.Recipient.User)
		_ = cleanNumber(number)
	})
}

func FuzzRegisterResponse(f *testing.F) {
	f.Add("SIP/2.0 200 OK\r\nVia: SIP/2.0/UDP 192.0.2.2:5060;branch=z9hG4bKx;received=198.51.100.4;rport=4000\r\nFrom: <sip:a@example.com>;tag=1\r\nTo: <sip:a@example.com>;tag=2\r\nCall-ID: c\r\nCSeq: 2 REGISTER\r\nContact: <sip:ptoken@192.0.2.2>;expires=120\r\nExpires: 300\r\nContent-Length: 0\r\n\r\n")
	f.Fuzz(func(t *testing.T, raw string) {
		m, err := sip.ParseMessage([]byte(raw))
		if err != nil {
			return
		}
		res, ok := m.(*sip.Response)
		if !ok {
			return
		}
		if g := grantedExpiry(res, "ptoken", 600); g <= 0 || g > 600 {
			t.Fatalf("granted %d", g)
		}
		tr := &trunk{acc: voice.Account{Transport: voice.UDP}}
		_ = tr.learnPublic(res)
	})
}

func FuzzRTPPacket(f *testing.F) {
	f.Add([]byte{0x80, 0x00, 0x00, 0x01, 0, 0, 0, 160, 0, 0, 0, 1, 0xff, 0xff})
	f.Add([]byte{0x80, 101, 0x00, 0x02, 0, 0, 3, 232, 0, 0, 0, 1, 5, 0x8a, 3, 32})
	f.Add([]byte{0xb0, 0x00, 0x00, 0x01, 0, 0, 0, 160, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0, 2})
	f.Fuzz(func(t *testing.T, b []byte) {
		s := newStream(nil, quiet)
		s.sess = session{codec: voice.PCMU, pt: 0, te: 101, localTE: 96}
		s.onDigit = func(r rune) {
			if !voice.ValidDigit(r) {
				t.Fatalf("digit %q", r)
			}
		}
		r := &rx{}
		s.packet(r, b)
		s.packet(r, b)
		if len(r.pending) > maxPending {
			t.Fatalf("pending %d", len(r.pending))
		}
		for len(s.frames) > 0 {
			if f := <-s.frames; len(f) != voice.FrameSamples {
				t.Fatalf("frame of %d bytes", len(f))
			}
		}
	})
}

func nowFixed() time.Time { return time.Unix(1_800_000_000, 0) }
