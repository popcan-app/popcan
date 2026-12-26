package traffic

import (
	"maps"
	"net"
	"net/netip"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	pinWindow  = 10 * time.Minute
	pinStrikes = 2
	pinCap     = 4096

	ReasonPinned   = "pinned"
	ReasonUpstream = "upstream"
)

type Pin struct {
	Package string    `json:"package"`
	Host    string    `json:"host"`
	Since   time.Time `json:"since"`
	Reason  string    `json:"reason" enum:"pinned,upstream" doc:"pinned: the app refused our certificate; upstream: the server refused Popcan's connection"`
}

var pinHostRe = regexp.MustCompile(`^([a-z0-9-]+\.)*[a-z0-9-]+$`)

// PinHost is the name a pin is kept under: the host, or the address of dst when there is no usable one. It is empty when neither is.
func PinHost(host, dst string) string {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if a, err := netip.ParseAddr(host); err == nil {
		return a.Unmap().WithZone("").String()
	}
	if len(host) <= 253 && pinHostRe.MatchString(host) {
		return host
	}
	if h, _, err := net.SplitHostPort(dst); err == nil {
		dst = h
	}
	if a, err := netip.ParseAddr(dst); err == nil {
		return a.Unmap().WithZone("").String()
	}
	return ""
}

type Pinning struct {
	mu      sync.Mutex
	now     func() time.Time
	strikes map[pinKey][]time.Time
	pinned  map[pinKey]pinWhy
}

type pinKey struct{ pkg, host string }

type pinWhy struct {
	since  time.Time
	reason string
}

func keyOf(pkg, host string) pinKey { return pinKey{pkg, PinHost(host, "")} }

func NewPinning(now func() time.Time) *Pinning {
	return &Pinning{now: now, strikes: map[pinKey][]time.Time{}, pinned: map[pinKey]pinWhy{}}
}

// Alert records a client-sent TLS alert after our leaf was offered. Resets and timeouts
// during the handshake happen for many unrelated reasons and do not count.
func (p *Pinning) Alert(pkg, host string, alert uint8) bool {
	if !pinAlert(alert) {
		return false
	}
	return p.strike(keyOf(pkg, host), ReasonPinned)
}

// Closed records a client that completed the handshake with our leaf and closed the
// connection at once without sending a byte, as certificate pinners checking the chain
// after the handshake (OkHttp's CertificatePinner) do.
func (p *Pinning) Closed(pkg, host string) bool {
	return p.strike(keyOf(pkg, host), ReasonPinned)
}

// Upstream records a server that refused the TLS connection Popcan opened in the app's place, or whose certificate Popcan does not trust.
func (p *Pinning) Upstream(pkg, host string) bool {
	return p.strike(keyOf(pkg, host), ReasonUpstream)
}

func (p *Pinning) strike(k pinKey, reason string) bool {
	if k.host == "" {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	if _, ok := p.pinned[k]; ok {
		p.pinned[k] = pinWhy{since: now, reason: reason}
		return true
	}
	var keep []time.Time
	for _, t := range p.strikes[k] {
		if now.Sub(t) < pinWindow {
			keep = append(keep, t)
		}
	}
	keep = append(keep, now)
	if len(keep) >= pinStrikes {
		delete(p.strikes, k)
		if len(p.pinned) >= pinCap {
			p.dropOldest()
		}
		p.pinned[k] = pinWhy{since: now, reason: reason}
		return true
	}
	if len(p.strikes) >= pinCap {
		for old := range p.strikes {
			delete(p.strikes, old)
			break
		}
	}
	p.strikes[k] = keep
	return false
}

func (p *Pinning) dropOldest() {
	var oldest pinKey
	var at time.Time
	for k, w := range p.pinned {
		if at.IsZero() || w.since.Before(at) {
			oldest, at = k, w.since
		}
	}
	delete(p.pinned, oldest)
}

func pinAlert(a uint8) bool {
	switch a {
	case 42, 43, 44, 45, 46, 48:
		return true
	}
	return false
}

func (p *Pinning) Pinned(pkg, host string) bool { return p.Reason(pkg, host) != "" }

// Reason is why an app's connections to host pass through undecrypted, empty when they do not.
func (p *Pinning) Reason(pkg, host string) string {
	k := keyOf(pkg, host)
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pinned[k].reason
}

func (p *Pinning) Forget(pkg, host string) {
	k := keyOf(pkg, host)
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.pinned, k)
	delete(p.strikes, k)
}

// ForgetApps drops what is kept of every app gone names.
func (p *Pinning) ForgetApps(gone func(pkg string) bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	maps.DeleteFunc(p.pinned, func(k pinKey, _ pinWhy) bool { return gone(k.pkg) })
	maps.DeleteFunc(p.strikes, func(k pinKey, _ []time.Time) bool { return gone(k.pkg) })
}

func (p *Pinning) List() []Pin {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []Pin
	for k, w := range p.pinned {
		out = append(out, Pin{Package: k.pkg, Host: k.host, Since: w.since, Reason: w.reason})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Package != out[j].Package {
			return out[i].Package < out[j].Package
		}
		return out[i].Host < out[j].Host
	})
	return out
}
