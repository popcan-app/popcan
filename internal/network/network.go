package network

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/traffic"
)

var (
	ErrPackage = errors.New("network: invalid package name")
	ErrLease   = errors.New("network: the lease does not hold that app")
	ErrRestart = errors.New("network: the phone decrypts apps without a choice of their own only after its next restart")
)

type Service struct {
	st   *store.Store
	q    *db.Queries
	now  func() time.Time
	Pol  *traffic.Policies
	Pins *traffic.Pinning
	Ring *traffic.Ring
	// Replays keeps what replaying a work's GET requests needs (DECISIONS 123).
	Replays *traffic.Replays
	// Holds tells whether lease (a work id the server issued) holds pkg.
	Holds func(pkg, lease string) bool

	flowMu   sync.Mutex
	mu       sync.Mutex
	ca       *traffic.CA
	watchers []func()
	np       *plane
	sec      secrets.Store
	check    ExitValidator
	systemCA caTrust

	sendReplay ReplaySender
	lines      machines.Lines
}

type caTrust struct {
	sha         string
	unsupported bool
}

func New(ctx context.Context, st *store.Store, now func() time.Time) (*Service, error) {
	pins := traffic.NewPinning(now)
	s := &Service{st: st, q: st.Q, now: now, Pins: pins, Pol: traffic.NewPolicies(now, pins), Ring: traffic.NewRing(traffic.RingSize), Replays: traffic.NewReplays(now), np: newPlane()}
	s.Pol.SetDefault(traffic.Always)
	rows, err := st.Q.ListTrafficPolicies(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if r.Device != fleet.PhoneID {
			continue
		}
		_ = s.Pol.Set(traffic.AppPolicy{Package: r.Package, Mode: traffic.Mode(r.Mode), Consent: r.Consent != 0})
	}
	return s, nil
}

func (s *Service) Watch(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.watchers = append(s.watchers, f)
}

func (s *Service) ForgetPin(pkg, host string) {
	s.Pins.Forget(pkg, host)
	s.changed()
}

func (s *Service) changed() {
	s.np.invalidate()
	s.mu.Lock()
	ws := append([]func(){}, s.watchers...)
	s.mu.Unlock()
	for _, f := range ws {
		f()
	}
}

func (s *Service) CA(ctx context.Context) (*traffic.CA, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ca != nil {
		return s.ca, nil
	}
	row, err := s.q.GetDeviceCA(ctx, fleet.PhoneID)
	if errors.Is(err, sql.ErrNoRows) {
		cp, kp, gerr := traffic.NewCA("Popcan phone", s.now)
		if gerr != nil {
			return nil, gerr
		}
		if err := s.q.PutDeviceCA(ctx, db.PutDeviceCAParams{Device: fleet.PhoneID, CertPem: cp, KeyPem: kp, CreatedAt: s.now().Unix()}); err != nil {
			return nil, err
		}
		row, err = s.q.GetDeviceCA(ctx, fleet.PhoneID)
	}
	if err != nil {
		return nil, err
	}
	ca, err := traffic.LoadCA(row.CertPem, row.KeyPem, s.now, 0)
	if err != nil {
		return nil, err
	}
	s.ca = ca
	return ca, nil
}

func (s *Service) RotateCA(ctx context.Context) (*traffic.CA, error) {
	s.mu.Lock()
	s.ca = nil
	err := s.q.DeleteDeviceCA(ctx, fleet.PhoneID)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	ca, err := s.CA(ctx)
	if err == nil {
		s.changed()
	}
	return ca, err
}

func (s *Service) SetPolicy(ctx context.Context, ap traffic.AppPolicy) error {
	if _, _, ok := deviceapi.ParseAppTarget(ap.Package); !ok {
		return ErrPackage
	}
	if !ap.Mode.Valid() && ap.Mode != traffic.Inherit {
		return traffic.ErrMode
	}
	if traffic.Private(ap.Package) {
		return traffic.ErrPrivate
	}
	var err error
	if ap.Mode == traffic.Inherit {
		err = s.q.DeleteTrafficPolicy(ctx, db.DeleteTrafficPolicyParams{Device: fleet.PhoneID, Package: ap.Package})
	} else {
		consent := int64(0)
		if ap.Consent && ap.Mode != traffic.Never {
			consent = 1
		}
		err = s.q.PutTrafficPolicy(ctx, db.PutTrafficPolicyParams{Device: fleet.PhoneID, Package: ap.Package, Mode: string(ap.Mode), Consent: consent, UpdatedAt: s.now().Unix()})
	}
	if err != nil {
		return err
	}
	if err := s.choose(func() error { return s.Pol.Set(ap) }); err != nil {
		return err
	}
	s.changed()
	return nil
}

func (s *Service) OpenWindow(ctx context.Context, pkg, lease string, ttl time.Duration) (traffic.Window, error) {
	if lease != "" && (s.Holds == nil || !s.Holds(pkg, lease)) {
		return traffic.Window{}, ErrLease
	}
	if ap := s.Pol.Get(pkg); ap.Default && ap.Mode == traffic.Always && !s.SystemCA(ctx) {
		return traffic.Window{}, ErrRestart
	}
	w, err := s.Pol.Open(pkg, lease, ttl)
	if err == nil {
		s.changed()
	}
	return w, err
}

