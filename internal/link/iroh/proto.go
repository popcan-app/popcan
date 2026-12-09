package iroh

import (
	"bytes"
	"encoding/json"
	"io"
	"net/netip"
	"slices"
	"strings"

	"github.com/popcan-app/contracts/id"
	"github.com/popcan-app/contracts/relay"
)

const (
	Version   = 3
	MaxLine   = 1024
	MaxAnswer = 2048
	MaxAddrs  = 8
	MaxPeers  = 8
	maxURL    = 256

	ALPNJoin = "popcan/join/1"
	ALPNMesh = "popcan/mesh/1"
)

func knownALPN(a string) bool { return a == ALPNJoin || a == ALPNMesh }

func allowItem(alpn string, peers []relay.EndpointID) string {
	if len(peers) == 0 {
		return alpn
	}
	ids := make([]string, 0, len(peers))
	for _, p := range peers {
		ids = append(ids, p.String())
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	return alpn + "=" + strings.Join(ids, ",")
}

type statusLine struct {
	Addrs []string `json:"addrs"`
	ID    string   `json:"id"`
	Relay *string  `json:"relay"`
	V     int      `json:"v"`
}

type allowLine struct {
	ALPNs []string `json:"alpns"`
	V     int      `json:"v"`
}

type headerLine struct {
	ALPN   string `json:"alpn"`
	Remote string `json:"remote"`
	V      int    `json:"v"`
}

type errorLine struct {
	Error string `json:"error"`
}

func strict(raw []byte, v any) bool {
	if len(raw) == 0 || len(raw) > MaxAnswer || json.Unmarshal(raw, v) != nil {
		return false
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	return e.Encode(v) == nil && bytes.Equal(b.Bytes(), raw)
}

func refusal(raw []byte) error {
	var e errorLine
	if !strict(raw, &e) {
		return ErrProtocol
	}
	switch e.Error {
	case "busy":
		return ErrBusy
	case "dial":
		return ErrUnreachable
	case "alpn":
		return errALPN
	case "closed":
		return ErrDown
	}
	return ErrProtocol
}

type Status struct {
	Relay string
	Addrs []netip.AddrPort
}

func parseStatus(raw []byte, own relay.EndpointID) (Status, error) {
	var l statusLine
	if !strict(raw, &l) {
		return Status{}, refusal(raw)
	}
	if l.V != Version || l.ID != own.String() || l.Addrs == nil || len(l.Addrs) > MaxAddrs {
		return Status{}, ErrProtocol
	}
	out := Status{Addrs: make([]netip.AddrPort, 0, len(l.Addrs))}
	for _, a := range l.Addrs {
		ap, err := netip.ParseAddrPort(a)
		if err != nil || ap.Port() == 0 {
			return Status{}, ErrProtocol
		}
		out.Addrs = append(out.Addrs, ap)
	}
	if l.Relay != nil {
		if !relayText(*l.Relay) {
			return Status{}, ErrProtocol
		}
		out.Relay = *l.Relay
	}
	return out, nil
}

func parseAllow(raw []byte, want []string) error {
	var l allowLine
	if !strict(raw, &l) {
		return refusal(raw)
	}
	if l.V != Version || !slices.Equal(l.ALPNs, want) {
		return ErrProtocol
	}
	return nil
}

func parseHeader(raw []byte, alpn string) (relay.EndpointID, error) {
	var l headerLine
	if !strict(raw, &l) {
		return relay.EndpointID{}, refusal(raw)
	}
	if l.V != Version || l.ALPN != alpn {
		return relay.EndpointID{}, ErrProtocol
	}
	remote, err := relay.ParseEndpointID(l.Remote)
	if err != nil || id.WeakKey(remote[:]) {
		return relay.EndpointID{}, ErrProtocol
	}
	return remote, nil
}

func relayText(u string) bool {
	return u != "" && len(u) <= maxURL && strings.Contains(u, "://") && !strings.ContainsFunc(u, func(r rune) bool { return r <= ' ' || r > '~' || r == '"' || r == '\\' })
}

func readLine(r io.Reader) ([]byte, error) {
	out := make([]byte, 0, 256)
	var b [1]byte
	for len(out) < MaxAnswer {
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return nil, ErrDown
		}
		out = append(out, b[0])
		if b[0] == '\n' {
			return out, nil
		}
	}
	return nil, ErrProtocol
}
