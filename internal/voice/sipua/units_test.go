package sipua

import (
	"bytes"
	"encoding/base64"
	"errors"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/emiago/sipgo/sip"
	"github.com/pion/rtp"

	"github.com/popcan-app/popcan/internal/voice"
)

const sdpHead = "v=0\r\no=- 1 1 IN IP4 192.0.2.10\r\ns=-\r\nc=IN IP4 192.0.2.10\r\nt=0 0\r\n"

func TestParseSDP(t *testing.T) {
	key := strings.Repeat("A", 40)
	cases := []struct {
		name   string
		body   string
		ok     bool
		codecs []voice.Codec
		te     int
		addr   string
		crypto int
	}{
		{"static", sdpHead + "m=audio 4000 RTP/AVP 0 8 101\r\na=rtpmap:101 telephone-event/8000\r\n", true, []voice.Codec{voice.PCMU, voice.PCMA}, 101, "192.0.2.10", 0},
		{"pcma first", sdpHead + "m=audio 4000 RTP/AVP 8 0\r\n", true, []voice.Codec{voice.PCMA, voice.PCMU}, -1, "192.0.2.10", 0},
		{"dynamic mapping", sdpHead + "m=audio 4000 RTP/AVP 97 96\r\na=rtpmap:97 pcmu/8000\r\na=rtpmap:96 telephone-event/8000/1\r\n", true, []voice.Codec{voice.PCMU}, 96, "192.0.2.10", 0},
		{"wrong rate ignored", sdpHead + "m=audio 4000 RTP/AVP 97 0\r\na=rtpmap:97 PCMA/16000\r\n", true, []voice.Codec{voice.PCMU}, -1, "192.0.2.10", 0},
		{"media address wins", sdpHead + "m=audio 4000 RTP/AVP 0\r\nc=IN IP4 198.51.100.7\r\n", true, []voice.Codec{voice.PCMU}, -1, "198.51.100.7", 0},
		{"hold address", strings.Replace(sdpHead, "192.0.2.10\r\nt", "0.0.0.0\r\nt", 1) + "m=audio 4000 RTP/AVP 0\r\n", true, []voice.Codec{voice.PCMU}, -1, "invalid IP", 0},
		{"crypto", sdpHead + "m=audio 4000 RTP/SAVP 0\r\na=crypto:1 AES_CM_128_HMAC_SHA1_80 inline:" + key + "|2^20\r\n", true, []voice.Codec{voice.PCMU}, -1, "192.0.2.10", 1},
		{"video skipped", sdpHead + "m=video 5000 RTP/AVP 96\r\nm=audio 4000 RTP/AVP 8\r\n", true, []voice.Codec{voice.PCMA}, -1, "192.0.2.10", 0},
		{"no codec", sdpHead + "m=audio 4000 RTP/AVP 18\r\n", true, nil, -1, "192.0.2.10", 0},
		{"disabled audio", sdpHead + "m=audio 0 RTP/AVP 0\r\n", false, nil, 0, "", 0},
		{"webrtc profile", sdpHead + "m=audio 4000 UDP/TLS/RTP/SAVPF 0\r\n", false, nil, 0, "", 0},
		{"garbage", "hello", false, nil, 0, "", 0},
		{"empty", "", false, nil, 0, "", 0},
		{"too big", sdpHead + strings.Repeat("a=x:"+strings.Repeat("y", 200)+"\r\n", 30), false, nil, 0, "", 0},
		{"too many lines", sdpHead + strings.Repeat("a=x\r\n", 200), false, nil, 0, "", 0},
		{"too many media", sdpHead + strings.Repeat("m=video 1 RTP/AVP 0\r\n", 9), false, nil, 0, "", 0},
		{"bad port", sdpHead + "m=audio 70000 RTP/AVP 0\r\n", false, nil, 0, "", 0},
	}
	for _, c := range cases {
		d, err := parseSDP([]byte(c.body))
		if (err == nil) != c.ok {
			t.Errorf("%s: err %v", c.name, err)
			continue
		}
		if !c.ok {
			continue
		}
		var got []voice.Codec
		for _, f := range d.audio {
			got = append(got, f.codec)
		}
		if strings.Join(codecNames(got), ",") != strings.Join(codecNames(c.codecs), ",") || d.te != c.te || d.addr.String() != c.addr || len(d.crypto) != c.crypto {
			t.Errorf("%s: got %+v", c.name, d)
		}
	}
}

