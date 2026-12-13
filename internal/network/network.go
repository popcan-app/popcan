package network

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/traffic"
)

var (
	ErrPackage = errors.New("network: invalid package name")
	ErrLease   = errors.New("network: the lease does not hold that app")
	ErrRestart = errors.New("network: the device decrypts apps without a choice of their own only after its next restart")
)

var pkgRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)+$`)

type Service struct {
	q    *db.Queries
	now  func() time.Time
	Pol  *traffic.Policies
	Pins *traffic.Pinning
	Ring *traffic.Ring
	// Replays keeps what replaying a work's GET requests needs (DECISIONS 123).
	Replays *traffic.Replays
	// Holds tells whether lease (a work id the server issued) holds pkg on device.
	Holds func(device, pkg, lease string) bool

	mu       sync.Mutex
	cas      map[string]*traffic.CA
	watchers []func(device string)
	np       *plane
	sec      secrets.Store
	check    ExitValidator
	systemCA map[string]caTrust

	sendReplay ReplaySender
}

type caTrust struct {
	sha         string
	unsupported bool
}

func New(ctx context.Context, q *db.Queries, now func() time.Time) (*Service, error) {
	pins := traffic.NewPinning(now)
	s := &Service{q: q, now: now, Pins: pins, Pol: traffic.NewPolicies(now, pins), Ring: traffic.NewRing(traffic.RingSize), Replays: traffic.NewReplays(now), cas: map[string]*traffic.CA{}, np: newPlane(), systemCA: map[string]caTrust{}}
	s.Pol.SetDefault(traffic.Always)
	rows, err := q.ListTrafficPolicies(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		_ = s.Pol.Set(traffic.AppPolicy{Device: r.Device, Package: r.Package, Mode: traffic.Mode(r.Mode), Consent: r.Consent != 0})
	}
	return s, nil
}

func (s *Service) Watch(f func(device string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.watchers = append(s.watchers, f)
}

func (s *Service) ForgetPin(device, pkg, host string) {
	s.Pins.Forget(device, pkg, host)
	s.changed(device)
}

func (s *Service) changed(device string) {
	s.np.invalidate()
	s.mu.Lock()
	ws := append([]func(string){}, s.watchers...)
	s.mu.Unlock()
	for _, f := range ws {
		f(device)
	}
}

func (s *Service) CA(ctx context.Context, device string) (*traffic.CA, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ca, ok := s.cas[device]; ok {
		return ca, nil
	}
	row, err := s.q.GetDeviceCA(ctx, device)
	if errors.Is(err, sql.ErrNoRows) {
		cp, kp, gerr := traffic.NewCA("Popcan device "+device, s.now)
		if gerr != nil {
			return nil, gerr
		}
		if err := s.q.PutDeviceCA(ctx, db.PutDeviceCAParams{Device: device, CertPem: cp, KeyPem: kp, CreatedAt: s.now().Unix()}); err != nil {
			return nil, err
		}
		row, err = s.q.GetDeviceCA(ctx, device)
	}
	if err != nil {
		return nil, err
	}
	ca, err := traffic.LoadCA(row.CertPem, row.KeyPem, s.now, 0)
	if err != nil {
		return nil, err
	}
	s.cas[device] = ca
	return ca, nil
}

func (s *Service) RotateCA(ctx context.Context, device string) (*traffic.CA, error) {
	s.mu.Lock()
	delete(s.cas, device)
	err := s.q.DeleteDeviceCA(ctx, device)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	ca, err := s.CA(ctx, device)
	if err == nil {
		s.changed(device)
	}
	return ca, err
}

func (s *Service) SetPolicy(ctx context.Context, ap traffic.AppPolicy) error {
	if !pkgRe.MatchString(ap.Package) || len(ap.Package) > 255 {
		return ErrPackage
	}
	if !ap.Mode.Valid() && ap.Mode != traffic.Inherit {
		return traffic.ErrMode
	}
	var err error
	if ap.Mode == traffic.Inherit {
		err = s.q.DeleteTrafficPolicy(ctx, db.DeleteTrafficPolicyParams{Device: ap.Device, Package: ap.Package})
	} else {
		consent := int64(0)
		if ap.Consent && ap.Mode != traffic.Never {
			consent = 1
		}
		err = s.q.PutTrafficPolicy(ctx, db.PutTrafficPolicyParams{Device: ap.Device, Package: ap.Package, Mode: string(ap.Mode), Consent: consent, UpdatedAt: s.now().Unix()})
	}
	if err != nil {
		return err
	}
	if err := s.Pol.Set(ap); err != nil {
		return err
	}
	s.changed(ap.Device)
	return nil
}

func (s *Service) OpenWindow(ctx context.Context, device, pkg, lease string, ttl time.Duration) (traffic.Window, error) {
	if lease != "" && (s.Holds == nil || !s.Holds(device, pkg, lease)) {
		return traffic.Window{}, ErrLease
	}
	if ap := s.Pol.Get(device, pkg); ap.Default && ap.Mode == traffic.Always && !s.SystemCA(ctx, device) {
		return traffic.Window{}, ErrRestart
	}
	w, err := s.Pol.Open(device, pkg, lease, ttl)
	if err == nil {
		s.changed(device)
	}
	return w, err
}

func (s *Service) CloseWindow(device, id string) error {
	for _, w := range s.Pol.Windows(device) {
		if w.ID == id {
			if err := s.Pol.Close(id); err != nil {
				return err
			}
			s.changed(device)
			return nil
		}
	}
	return traffic.ErrNoWindow
}

func (s *Service) LeaseEnded(device, lease string) {
	if s.Pol.CloseLease(lease) > 0 {
		s.changed(device)
	}
}

// SetDefault switches capture for every app without a choice of its own (setting
// network.mitm) and re-plans every device.
func (s *Service) SetDefault(on bool) {
	m := traffic.Never
	if on {
		m = traffic.Always
	}
	if s.Pol.Default() == m {
		return
	}
	s.Pol.SetDefault(m)
	s.changed("")
}

// NoteSystemCA records the fingerprint of the device CA the device trusts as a system CA
// (from POPCAN_CA_CERTS at boot), empty when it trusts none of ours; supported is false
// when its image cannot trust one (no feature caCerts), so a restart would not help.
func (s *Service) NoteSystemCA(device, sha string, supported bool) {
	now := caTrust{sha: sha, unsupported: !supported}
	s.mu.Lock()
	was := s.systemCA[device]
	s.systemCA[device] = now
	s.mu.Unlock()
	if was != now {
		s.changed(device)
	}
}

// SystemCA tells whether the device trusts its current CA as a system CA, which the
// default capture needs: apps that ignore user CAs would fail every connection otherwise.
func (s *Service) SystemCA(ctx context.Context, device string) bool {
	s.mu.Lock()
	sha := s.systemCA[device].sha
	s.mu.Unlock()
	if sha == "" {
		return false
	}
	ca, err := s.CA(ctx, device)
	return err == nil && strings.EqualFold(ca.Fingerprint(), sha)
}

// DefaultOn is whether apps without a choice of their own are decrypted on device now.
func (s *Service) DefaultOn(ctx context.Context, device string) bool {
	return s.Pol.Default() == traffic.Always && s.SystemCA(ctx, device)
}

func (s *Service) unsupported(device string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.systemCA[device].unsupported
}

// DeviceCapture is the default's state on device: CaptureOn, CaptureGlobal,
// CaptureRestart (a restart makes the device trust its current CA, after it was created
// before the default or the CA was rotated) or CaptureUnsupported.
func (s *Service) DeviceCapture(ctx context.Context, device string) string {
	switch {
	case s.Pol.Default() != traffic.Always:
		return CaptureGlobal
	case s.SystemCA(ctx, device):
		return CaptureOn
	case s.unsupported(device):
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
	State   string       `json:"state" enum:"on,window,owner-off,default-off,no-consent,restart,unsupported" doc:"on: decrypted; window: decrypted while an agent's work holds the app; owner-off: the owner chose never; default-off: capture is off for apps without a choice; no-consent: the owner's choice lacks consent; restart: decrypted after the device restarts and trusts its CA as a system CA; unsupported: the device's image cannot trust a system CA, so only an image update helps"`
	Pinned  []string     `json:"pinned" doc:"Hosts the app refused our certificate for; their traffic passes through undecrypted"`
}

func (s *Service) Capture(ctx context.Context, device, pkg string) Capture {
	ap := s.Pol.Get(device, pkg)
	c := Capture{Package: pkg, Mode: ap.Mode, Own: !ap.Default, Default: s.Pol.Default(), Pinned: []string{}}
	for _, p := range s.Pins.List(device) {
		if p.Package == pkg {
			c.Pinned = append(c.Pinned, p.Host)
		}
	}
	switch {
	case ap.Mode == traffic.Never && ap.Default:
		c.State = CaptureGlobal
	case ap.Mode == traffic.Never:
		c.State = CaptureOwner
	case !ap.Consent:
		c.State = CaptureConsent
	case ap.Default && !s.SystemCA(ctx, device):
		c.State = CaptureRestart
		if s.unsupported(device) {
			c.State = CaptureUnsupported
		}
	case ap.Mode == traffic.Task:
		c.State = CaptureWindow
	default:
		c.State = CaptureOn
	}
	return c
}
