package egress

import (
	"bytes"
	"errors"
	"net/netip"
	"strings"

	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/netplan"
)

const (
	MaxHead    = 8 << 10
	maxHeaders = 64
	maxToken   = 256
)

var (
	ErrBadRequest = errors.New("egress: bad request")
	ErrNoToken    = errors.New("egress: no token")
)

type Request struct {
	Target netip.AddrPort
	Token  string
	Exit   string
}

func ParseConnect(head []byte) (Request, error) {
	var r Request
	if len(head) > MaxHead || !bytes.HasSuffix(head, []byte("\r\n\r\n")) {
		return r, ErrBadRequest
	}
	lines := strings.Split(string(head[:len(head)-4]), "\r\n")
	if len(lines) > maxHeaders+1 {
		return r, ErrBadRequest
	}
	method, rest, ok1 := strings.Cut(lines[0], " ")
	target, proto, ok2 := strings.Cut(rest, " ")
	if !ok1 || !ok2 || method != "CONNECT" || proto != "HTTP/1.1" {
		return r, ErrBadRequest
	}
	ap, err := netip.ParseAddrPort(target)
	if err != nil || ap.Port() == 0 || ap.Addr().Zone() != "" {
		return r, ErrBadRequest
	}
	a := ap.Addr().Unmap()
	if a.IsUnspecified() || a.IsLoopback() || a.IsMulticast() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() || a.IsInterfaceLocalMulticast() {
		return r, ErrBadRequest
	}
	r.Target = netip.AddrPortFrom(a, ap.Port())
	var auth, exit []string
	for _, line := range lines[1:] {
		name, value, ok := strings.Cut(line, ":")
		if !ok || !token(name) || !visible(value) {
			return r, ErrBadRequest
		}
		value = strings.Trim(value, " \t")
		switch {
		case strings.EqualFold(name, "Proxy-Authorization"):
			auth = append(auth, value)
		case strings.EqualFold(name, netplan.HeaderExit):
			exit = append(exit, value)
		}
	}
	if len(auth) > 1 || len(exit) != 1 || !exits.ValidID(exit[0]) {
		return r, ErrBadRequest
	}
	r.Exit = exit[0]
	if len(auth) == 0 {
		return r, ErrNoToken
	}
	scheme, tok, ok := strings.Cut(auth[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || tok == "" || len(tok) > maxToken || strings.ContainsAny(tok, " \t") {
		return r, ErrNoToken
	}
	r.Token = tok
	return r, nil
}

func token(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if c <= ' ' || c >= 0x7f || strings.IndexByte(`"(),/:;<=>?@[\]{}`, c) >= 0 {
			return false
		}
	}
	return true
}

func visible(s string) bool {
	for i := range len(s) {
		if c := s[i]; (c < ' ' && c != '\t') || c == 0x7f {
			return false
		}
	}
	return true
}
