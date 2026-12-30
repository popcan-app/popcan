package fritzbox

import (
	"net/netip"
	"net/url"
	"strings"

	"github.com/popcan-app/popcan/internal/dialguard"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/voice"
)

func home(a netip.Addr) bool { return dialguard.Near.Allows(a) && dialguard.Network.Allows(a) }

// CleanAddress takes what an owner types for a box: a name or an address in the home network, also as a link.
func CleanAddress(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.User != nil || u.Port() != "" {
			return "", fault(FaultAddress, telephony.ErrInvalid)
		}
		s = u.Hostname()
	}
	s = strings.Trim(strings.TrimSuffix(s, "/"), "[]")
	if a, err := netip.ParseAddr(s); err == nil {
		if a.Zone() != "" || !home(a) {
			return "", fault(FaultAddress, telephony.ErrInvalid)
		}
		return a.Unmap().String(), nil
	}
	if !voice.ValidHost(s) || strings.Trim(s, "0123456789.") == "" {
		return "", fault(FaultAddress, telephony.ErrInvalid)
	}
	return s, nil
}

// full writes a number of the box with its country; empty when the box does not name one.
func full(raw, country string) string {
	digits := telephony.DialKeys(raw)
	switch {
	case strings.HasPrefix(digits, "+"):
	case strings.HasPrefix(digits, "00"):
		digits = "+" + digits[2:]
	case country != "" && strings.HasPrefix(digits, "0"):
		digits = "+" + country + digits[1:]
	default:
		return ""
	}
	n := telephony.Normalize(digits)
	if !strings.HasPrefix(n, "+") || strings.HasPrefix(n, "+0") {
		return ""
	}
	return n
}