func codecNames(cs []voice.Codec) []string {
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, string(c))
	}
	return out
}

func TestParseCrypto(t *testing.T) {
	good := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, keySaltLen))
	cases := []struct {
		in string
		ok bool
	}{
		{"1 AES_CM_128_HMAC_SHA1_80 inline:" + good, true},
		{"1 AES_CM_128_HMAC_SHA1_80 inline:" + good + "|2^31", true},
		{"2 AES_CM_128_HMAC_SHA1_80 inline:" + strings.TrimRight(good, "="), true},
		{"1 AES_CM_128_HMAC_SHA1_80 inline:" + good + "|2^31|1:4", false},
		{"1 AES_CM_128_HMAC_SHA1_32 inline:" + good, false},
		{"1 AES_CM_128_HMAC_SHA1_80 inline:" + good + " UNENCRYPTED_SRTP", false},
		{"1 AES_CM_128_HMAC_SHA1_80 inline:QUJD", false},
		{"1 AES_CM_128_HMAC_SHA1_80 " + good, false},
		{"x AES_CM_128_HMAC_SHA1_80 inline:" + good, false},
		{"", false},
	}
	for _, c := range cases {
		if _, ok := parseCrypto(c.in); ok != c.ok {
			t.Errorf("%q: ok %v", c.in, ok)
		}
	}
}

func TestOfferAnswer(t *testing.T) {
	key := newKey()
	addr := netip.MustParseAddr("192.0.2.1")
	offer := buildSDP(offerSpec(9, addr, 4000, key))
	d, err := parseSDP(offer)
	if err != nil {
		t.Fatal(err)
	}
	if d.proto != protoSAVP || len(d.audio) != 2 || d.te != ourTE || len(d.crypto) != 1 || !bytes.Equal(d.crypto[0].key, key) || remoteOf(d) != netip.MustParseAddrPort("192.0.2.1:4000") {
		t.Fatalf("round trip %+v", d)
	}
	cases := []struct {
		name   string
		desc   description
		secure bool
		want   error
		srtp   bool
	}{
		{"plain", description{proto: protoAVP, audio: []format{{voice.PCMA, 8}}, te: -1}, false, nil, false},
		{"secure", d, true, nil, true},
		{"savp offered without secure", d, false, nil, true},
		{"secure but plain offer", description{proto: protoAVP, audio: []format{{voice.PCMU, 0}}, te: -1}, true, voice.ErrInsecure, false},
		{"savp without crypto", description{proto: protoSAVP, audio: []format{{voice.PCMU, 0}}, te: -1}, false, voice.ErrInsecure, false},
		{"no codec", description{proto: protoAVP, te: 101}, false, voice.ErrCodec, false},
	}
	for _, c := range cases {
		ss, sp, err := answerOffer(c.desc, c.secure, 1, addr, 5000, newKey())
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if err == nil && ((ss.sendKey != nil) != c.srtp || (sp.crypto != nil) != c.srtp || len(sp.audio) != 1) {
			t.Errorf("%s: session %+v spec %+v", c.name, ss, sp)
		}
	}
	if _, err := acceptAnswer(description{proto: protoAVP, audio: []format{{voice.PCMU, 0}}, te: -1}, true, key); !errors.Is(err, voice.ErrInsecure) {
		t.Fatalf("plain answer on secure: %v", err)
	}
	if _, err := acceptAnswer(description{proto: protoAVP, audio: []format{{voice.PCMU, 97}}, te: -1}, false, nil); !errors.Is(err, voice.ErrCodec) {
		t.Fatalf("answer with unoffered payload: %v", err)
	}
}