func (s *Service) CloseWindow(id string) error {
	if err := s.Pol.Close(id); err != nil {
		return err
	}
	s.changed()
	return nil
}

func (s *Service) LeaseEnded(lease string) {
	if s.Pol.CloseLease(lease) > 0 {
		s.changed()
	}
}

// SetDefault switches capture for every app without a choice of its own (setting
// network.mitm) and re-plans the phone.
func (s *Service) SetDefault(on bool) {
	m := traffic.Never
	if on {
		m = traffic.Always
	}
	if s.Pol.Default() == m {
		return
	}
	_ = s.choose(func() error { s.Pol.SetDefault(m); return nil })
	s.changed()
}

// NoteSystemCA records the fingerprint of the phone CA the device trusts as a system CA
// (from POPCAN_CA_CERTS at boot), empty when it trusts none of ours; supported is false
// when its image cannot trust one (no feature caCerts), so a restart would not help.
func (s *Service) NoteSystemCA(sha string, supported bool) {
	now := caTrust{sha: sha, unsupported: !supported}
	s.mu.Lock()
	was := s.systemCA
	s.systemCA = now
	s.mu.Unlock()
	if was != now {
		s.changed()
	}
}

// SystemCA tells whether the phone trusts its current CA as a system CA, which the
// default capture needs: apps that ignore user CAs would fail every connection otherwise.
func (s *Service) SystemCA(ctx context.Context) bool {
	s.mu.Lock()
	sha := s.systemCA.sha
	s.mu.Unlock()
	if sha == "" {
		return false
	}
	ca, err := s.CA(ctx)
	return err == nil && strings.EqualFold(ca.Fingerprint(), sha)
}

// DefaultOn is whether apps without a choice of their own are decrypted on the phone now.
func (s *Service) DefaultOn(ctx context.Context) bool {
	return s.Pol.Default() == traffic.Always && s.SystemCA(ctx)
}

func (s *Service) unsupported() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.systemCA.unsupported
}

// DeviceCapture is the default's state on the phone: CaptureOn, CaptureGlobal,
// CaptureRestart (a restart makes the device trust its current CA, after it was created
// before the default or the CA was rotated) or CaptureUnsupported.
func (s *Service) DeviceCapture(ctx context.Context) string {
	switch {
	case s.Pol.Default() != traffic.Always:
		return CaptureGlobal
	case s.SystemCA(ctx):
		return CaptureOn
	case s.unsupported():
		return CaptureUnsupported
	default:
		return CaptureRestart
	}
}

const (
	CaptureOn          = "on"
	CaptureWindow      = "window"
	CaptureOwner       = "owner-off"
	CaptureGlobal      = "default-off"
	CaptureBrowser     = "browser"
	CaptureConsent     = "no-consent"
	CaptureRestart     = "restart"
	CaptureUnsupported = "unsupported"
)

// Capture is what happens to an app's TLS on a device, for the panel and for agents.
type Capture struct {
	Package string       `json:"package"`
	Mode    traffic.Mode `json:"mode" enum:"never,task,always"`
	Own     bool         `json:"own" doc:"The owner chose the mode for this app; otherwise the default applies"`
	Default traffic.Mode `json:"default" enum:"never,always"`
	State   string       `json:"state" enum:"on,window,owner-off,default-off,browser,no-consent,restart,unsupported" doc:"on: decrypted; window: decrypted while an agent's work holds the app; owner-off: the owner chose never; default-off: capture is off for apps without a choice; browser: the browser is not read unless the owner chooses it; no-consent: the owner's choice lacks consent; restart: decrypted after the device restarts and trusts its CA as a system CA; unsupported: the device's image cannot trust a system CA, so only an image update helps"`
	Pinned  []string     `json:"pinned" doc:"Hosts whose traffic passes through undecrypted, because the app refused our certificate or the server refused our connection"`
}

func (s *Service) Capture(ctx context.Context, pkg string) Capture {
	ap := s.Pol.Get(pkg)
	c := Capture{Package: pkg, Mode: ap.Mode, Own: !ap.Default, Default: s.Pol.Default(), Pinned: []string{}}
	if traffic.IsBrowser(pkg) {
		c.Default = traffic.Never
	}
	for _, p := range s.Pins.List() {
		if p.Package == pkg {
			c.Pinned = append(c.Pinned, p.Host)
		}
	}
	switch {
	case ap.Mode == traffic.Never && ap.Default && traffic.IsBrowser(pkg):
		c.State = CaptureBrowser
	case ap.Mode == traffic.Never && ap.Default:
		c.State = CaptureGlobal
	case ap.Mode == traffic.Never:
		c.State = CaptureOwner
	case !ap.Consent:
		c.State = CaptureConsent
	case ap.Default && !s.SystemCA(ctx):
		c.State = CaptureRestart
		if s.unsupported() {
			c.State = CaptureUnsupported
		}
	case ap.Mode == traffic.Task:
		c.State = CaptureWindow
	default:
		c.State = CaptureOn
	}
	return c
}
