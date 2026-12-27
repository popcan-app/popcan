package traffic

import (
	"errors"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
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
	ErrPrivate  = errors.New("traffic: the traffic of this app is never decrypted")
	// ErrBrowser is what someone who looks for the browser's traffic is told while the owner chose nothing for it.
	ErrBrowser = errors.New(`the browser's own traffic is not read by default, so sites see an ordinary browser: read its page with web_page (devices.page in a skill), or ask for an address with http_fetch and via "browser" (http.fetch in a skill)`)
)

func (m Mode) Valid() bool { return m == Never || m == Task || m == Always }

type Window struct {
	ID      string    `json:"id"`
	Package string    `json:"package"`
	Lease   string    `json:"lease"`
	Until   time.Time `json:"until"`
}

type AppPolicy struct {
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
	apps    map[string]AppPolicy
	windows map[string]Window
	pinned  *Pinning
	seq     int
	def     Mode
}

func NewPolicies(now func() time.Time, pinned *Pinning) *Policies {
	p := &Policies{now: now, apps: map[string]AppPolicy{}, windows: map[string]Window{}, pinned: pinned, def: Never}
	for _, pkg := range deviceapi.BundledPackages {
		p.apps[pkg] = AppPolicy{Package: pkg, Mode: Never}
	}
	return p
}

// Private are the apps of the image that sign in to Google for the owner. No choice decrypts them, in no Android profile.
func Private(target string) bool {
	pkg, _, ok := deviceapi.ParseAppTarget(target)
	return ok && slices.Contains(deviceapi.BundledPackages, pkg)
}

// Browser is not read by default: sites then see the browser's own connection, and its pages are read with the page tools.
const Browser = "org.chromium.chrome"

// IsBrowser says whether an app target is the browser, in any Android profile. WebViews inside apps count as those apps.
func IsBrowser(target string) bool {
	pkg, _, ok := deviceapi.ParseAppTarget(target)
	return ok && pkg == Browser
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

func (p *Policies) effective(pkg string) AppPolicy {
	if ap, ok := p.apps[pkg]; ok {
		return ap
	}
	if base, user, ok := deviceapi.ParseAppTarget(pkg); ok && user > 0 {
		if ap, ok := p.apps[base]; ok {
			ap.Package = pkg
			ap.Default = true
			return ap
		}
	}
	if IsBrowser(pkg) {
		return AppPolicy{Package: pkg, Mode: Never, Default: true}
	}
	return AppPolicy{Package: pkg, Mode: p.def, Consent: p.def == Always, Default: true}
}

func (p *Policies) Set(ap AppPolicy) error {
	if !ap.Mode.Valid() && ap.Mode != Inherit {
		return ErrMode
	}
	if Private(ap.Package) {
		return ErrPrivate
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if ap.Mode == Inherit {
		delete(p.apps, ap.Package)
		return nil
	}
	ap.Default = false
	if ap.Mode == Never {
		ap.Consent = false
		for id, w := range p.windows {
			if w.Package == ap.Package {
				delete(p.windows, id)
				continue
			}
			if _, hasOwn := p.apps[w.Package]; !hasOwn {
				if base, user, ok := deviceapi.ParseAppTarget(w.Package); ok && user > 0 && base == ap.Package {
					delete(p.windows, id)
				}
			}
		}
	}
	p.apps[ap.Package] = ap
	return nil
}

// Get is the app's own choice, or the default marked Default.
func (p *Policies) Get(pkg string) AppPolicy {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.effective(pkg)
}

func (p *Policies) List() []AppPolicy {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []AppPolicy
	for _, ap := range p.apps {
		out = append(out, ap)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Package < out[j].Package })
	return out
}

func (p *Policies) Open(pkg, lease string, ttl time.Duration) (Window, error) {
	if ttl <= 0 || ttl > MaxWindow {
		ttl = MaxWindow
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	ap := p.effective(pkg)
	if ap.Mode == Never {
		return Window{}, ErrMode
	}
	if !ap.Consent {
		return Window{}, ErrConsent
	}
	p.seq++
	w := Window{ID: "w" + itoa(p.seq), Package: pkg, Lease: lease, Until: p.now().Add(ttl)}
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

func (p *Policies) Windows() []Window {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.expire()
	var out []Window
	for _, w := range p.windows {
		out = append(out, w)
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

func (p *Policies) Decide(pkg, host string) Decision {
	p.mu.Lock()
	defer p.mu.Unlock()
	ap := p.effective(pkg)
	if ap.Mode == Never {
		return Decision{Reason: "policy"}
	}
	if !ap.Consent {
		return Decision{Reason: "consent"}
	}
	if p.pinned != nil {
		if why := p.pinned.Reason(pkg, host); why != "" {
			return Decision{Reason: why}
		}
	}
	if ap.Mode == Always {
		return Decision{Decrypt: true, Reason: "always"}
	}
	p.expire()
	base, user, ok := deviceapi.ParseAppTarget(pkg)
	_, hasOwn := p.apps[pkg]
	for _, w := range p.windows {
		if w.Package == pkg || (!hasOwn && ok && user > 0 && w.Package == base) {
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
