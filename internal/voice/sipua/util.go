package sipua

import (
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net"
	"net/netip"
	"strings"

	"github.com/emiago/sipgo/sip"

	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/voice"
)

const (
	maxMessage   = 8 << 10
	maxHeaders   = 64
	maxVias      = 8
	maxCallID    = 128
	maxNumber    = 64
	maxName      = 64
	maxInfoBody  = 256
	userAgent    = "popcan"
	allowMethods = "INVITE, ACK, CANCEL, BYE, OPTIONS, INFO, UPDATE"
)

var quiet = slog.New(slog.DiscardHandler)

func newID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func newToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "p" + hex.EncodeToString(b)
}

func newKey() []byte {
	b := make([]byte, keySaltLen)
	_, _ = rand.Read(b)
	return b
}

func reply(tx sip.ServerTransaction, req *sip.Request, code int, reason string, hdrs ...sip.Header) {
	res := sip.NewResponseFromRequest(req, code, reason, nil)
	for _, h := range hdrs {
		res.AppendHeader(h)
	}
	_ = tx.Respond(res)
}

func withinCaps(req *sip.Request) bool {
	hs := req.Headers()
	if req.SipVersion != "SIP/2.0" || len(hs) > maxHeaders || len(req.Body()) > maxSDP {
		return false
	}
	cid := req.CallID()
	if cid == nil || len(*cid) == 0 || len(*cid) > maxCallID || req.From() == nil || req.To() == nil || req.CSeq() == nil {
		return false
	}
	vias, singles := 0, map[string]int{}
	for _, h := range hs {
		switch name := strings.ToLower(h.Name()); name {
		case "via", "v":
			vias++
		case "from", "f", "to", "t", "call-id", "i", "cseq", "content-length", "l", "content-type", "c", "max-forwards":
			singles[name]++
			if singles[name] > 1 {
				return false
			}
		}
	}
	return vias > 0 && vias <= maxVias
}

func soundAddr(media voice.Media, seen, peer netip.Addr) netip.Addr {
	switch {
	case seen.IsValid():
		return seen
	case media.PublicIP.IsValid():
		return media.PublicIP
	}
	return localIPFor(peer)
}

func localIPFor(remote netip.Addr) netip.Addr {
	if !remote.IsValid() {
		return netip.IPv4Unspecified()
	}
	c, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(netip.AddrPortFrom(remote, 9)))
	if err != nil {
		if remote.Is6() {
			return netip.IPv6Loopback()
		}
		return netip.AddrFrom4([4]byte{127, 0, 0, 1})
	}
	defer c.Close()
	if a, ok := c.LocalAddr().(*net.UDPAddr); ok {
		if ip, ok := netip.AddrFromSlice(a.IP); ok {
			return ip.Unmap()
		}
	}
	return netip.IPv4Unspecified()
}

func hostAddr(hostport string) netip.Addr {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport
	}
	a, err := netip.ParseAddr(strings.Trim(host, "[]"))
	if err != nil {
		return netip.Addr{}
	}
	return a.Unmap()
}

func transportName(t voice.Transport) string {
	return strings.ToUpper(string(t))
}

func cleanNumber(s string) string {
	if !voice.ValidToken(s, maxNumber) {
		return ""
	}
	return s
}

func splitUser(user string) (string, map[string]string) {
	number, rest, ok := strings.Cut(user, ";")
	if !ok {
		return user, nil
	}
	params := map[string]string{}
	for p := range strings.SplitSeq(rest, ";") {
		k, v, _ := strings.Cut(p, "=")
		if len(params) < 8 {
			params[strings.ToLower(k)] = v
		}
	}
	return number, params
}

func verification(v string) voice.Verification {
	switch strings.ToLower(v) {
	case "tn-validation-passed":
		return voice.Passed
	case "tn-validation-failed":
		return voice.Failed
	}
	return voice.Unverified
}

func trunkParty(req *sip.Request) voice.Party {
	var party voice.Party
	from := req.From()
	display, uri := from.DisplayName, from.Address
	if h := req.GetHeader("P-Asserted-Identity"); h != nil && len(h.Value()) <= 256 {
		var u sip.Uri
		params := sip.NewParams()
		first, _, _ := strings.Cut(h.Value(), ",")
		if name, err := sip.ParseAddressValue(strings.TrimSpace(first), &u, &params); err == nil {
			display, uri = name, u
		}
	}
	number, userParams := splitUser(uri.User)
	party.Number = cleanNumber(number)
	party.Name = textcap.Line(strings.Trim(display, `"`), maxName)
	verstat := userParams["verstat"]
	if v, ok := uri.UriParams.Get("verstat"); ok {
		verstat = v
	}
	party.Verified = verification(verstat)
	privacy := ""
	if h := req.GetHeader("Privacy"); h != nil {
		privacy = strings.ToLower(h.Value())
	}
	withheld := false
	for tok := range strings.FieldsFuncSeq(privacy, func(r rune) bool { return r == ';' || r == ',' || r == ' ' }) {
		withheld = withheld || tok == "id" || tok == "header" || tok == "user"
	}
	if withheld || strings.EqualFold(number, "anonymous") || strings.EqualFold(uri.Host, "anonymous.invalid") || party.Number == "" {
		party.Anonymous = true
		if strings.EqualFold(number, "anonymous") {
			party.Number = ""
		}
	}
	return party
}

func parseInfoDigit(req *sip.Request) (rune, bool) {
	body := req.Body()
	if len(body) == 0 || len(body) > maxInfoBody {
		return 0, false
	}
	ct := ""
	if h := req.ContentType(); h != nil {
		ct = strings.ToLower(strings.TrimSpace(h.Value()))
	}
	text := strings.TrimSpace(string(body))
	switch {
	case strings.HasPrefix(ct, "application/dtmf-relay"):
		for line := range strings.SplitSeq(text, "\n") {
			k, v, ok := strings.Cut(line, "=")
			if ok && strings.EqualFold(strings.TrimSpace(k), "signal") {
				return infoDigit(strings.TrimSpace(v))
			}
		}
	case strings.HasPrefix(ct, "application/dtmf"):
		return infoDigit(text)
	}
	return 0, false
}

func infoDigit(v string) (rune, bool) {
	switch v {
	case "10":
		return '*', true
	case "11":
		return '#', true
	}
	if len(v) != 1 {
		return 0, false
	}
	r := rune(strings.ToUpper(v)[0])
	if !voice.ValidDigit(r) {
		return 0, false
	}
	return r, true
}
