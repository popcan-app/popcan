package sipua

import (
	"bytes"
	"encoding/base64"
	"errors"
	"net/netip"
	"strconv"
	"strings"

	"github.com/pion/sdp/v3"

	"github.com/popcan-app/popcan/internal/voice"
)

const (
	maxSDP      = 4 << 10
	maxSDPLines = 128
	maxMedia    = 8
	maxFormats  = 32
	maxAttrs    = 64
	maxCrypto   = 8
	suite80     = "AES_CM_128_HMAC_SHA1_80"
	protoAVP    = "RTP/AVP"
	protoSAVP   = "RTP/SAVP"
	keySaltLen  = 30
	ourTE       = 101
)

var errSDP = errors.New("sipua: bad session description")

type format struct {
	codec voice.Codec
	pt    uint8
}

type cryptoKey struct {
	tag int
	key []byte
}

type description struct {
	addr   netip.Addr
	port   int
	proto  string
	audio  []format
	te     int
	crypto []cryptoKey
}

type spec struct {
	sess   uint64
	addr   netip.Addr
	port   int
	proto  string
	audio  []format
	te     int
	crypto *cryptoKey
}

type session struct {
	codec   voice.Codec
	pt      uint8
	te      int
	localTE int
	remote  netip.AddrPort
	sendKey []byte
	recvKey []byte
}

func parseSDP(b []byte) (d description, err error) {
	if len(b) == 0 || len(b) > maxSDP || bytes.Count(b, []byte{'\n'}) > maxSDPLines {
		return description{}, errSDP
	}
	defer func() {
		if recover() != nil {
			d, err = description{}, errSDP
		}
	}()
	var s sdp.SessionDescription
	if s.Unmarshal(b) != nil {
		return description{}, errSDP
	}
	if len(s.MediaDescriptions) > maxMedia || len(s.Attributes) > maxAttrs {
		return description{}, errSDP
	}
	sessionAddr, _ := connAddr(s.ConnectionInformation)
	for _, m := range s.MediaDescriptions {
		if len(m.MediaName.Formats) > maxFormats || len(m.Attributes) > maxAttrs {
			return description{}, errSDP
		}
		port := m.MediaName.Port.Value
		proto := strings.Join(m.MediaName.Protos, "/")
		if m.MediaName.Media != "audio" || port <= 0 || port > 65535 || (proto != protoAVP && proto != protoSAVP) {
			continue
		}
		d := description{addr: sessionAddr, port: port, proto: proto, te: -1}
		if a, ok := connAddr(m.ConnectionInformation); ok {
			d.addr = a
		}
		rtpmap := map[int]string{}
		for _, a := range m.Attributes {
			switch a.Key {
			case "rtpmap":
				num, enc, ok := strings.Cut(a.Value, " ")
				if pt, err := strconv.Atoi(num); ok && err == nil && pt >= 0 && pt <= 127 {
					rtpmap[pt] = enc
				}
			case "crypto":
				if c, ok := parseCrypto(a.Value); ok && len(d.crypto) < maxCrypto {
					d.crypto = append(d.crypto, c)
				}
			}
		}
		for _, f := range m.MediaName.Formats {
			pt, err := strconv.Atoi(f)
			if err != nil || pt < 0 || pt > 127 {
				continue
			}
			enc, mapped := rtpmap[pt]
			name, rate := splitEncoding(enc)
			switch {
			case mapped && rate == 8000 && strings.EqualFold(name, "PCMU"), !mapped && pt == 0:
				d.audio = append(d.audio, format{voice.PCMU, uint8(pt)})
			case mapped && rate == 8000 && strings.EqualFold(name, "PCMA"), !mapped && pt == 8:
				d.audio = append(d.audio, format{voice.PCMA, uint8(pt)})
			case mapped && rate == 8000 && strings.EqualFold(name, "telephone-event"):
				if d.te < 0 {
					d.te = pt
				}
			}
		}
		return d, nil
	}
	return description{}, errSDP
}

func connAddr(ci *sdp.ConnectionInformation) (netip.Addr, bool) {
	if ci == nil || ci.Address == nil {
		return netip.Addr{}, false
	}
	a, err := netip.ParseAddr(ci.Address.Address)
	if err != nil || a.IsUnspecified() || a.Zone() != "" {
		return netip.Addr{}, true
	}
	return a.Unmap(), true
}

func splitEncoding(enc string) (string, int) {
	name, rest, ok := strings.Cut(enc, "/")
	if !ok {
		return "", 0
	}
	rate, _, _ := strings.Cut(rest, "/")
	n, err := strconv.Atoi(rate)
	if err != nil {
		return "", 0
	}
	return name, n
}

