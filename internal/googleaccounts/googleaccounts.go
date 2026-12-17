// Package googleaccounts lists, adds and removes the Google accounts of the phone for the owner alone.
package googleaccounts

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
)

const (
	DefaultEvery = 15 * time.Second
	signInFor    = 10 * time.Minute
	callWait     = 40 * time.Second
)

var screen = deviceapi.DisplaySpec{Name: "popcan-sign-in", Width: 720, Height: 1600, DPI: 280}

type Phone interface {
	Get(ctx context.Context) (fleet.Device, error)
	Do(ctx context.Context, f func(*deviceapi.Client) error) error
	Touch()
}

type Options struct {
	Phone Phone
	// Allowed is nil while Google services are agreed to and run on the phone.
	Allowed func(ctx context.Context) error
	Now     func() time.Time
	Log     *slog.Logger
}

type SignIn struct {
	Display int   `json:"display"`
	Width   int   `json:"width"`
	Height  int   `json:"height"`
	Until   int64 `json:"until" doc:"Popcan closes the sign-in then, in Unix seconds"`
}

// Service keeps at most one sign-in open. Its display is the owner's alone while it exists.
type Service struct {
	o    Options
	work sync.Mutex

	mu      sync.Mutex
	open    *SignIn
	ending  []int
	started bool
}

func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Service{o: o}
}

// Private says whether the display is the owner's sign-in, which nobody else may see or touch.
func (s *Service) Private(display int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return display > 0 && (s.open != nil && s.open.Display == display || slices.Contains(s.ending, display))
}

// Open says whether the keyboard and the focus may be the owner's sign-in now.
func (s *Service) Open() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.open != nil || len(s.ending) > 0
}

func (s *Service) Current() *SignIn {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.open == nil {
		return nil
	}
	c := *s.open
	return &c
}

func (s *Service) do(ctx context.Context, f func(context.Context, *deviceapi.Client) error) error {
	ctx, cancel := context.WithTimeout(ctx, callWait)
	defer cancel()
	return s.o.Phone.Do(ctx, func(c *deviceapi.Client) error { return f(ctx, c) })
}

func (s *Service) List(ctx context.Context) ([]string, error) {
	if err := s.o.Allowed(ctx); err != nil {
		return nil, err
	}
	var out []string
	err := s.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
		var err error
		out, err = c.GoogleAccounts(ctx)
		return err
	})
	return out, err
}

func (s *Service) Remove(ctx context.Context, email string) ([]string, error) {
	if err := s.o.Allowed(ctx); err != nil {
		return nil, err
	}
	var out []string
	err := s.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
		var err error
		out, err = c.RemoveGoogleAccount(ctx, email)
		return err
	})
	return out, err
}

// Start opens microG's own sign-in on a new display, or returns the one that is open.
func (s *Service) Start(ctx context.Context) (SignIn, error) {
	s.work.Lock()
	defer s.work.Unlock()
	if err := s.o.Allowed(ctx); err != nil {
		return SignIn{}, err
	}
	s.sweep(ctx)
	if cur := s.Current(); cur != nil {
		return *cur, nil
	}
	s.o.Phone.Touch()
	var id int
	err := s.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
		d, err := c.CreateDisplay(ctx, screen)
		id = d.ID
		return err
	})
	if err != nil {
		return SignIn{}, err
	}
	in := SignIn{Display: id, Width: screen.Width, Height: screen.Height, Until: s.o.Now().Add(signInFor).Unix()}
	s.mu.Lock()
	s.open = &in
	s.mu.Unlock()
	if err = s.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
		_, err := c.AddGoogleAccount(ctx, id)
		return err
	}); err == nil {
		err = s.o.Allowed(ctx)
	}
	if err != nil {
		s.end(context.WithoutCancel(ctx))
		return SignIn{}, err
	}
	return in, nil
}

func (s *Service) End(ctx context.Context) {
	s.work.Lock()
	defer s.work.Unlock()
	s.end(ctx)
}

