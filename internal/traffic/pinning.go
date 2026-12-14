package traffic

import (
	"sort"
	"sync"
	"time"
)

const (
	pinWindow  = 10 * time.Minute
	pinStrikes = 2
	pinCap     = 4096
)

type Pin struct {
	Package string    `json:"package"`
	Host    string    `json:"host"`
	Since   time.Time `json:"since"`
}

type Pinning struct {
	mu      sync.Mutex
	now     func() time.Time
	strikes map[pinKey][]time.Time
	pinned  map[pinKey]time.Time
}

type pinKey struct{ pkg, host string }

func NewPinning(now func() time.Time) *Pinning {
	return &Pinning{now: now, strikes: map[pinKey][]time.Time{}, pinned: map[pinKey]time.Time{}}
}

// Alert records a client-sent TLS alert after our leaf was offered. Resets and timeouts
// during the handshake happen for many unrelated reasons and do not count.
func (p *Pinning) Alert(pkg, host string, alert uint8) bool {
	if !pinAlert(alert) {
		return false
	}
	return p.strike(pinKey{pkg, host})
}

// Closed records a client that completed the handshake with our leaf and closed the
// connection at once without sending a byte, as certificate pinners checking the chain
// after the handshake (OkHttp's CertificatePinner) do.
func (p *Pinning) Closed(pkg, host string) bool {
	return p.strike(pinKey{pkg, host})
}

func (p *Pinning) strike(k pinKey) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.pinned[k]; ok {
		return true
	}
	now := p.now()
	var keep []time.Time
	for _, t := range p.strikes[k] {
		if now.Sub(t) < pinWindow {
			keep = append(keep, t)
		}
	}
	keep = append(keep, now)
	if len(keep) >= pinStrikes {
		delete(p.strikes, k)
		if len(p.pinned) < pinCap {
			p.pinned[k] = now
		}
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

func pinAlert(a uint8) bool {
	switch a {
	case 42, 43, 44, 45, 46, 48:
		return true
	}
	return false
}

func (p *Pinning) Pinned(pkg, host string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ok := p.pinned[pinKey{pkg, host}]
	return ok
}

func (p *Pinning) Forget(pkg, host string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.pinned, pinKey{pkg, host})
	delete(p.strikes, pinKey{pkg, host})
}

func (p *Pinning) List() []Pin {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []Pin
	for k, t := range p.pinned {
		out = append(out, Pin{Package: k.pkg, Host: k.host, Since: t})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Package != out[j].Package {
			return out[i].Package < out[j].Package
		}
		return out[i].Host < out[j].Host
	})
	return out
}
