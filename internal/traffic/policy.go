package traffic

import (
	"errors"
	"sort"
	"sync"
	"time"
)

type Mode string

const (
	Never  Mode = "never"
	Task   Mode = "task"
	Always Mode = "always"
	// Inherit drops an app's own choice so the default applies again; it is never stored.
	Inherit Mode = "default"
)

const MaxWindow = 30 * time.Minute

var (
	ErrMode     = errors.New("traffic: unknown mode")
	ErrNoWindow = errors.New("traffic: no such window")
	ErrConsent  = errors.New("traffic: owner consent needed")
)

func (m Mode) Valid() bool { return m == Never || m == Task || m == Always }

type Window struct {
	ID      string    `json:"id"`
	Device  string    `json:"device"`
	Package string    `json:"package"`
	Lease   string    `json:"lease"`
	Until   time.Time `json:"until"`
}

type AppPolicy struct {
	Device  string `json:"device"`
	Package string `json:"package"`
	Mode    Mode   `json:"mode"`
	Consent bool   `json:"consent"`
	Default bool   `json:"default,omitempty" doc:"No choice of its own: the default applies"`
}

type Decision struct {
	Decrypt bool   `json:"decrypt"`
	Reason  string `json:"reason"`
}

type Policies struct {
	mu      sync.Mutex
	now     func() time.Time
	apps    map[key]AppPolicy
	windows map[string]Window
	pinned  *Pinning
	seq     int
	def     Mode
}

type key struct{ device, pkg string }

func NewPolicies(now func() time.Time, pinned *Pinning) *Policies {
	return &Policies{now: now, apps: map[key]AppPolicy{}, windows: map[string]Window{}, pinned: pinned, def: Never}
}

// SetDefault is the mode of every app without a choice of its own: Always or Never.
func (p *Policies) SetDefault(m Mode) {
	if m != Always {
		m = Never
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.def = m
}

func (p *Policies) Default() Mode {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.def
}

func (p *Policies) effective(device, pkg string) AppPolicy {
	if ap, ok := p.apps[key{device, pkg}]; ok {
		return ap
	}
	return AppPolicy{Device: device, Package: pkg, Mode: p.def, Consent: p.def == Always, Default: true}
}

func (p *Policies) Set(ap AppPolicy) error {
	if !ap.Mode.Valid() && ap.Mode != Inherit {
		return ErrMode
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	k := key{ap.Device, ap.Package}
	if ap.Mode == Inherit {
		delete(p.apps, k)
		return nil
	}
	ap.Default = false
	if ap.Mode == Never {
		ap.Consent = false
		for id, w := range p.windows {
			if w.Device == ap.Device && w.Package == ap.Package {
				delete(p.windows, id)
			}
		}
	}
	p.apps[k] = ap
	return nil
}

// Get is the app's own choice, or the default marked Default.
func (p *Policies) Get(device, pkg string) AppPolicy {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.effective(device, pkg)
}

func (p *Policies) List(device string) []AppPolicy {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []AppPolicy
	for k, ap := range p.apps {
		if k.device == device {
			out = append(out, ap)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Package < out[j].Package })
	return out
}

func (p *Policies) Open(device, pkg, lease string, ttl time.Duration) (Window, error) {
	if ttl <= 0 || ttl > MaxWindow {
		ttl = MaxWindow
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	ap := p.effective(device, pkg)
	if ap.Mode == Never {
		return Window{}, ErrMode
	}
	if !ap.Consent {
		return Window{}, ErrConsent
	}
	p.seq++
	w := Window{ID: "w" + itoa(p.seq), Device: device, Package: pkg, Lease: lease, Until: p.now().Add(ttl)}
	p.windows[w.ID] = w
	return w, nil
}

func (p *Policies) Close(id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.windows[id]; !ok {
		return ErrNoWindow
	}
	delete(p.windows, id)
	return nil
}

func (p *Policies) CloseLease(lease string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for id, w := range p.windows {
		if w.Lease == lease {
			delete(p.windows, id)
			n++
		}
	}
	return n
}

func (p *Policies) Windows(device string) []Window {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.expire()
	var out []Window
	for _, w := range p.windows {
		if device == "" || w.Device == device {
			out = append(out, w)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (p *Policies) expire() {
	now := p.now()
	for id, w := range p.windows {
		if !now.Before(w.Until) {
			delete(p.windows, id)
		}
	}
}

func (p *Policies) Decide(device, pkg, host string) Decision {
	p.mu.Lock()
	defer p.mu.Unlock()
	ap := p.effective(device, pkg)
	if ap.Mode == Never {
		return Decision{Reason: "policy"}
	}
	if !ap.Consent {
		return Decision{Reason: "consent"}
	}
	if p.pinned != nil && p.pinned.Pinned(device, pkg, host) {
		return Decision{Reason: "pinned"}
	}
	if ap.Mode == Always {
		return Decision{Decrypt: true, Reason: "always"}
	}
	p.expire()
	for _, w := range p.windows {
		if w.Device == device && w.Package == pkg {
			return Decision{Decrypt: true, Reason: "window"}
		}
	}
	return Decision{Reason: "no-window"}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