func (s *Service) end(ctx context.Context) {
	s.mu.Lock()
	if s.open != nil {
		s.ending = append(s.ending, s.open.Display)
		s.open = nil
	}
	s.mu.Unlock()
	s.closing(ctx)
}

func (s *Service) closing(ctx context.Context) {
	s.mu.Lock()
	left := slices.Clone(s.ending)
	s.mu.Unlock()
	for _, id := range left {
		err := s.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
			tasks, err := c.Tasks(ctx, &id)
			if err != nil {
				return err
			}
			if t, ok := deviceapi.Foreground(tasks, id); ok && t.Package != deviceapi.PackageGoogleServices {
				return nil
			}
			return c.RemoveDisplay(ctx, id)
		})
		if err != nil && deviceapi.Code(err) != "not_found" {
			s.o.Log.Warn("closing the Google sign-in", "err", err)
			continue
		}
		s.mu.Lock()
		s.ending = slices.DeleteFunc(s.ending, func(x int) bool { return x == id })
		s.mu.Unlock()
	}
}

// Event hears that the phone started again: its displays are gone and their numbers will be given to others.
func (s *Service) Event(ev deviceapi.Event) {
	if ev.Name == deviceapi.EventDeviceReady {
		s.forget()
	}
}

func (s *Service) forget() {
	s.mu.Lock()
	s.open, s.ending = nil, nil
	s.mu.Unlock()
}

// sweep drops a sign-in whose display is gone and finishes one that could not be closed.
func (s *Service) sweep(ctx context.Context) {
	s.mu.Lock()
	open, ending := s.open, len(s.ending) > 0
	s.mu.Unlock()
	if open == nil && !ending {
		return
	}
	if open != nil && s.o.Now().Unix() >= open.Until {
		s.end(ctx)
		return
	}
	if ending {
		s.closing(ctx)
	}
	if open == nil {
		return
	}
	var ds []deviceapi.Display
	err := s.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
		var err error
		ds, err = c.Displays(ctx)
		return err
	})
	if err != nil || slices.ContainsFunc(ds, func(d deviceapi.Display) bool { return d.ID == open.Display }) {
		return
	}
	s.mu.Lock()
	if s.open == open {
		s.open = nil
	}
	s.mu.Unlock()
}

// orphans closes a sign-in an earlier run of Popcan left on the phone, since nothing here knows it is private.
func (s *Service) orphans(ctx context.Context) {
	d, err := s.o.Phone.Get(ctx)
	if err != nil || !d.Connected || !d.Ready {
		return
	}
	if !slices.Contains(d.Features, deviceapi.FeatureGoogleAccounts) {
		s.started = true
		return
	}
	err = s.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
		tasks, err := c.Tasks(ctx, nil)
		if err != nil {
			return err
		}
		for _, t := range tasks {
			if t.Display == 0 || t.Package != deviceapi.PackageGoogleServices || s.Private(t.Display) {
				continue
			}
			if err := c.RemoveDisplay(ctx, t.Display); err != nil && deviceapi.Code(err) != "not_found" {
				return err
			}
		}
		return nil
	})
	s.started = err == nil
}

// Check ends what may not stay open: the time is over, or the service was switched off.
func (s *Service) Check(ctx context.Context) {
	s.work.Lock()
	defer s.work.Unlock()
	if d, err := s.o.Phone.Get(ctx); err == nil && (d.State == devices.Stopped || d.State == devices.Missing) {
		s.forget()
		return
	}
	if !s.started {
		s.orphans(ctx)
	}
	if s.Current() != nil && s.o.Allowed(ctx) != nil {
		s.end(ctx)
		return
	}
	s.sweep(ctx)
}

func (s *Service) Run(ctx context.Context, every time.Duration) {
	if every <= 0 {
		every = DefaultEvery
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		s.Check(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Close ends an open sign-in before the server stops.
func (s *Service) Close() error {
	if s.Open() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s.End(ctx)
	}
	return nil
}
