package routing

import (
	"bufio"
	"encoding/base64"
	"errors"
	"net/netip"
	"strconv"
	"strings"
)

var ErrConfig = errors.New("routing: invalid WireGuard config")

const maxConfig = 16 * 1024

type WireGuard struct {
	PrivateKey   string   `json:"privateKey"`
	Addresses    []string `json:"addresses"`
	DNS          []string `json:"dns,omitempty"`
	MTU          int      `json:"mtu,omitempty"`
	PeerKey      string   `json:"peerKey"`
	PresharedKey string   `json:"presharedKey,omitempty"`
	Endpoint     string   `json:"endpoint"`
	AllowedIPs   []string `json:"allowedIps"`
	Keepalive    int      `json:"keepalive,omitempty"`
}

func wgKey(s string) bool {
	b, err := base64.StdEncoding.Strict().DecodeString(s)
	return err == nil && len(b) == 32
}

func list(v string) []string {
	var out []string
	for f := range strings.SplitSeq(v, ",") {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

func validEndpoint(ep string) bool {
	i := strings.LastIndexByte(ep, ':')
	if i <= 0 {
		return false
	}
	host, port := strings.Trim(ep[:i], "[]"), ep[i+1:]
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 || host == "" || len(host) > 253 {
		return false
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return true
	}
	for _, r := range host {
		if !(r == '.' || r == '-' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) { //nolint:staticcheck // reads as the allowed set
			return false
		}
	}
	return true
}

func ParseWireGuard(text string) (WireGuard, error) {
	var w WireGuard
	if len(text) > maxConfig {
		return w, ErrConfig
	}
	section, peers := "", 0
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if i := strings.IndexAny(line, "#;"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			if section == "peer" {
				peers++
			}
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return w, ErrConfig
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch section + "." + k {
		case "interface.privatekey":
			w.PrivateKey = v
		case "interface.address":
			w.Addresses = append(w.Addresses, list(v)...)
		case "interface.dns":
			w.DNS = append(w.DNS, list(v)...)
		case "interface.mtu":
			n, err := strconv.Atoi(v)
			if err != nil || n < 576 || n > 9000 {
				return w, ErrConfig
			}
			w.MTU = n
		case "peer.publickey":
			w.PeerKey = v
		case "peer.presharedkey":
			w.PresharedKey = v
		case "peer.endpoint":
			w.Endpoint = v
		case "peer.allowedips":
			w.AllowedIPs = append(w.AllowedIPs, list(v)...)
		case "peer.persistentkeepalive":
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 || n > 65535 {
				return w, ErrConfig
			}
			w.Keepalive = n
		}
	}
	if sc.Err() != nil || peers != 1 || !wgKey(w.PrivateKey) || !wgKey(w.PeerKey) || (w.PresharedKey != "" && !wgKey(w.PresharedKey)) || !validEndpoint(w.Endpoint) {
		return w, ErrConfig
	}
	if len(w.Addresses) == 0 || len(w.AllowedIPs) == 0 || len(w.Addresses) > 8 || len(w.AllowedIPs) > 64 || len(w.DNS) > 8 {
		return w, ErrConfig
	}
	for _, a := range append(append([]string{}, w.Addresses...), w.AllowedIPs...) {
		if _, err := netip.ParsePrefix(a); err != nil {
			if _, err := netip.ParseAddr(a); err != nil {
				return w, ErrConfig
			}
		}
	}
	for _, d := range w.DNS {
		if _, err := netip.ParseAddr(d); err != nil {
			return w, ErrConfig
		}
	}
	return w, nil
}
