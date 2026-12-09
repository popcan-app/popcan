package network

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/traffic"
)

var (
	ErrPackage = errors.New("network: invalid package name")
	ErrLease   = errors.New("network: the lease does not hold that app")
)

var pkgRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)+$`)

type Service struct {
	q    *db.Queries
	now  func() time.Time
	Pol  *traffic.Policies
	Pins *traffic.Pinning
	Ring *traffic.Ring
	// Holds tells whether lease (a work id the server issued) holds pkg on device.
	Holds func(device, pkg, lease string) bool

	mu       sync.Mutex
	cas      map[string]*traffic.CA
	watchers []func(device string)
	np       *plane
	sec      secrets.Store
	check    ExitValidator
}

func New(ctx context.Context, q *db.Queries, now func() time.Time) (*Service, error) {
	pins := traffic.NewPinning(now)
	s := &Service{q: q, now: now, Pins: pins, Pol: traffic.NewPolicies(now, pins), Ring: traffic.NewRing(traffic.RingSize), cas: map[string]*traffic.CA{}, np: newPlane()}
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
	if !ap.Mode.Valid() {
		return traffic.ErrMode
	}
	var err error
	if ap.Mode == traffic.Never {
		err = s.q.DeleteTrafficPolicy(ctx, db.DeleteTrafficPolicyParams{Device: ap.Device, Package: ap.Package})
	} else {
		consent := int64(0)
		if ap.Consent {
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

func (s *Service) OpenWindow(device, pkg, lease string, ttl time.Duration) (traffic.Window, error) {
	if lease != "" && (s.Holds == nil || !s.Holds(device, pkg, lease)) {
		return traffic.Window{}, ErrLease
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