func TestParseCredentials(t *testing.T) {
	cases := []struct {
		in   string
		ok   bool
		user string
	}{
		{`Digest username="desk", realm="r", nonce="n", uri="sip:x", response="abc"`, true, "desk"},
		{`digest username=desk,realm="r"`, true, "desk"},
		{`Digest username="a\"b"`, true, `a"b`},
		{`Digest username="unterminated`, false, ""},
		{`Basic dXNlcg==`, false, ""},
		{`Digest username="a", username="b"`, false, ""},
		{`Digest =x`, false, ""},
		{`Digest us er="x"`, false, ""},
		{`Digest ` + strings.Repeat(`a="b", `, 20), false, ""},
		{strings.Repeat("x", maxAuthHeader+1), false, ""},
	}
	for _, c := range cases {
		got, err := parseCredentials(c.in)
		if (err == nil) != c.ok || (c.ok && got["username"] != c.user) {
			t.Errorf("%q: %v %v", c.in, got, err)
		}
	}
}

func authRequest(t *testing.T, s *digestServer, user, pass, nc string, tamper func(map[string]string)) *sip.Request {
	t.Helper()
	ch := s.challenge("WWW-Authenticate", false).Value()
	nonce := between(ch, `nonce="`, `"`)
	uri := "sip:popcan.test"
	ha1 := md5hex(user + ":" + s.realm + ":" + pass)
	ha2 := md5hex("REGISTER:" + uri)
	f := map[string]string{"username": user, "realm": s.realm, "nonce": nonce, "uri": uri, "nc": nc, "cnonce": "c0ffee", "qop": "auth"}
	f["response"] = md5hex(ha1 + ":" + nonce + ":" + nc + ":c0ffee:auth:" + ha2)
	if tamper != nil {
		tamper(f)
	}
	var b strings.Builder
	b.WriteString("Digest ")
	for _, k := range []string{"username", "realm", "nonce", "uri", "nc", "cnonce", "qop", "response"} {
		if v, ok := f[k]; ok {
			b.WriteString(k + `="` + v + `", `)
		}
	}
	req := sip.NewRequest(sip.REGISTER, sip.Uri{Scheme: "sip", Host: "popcan.test"})
	req.AppendHeader(sip.NewHeader("Authorization", strings.TrimSuffix(b.String(), ", ")))
	return req
}

func between(s, a, b string) string {
	_, rest, _ := strings.Cut(s, a)
	v, _, _ := strings.Cut(rest, b)
	return v
}

func TestDigestCheck(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	clock := func() time.Time { return now }
	users := func(u string) (string, bool) {
		if u == "desk" {
			return "pw", true
		}
		return "", false
	}
	cases := []struct {
		name   string
		user   string
		pass   string
		tamper func(map[string]string)
		want   authResult
	}{
		{"good", "desk", "pw", nil, authOK},
		{"wrong password", "desk", "nope", nil, authBad},
		{"unknown user", "ghost", "pw", nil, authBad},
		{"wrong realm", "desk", "pw", func(f map[string]string) { f["realm"] = "other" }, authBad},
		{"unknown nonce", "desk", "pw", func(f map[string]string) { f["nonce"] = "forged" }, authStale},
		{"bad nc", "desk", "pw", func(f map[string]string) { f["nc"] = "xyz" }, authBad},
		{"zero nc", "desk", "pw", func(f map[string]string) { f["nc"] = "00000000" }, authBad},
		{"other qop", "desk", "pw", func(f map[string]string) { f["qop"] = "auth-int" }, authBad},
		{"short response", "desk", "pw", func(f map[string]string) { f["response"] = "00" }, authBad},
	}
	for _, c := range cases {
		s := newDigestServer("popcan.test", clock)
		if _, got := s.check(authRequest(t, s, c.user, c.pass, "00000001", c.tamper), "Authorization", users); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}

	s := newDigestServer("popcan.test", clock)
	req := authRequest(t, s, "desk", "pw", "00000001", nil)
	if _, got := s.check(req, "Authorization", users); got != authOK {
		t.Fatalf("first use %v", got)
	}
	if _, got := s.check(req, "Authorization", users); got != authStale {
		t.Fatalf("replay %v", got)
	}
	if _, got := s.check(sip.NewRequest(sip.REGISTER, sip.Uri{}), "Authorization", users); got != authMissing {
		t.Fatalf("missing %v", got)
	}

	s = newDigestServer("popcan.test", func() time.Time { return now })
	req = authRequest(t, s, "desk", "pw", "00000001", nil)
	now = now.Add(nonceTTL + time.Second)
	if _, got := s.check(req, "Authorization", users); got != authStale {
		t.Fatalf("expired nonce %v", got)
	}
	if safeRealm("a\"b") != defaultRealm || safeRealm("") != defaultRealm || safeRealm("home") != "home" {
		t.Fatal("realm not made safe")
	}
}