func parseCrypto(v string) (cryptoKey, bool) {
	fields := strings.Fields(v)
	if len(fields) != 3 || fields[1] != suite80 {
		return cryptoKey{}, false
	}
	tag, err := strconv.Atoi(fields[0])
	if err != nil || tag < 0 || tag > 999999999 {
		return cryptoKey{}, false
	}
	param, _, _ := strings.Cut(fields[2], ";")
	inline, ok := strings.CutPrefix(param, "inline:")
	if !ok {
		return cryptoKey{}, false
	}
	parts := strings.Split(inline, "|")
	if len(parts) > 3 {
		return cryptoKey{}, false
	}
	for _, p := range parts[1:] {
		if strings.Contains(p, ":") {
			return cryptoKey{}, false
		}
	}
	key, err := base64.StdEncoding.DecodeString(parts[0])
	if err != nil {
		key, err = base64.RawStdEncoding.DecodeString(parts[0])
	}
	if err != nil || len(key) != keySaltLen {
		return cryptoKey{}, false
	}
	return cryptoKey{tag: tag, key: key}, true
}

func buildSDP(s spec) []byte {
	ipv := "IP4"
	if s.addr.Is6() {
		ipv = "IP6"
	}
	addr := s.addr.String()
	sess := strconv.FormatUint(s.sess, 10)
	var b strings.Builder
	line := func(parts ...string) {
		for _, p := range parts {
			b.WriteString(p)
		}
		b.WriteString("\r\n")
	}
	line("v=0")
	line("o=- ", sess, " ", sess, " IN ", ipv, " ", addr)
	line("s=-")
	line("c=IN ", ipv, " ", addr)
	line("t=0 0")
	fmts := make([]string, 0, len(s.audio)+1)
	for _, f := range s.audio {
		fmts = append(fmts, strconv.Itoa(int(f.pt)))
	}
	if s.te >= 0 {
		fmts = append(fmts, strconv.Itoa(s.te))
	}
	line("m=audio ", strconv.Itoa(s.port), " ", s.proto, " ", strings.Join(fmts, " "))
	for _, f := range s.audio {
		line("a=rtpmap:", strconv.Itoa(int(f.pt)), " ", string(f.codec), "/8000")
	}
	if s.te >= 0 {
		te := strconv.Itoa(s.te)
		line("a=rtpmap:", te, " telephone-event/8000")
		line("a=fmtp:", te, " 0-15")
	}
	line("a=ptime:20")
	line("a=sendrecv")
	if s.crypto != nil {
		line("a=crypto:", strconv.Itoa(s.crypto.tag), " ", suite80, " inline:", base64.StdEncoding.EncodeToString(s.crypto.key))
	}
	return []byte(b.String())
}

func offerSpec(sess uint64, addr netip.Addr, port int, key []byte) spec {
	s := spec{sess: sess, addr: addr, port: port, proto: protoAVP, audio: []format{{voice.PCMU, 0}, {voice.PCMA, 8}}, te: ourTE}
	if key != nil {
		s.proto = protoSAVP
		s.crypto = &cryptoKey{tag: 1, key: key}
	}
	return s
}

func remoteOf(d description) netip.AddrPort {
	if !d.addr.IsValid() {
		return netip.AddrPort{}
	}
	return netip.AddrPortFrom(d.addr, uint16(d.port))
}

func answerOffer(offer description, secure bool, sess uint64, addr netip.Addr, port int, key []byte) (session, spec, error) {
	if len(offer.audio) == 0 {
		return session{}, spec{}, voice.ErrCodec
	}
	chosen := offer.audio[0]
	ss := session{codec: chosen.codec, pt: chosen.pt, te: offer.te, localTE: offer.te, remote: remoteOf(offer)}
	sp := spec{sess: sess, addr: addr, port: port, proto: offer.proto, audio: []format{chosen}, te: offer.te}
	useCrypto := secure || offer.proto == protoSAVP
	if useCrypto {
		if len(offer.crypto) == 0 {
			return session{}, spec{}, voice.ErrInsecure
		}
		c := offer.crypto[0]
		ss.recvKey, ss.sendKey = c.key, key
		sp.crypto = &cryptoKey{tag: c.tag, key: key}
	}
	return ss, sp, nil
}

func acceptAnswer(ans description, secure bool, key []byte) (session, error) {
	var chosen *format
	for i := range ans.audio {
		if ans.audio[i].pt == 0 || ans.audio[i].pt == 8 {
			chosen = &ans.audio[i]
			break
		}
	}
	if chosen == nil {
		return session{}, voice.ErrCodec
	}
	ss := session{codec: chosen.codec, pt: chosen.pt, te: ans.te, localTE: ourTE, remote: remoteOf(ans)}
	if secure {
		if len(ans.crypto) == 0 {
			return session{}, voice.ErrInsecure
		}
		ss.recvKey, ss.sendKey = ans.crypto[0].key, key
	}
	return ss, nil
}