func TestDigestNonceCap(t *testing.T) {
	s := newDigestServer("r", time.Now)
	for range maxNonces * 3 {
		s.challenge("WWW-Authenticate", false)
	}
	if len(s.nonces) != maxNonces || len(s.order) != maxNonces {
		t.Fatalf("nonces %d order %d", len(s.nonces), len(s.order))
	}
}

func parseReq(t *testing.T, raw string) *sip.Request {
	t.Helper()
	m, err := sip.ParseMessage([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	req, ok := m.(*sip.Request)
	if !ok {
		t.Fatal("not a request")
	}
	return req
}

func inviteWith(headers string) string {
	return "INVITE sip:p@192.0.2.1 SIP/2.0\r\nVia: SIP/2.0/UDP 192.0.2.2;branch=z9hG4bKx\r\nTo: <sip:+15550199@example.com>\r\nCall-ID: c1\r\nCSeq: 1 INVITE\r\n" + headers + "Content-Length: 0\r\n\r\n"
}

func TestTrunkParty(t *testing.T) {
	cases := []struct {
		name    string
		headers string
		want    voice.Party
	}{
		{"plain", "From: \"Alex\" <sip:+15550100@example.com>;tag=1\r\n", voice.Party{Number: "+15550100", Name: "Alex"}},
		{"asserted", "From: <sip:x@example.com>;tag=1\r\nP-Asserted-Identity: \"Bank\" <sip:+15550111@example.com>\r\n", voice.Party{Number: "+15550111", Name: "Bank"}},
		{"verstat passed", "From: <sip:+15550100;verstat=TN-Validation-Passed@example.com;user=phone>;tag=1\r\n", voice.Party{Number: "+15550100", Verified: voice.Passed}},
		{"verstat failed uri param", "From: <sip:+15550100@example.com;verstat=TN-Validation-Failed>;tag=1\r\n", voice.Party{Number: "+15550100", Verified: voice.Failed}},
		{"anonymous", "From: \"Anonymous\" <sip:anonymous@anonymous.invalid>;tag=1\r\n", voice.Party{Name: "Anonymous", Anonymous: true}},
		{"privacy id keeps asserted", "From: <sip:+15550100@example.com>;tag=1\r\nPrivacy: id\r\n", voice.Party{Number: "+15550100", Anonymous: true}},
		{"privacy none", "From: <sip:+15550100@example.com>;tag=1\r\nPrivacy: none\r\n", voice.Party{Number: "+15550100"}},
		{"hostile name", "From: \"Evil\u202e\x01Name\" <sip:+15550100@example.com>;tag=1\r\n", voice.Party{Number: "+15550100", Name: "EvilName"}},
		{"long name", "From: \"" + strings.Repeat("n", 300) + "\" <sip:+15550100@example.com>;tag=1\r\n", voice.Party{Number: "+15550100", Name: strings.Repeat("n", maxName)}},
		{"junk number", "From: <sip:a<b@example.com>;tag=1\r\n", voice.Party{Anonymous: true}},
	}
	for _, c := range cases {
		got := trunkParty(parseReq(t, inviteWith(c.headers)))
		if got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestWithinCaps(t *testing.T) {
	cases := []struct {
		name    string
		headers string
		ok      bool
	}{
		{"good", "From: <sip:a@example.com>;tag=1\r\n", true},
		{"two froms", "From: <sip:a@example.com>;tag=1\r\nFrom: <sip:b@example.com>;tag=2\r\n", false},
		{"compact duplicate", "From: <sip:a@example.com>;tag=1\r\nf: <sip:b@example.com>;tag=2\r\n", false},
		{"many vias", "From: <sip:a@example.com>;tag=1\r\n" + strings.Repeat("Via: SIP/2.0/UDP 192.0.2.3;branch=z9hG4bKy\r\n", maxVias), false},
		{"many headers", "From: <sip:a@example.com>;tag=1\r\n" + strings.Repeat("X-A: b\r\n", maxHeaders), false},
		{"no from", "", false},
		{"sip version 3", "From: <sip:a@example.com>;tag=1\r\n", false},
	}
	for _, c := range cases {
		raw := inviteWith(c.headers)
		if strings.HasPrefix(c.name, "sip version") {
			raw = strings.Replace(raw, "SIP/2.0\r\n", "SIP/3.0\r\n", 1)
		}
		m, err := sip.ParseMessage([]byte(raw))
		if err != nil {
			if c.ok {
				t.Errorf("%s: parse %v", c.name, err)
			}
			continue
		}
		if got := withinCaps(m.(*sip.Request)); got != c.ok {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestParseInfoDigit(t *testing.T) {
	cases := []struct {
		ct, body string
		want     rune
		ok       bool
	}{
		{"application/dtmf-relay", "Signal=5\r\nDuration=160\r\n", '5', true},
		{"application/dtmf-relay", "Signal= #\r\n", '#', true},
		{"application/dtmf-relay", "Signal=11\r\n", '#', true},
		{"application/dtmf", "a", 'A', true},
		{"application/dtmf-relay", "Signal=x\r\n", 0, false},
		{"text/plain", "Signal=5", 0, false},
		{"application/dtmf", strings.Repeat("1", 300), 0, false},
		{"application/dtmf", "", 0, false},
	}
	for _, c := range cases {
		req := sip.NewRequest(sip.INFO, sip.Uri{})
		req.AppendHeader(sip.NewHeader("Content-Type", c.ct))
		req.SetBody([]byte(c.body))
		got, ok := parseInfoDigit(req)
		if ok != c.ok || got != c.want {
			t.Errorf("%q %q: %q %v", c.ct, c.body, got, ok)
		}
	}
}

func TestStatusError(t *testing.T) {
	cases := map[int]error{
		486: voice.ErrBusy, 600: voice.ErrBusy, 603: voice.ErrDeclined, 480: voice.ErrNoAnswer, 408: voice.ErrNoAnswer,
		403: voice.ErrAuth, 407: voice.ErrAuth, 488: voice.ErrCodec, 404: voice.ErrUnreachable, 503: voice.ErrUnreachable, 500: voice.ErrFailed,
	}
	for code, want := range cases {
		if got := statusError(code); !errors.Is(got, want) {
			t.Errorf("%d: %v, want %v", code, got, want)
		}
	}
}

func TestCleanContact(t *testing.T) {
	cases := []struct {
		raw string
		ok  bool
	}{
		{"sip:dev@192.0.2.5:5070;transport=tcp;evil=1", true},
		{"sips:dev@phone.example.com", true},
		{"sip:192.0.2.5", true},
		{"tel:+1555", false},
		{"sip:dev@bad_host", false},
	}
	for _, c := range cases {
		var u sip.Uri
		if err := sip.ParseUri(c.raw, &u); err != nil {
			if c.ok {
				t.Errorf("%s: parse %v", c.raw, err)
			}
			continue
		}
		got, ok := cleanContact(u)
		if ok != c.ok {
			t.Errorf("%s: ok %v", c.raw, ok)
		}
		if ok && got.UriParams.Has("evil") {
			t.Errorf("%s: params kept", c.raw)
		}
	}
}

func TestListenRTPRange(t *testing.T) {
	probe, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	base := localPort(probe)
	_ = probe.Close()
	lo := 20000 + base%20000
	m := voice.Media{PortMin: lo, PortMax: lo + 9}
	for range 3 {
		c, err := listenRTP(m, false)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		if p := localPort(c); p < lo || p > lo+9 || p%2 != 0 {
			t.Fatalf("port %d outside %d-%d or odd", p, lo, lo+9)
		}
	}
	if _, err := listenRTP(voice.Media{PortMin: 3000, PortMax: 2000}, false); err == nil {
		t.Fatal("empty range accepted")
	}
}

func rtpRaw(t *testing.T, pt uint8, seq uint16, ts uint32, payload []byte) []byte {
	t.Helper()
	b, err := (&rtp.Packet{Version: 2, PayloadType: pt, SequenceNumber: seq, Timestamp: ts, SSRC: 1, Payload: payload}).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestStreamPackets(t *testing.T) {
	var digits []rune
	s := newStream(nil, quiet)
	s.sess = session{codec: voice.PCMU, pt: 0, te: 101, localTE: 96}
	s.onDigit = func(r rune) { digits = append(digits, r) }
	r := &rx{}
	half := bytes.Repeat([]byte{9}, voice.FrameSamples/2)
	for i := range 4 {
		if !s.packet(r, rtpRaw(t, 0, uint16(i), uint32(i*80), half)) {
			t.Fatal("valid packet refused")
		}
	}
	if len(s.frames) != 2 {
		t.Fatalf("frames %d, want 2 from four 10 ms packets", len(s.frames))
	}
	if f := <-s.frames; len(f) != voice.FrameSamples || f[0] != 9 {
		t.Fatalf("frame %v", f[:4])
	}
	for _, p := range [][]byte{
		rtpRaw(t, 101, 10, 1000, []byte{5, 10, 0, 160}),
		rtpRaw(t, 101, 11, 1000, []byte{5, 10, 1, 64}),
		rtpRaw(t, 101, 12, 1000, []byte{5, 0x8a, 3, 32}),
		rtpRaw(t, 101, 13, 1000, []byte{5, 0x8a, 3, 32}),
		rtpRaw(t, 96, 14, 2000, []byte{11, 10, 0, 160}),
		rtpRaw(t, 101, 15, 3000, []byte{16, 10, 0, 160}),
		rtpRaw(t, 101, 16, 4000, []byte{1}),
	} {
		s.packet(r, p)
	}
	if string(digits) != "5#" {
		t.Fatalf("digits %q, want each event once", string(digits))
	}
	for _, bad := range [][]byte{nil, {0x80}, bytes.Repeat([]byte{0}, 12), rtpRaw(t, 0, 1, 1, bytes.Repeat([]byte{1}, 1400))} {
		s.packet(r, bad)
	}
	for range frameQueue * 2 {
		s.deliver(make([]byte, voice.FrameSamples))
	}
	if len(s.frames) != frameQueue {
		t.Fatalf("queue %d exceeds cap", len(s.frames))
	}
}

func TestDigitEvents(t *testing.T) {
	for _, d := range "0123456789*#ABCD" {
		ev, ok := digitEvent(d)
		if !ok || eventDigit(ev) != d {
			t.Fatalf("digit %q round trip", d)
		}
	}
	if _, ok := digitEvent('x'); ok {
		t.Fatal("invalid digit accepted")
	}
}
