package apps

import (
	"cmp"
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/apphistory"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

// AppClosed is the last start of an app, when the app ended right after it. Nobody knows more than what Android says,
// so a refusal of the phone is no kind of its own.
type AppClosed struct {
	Kind    string `json:"kind" enum:"crash,missing,memory,silent,quit,ended"`
	Error   string `json:"error,omitempty" doc:"The class of the exception, without its message"`
	Own     bool   `json:"own,omitempty" doc:"The exception is the app's own, neither Android's nor a common library's"`
	Display int    `json:"display"`
	At      int64  `json:"at"`
	version int64
}

const (
	maxClosed = 1000
	// staysAfter is longer than a dead window is in front before the phone takes it away.
	staysAfter = 20 * time.Second
)

// Closed remembers that an app ended right after its start, until it starts well, changes or the phone starts anew.
func (s *Service) Closed(ctx context.Context, a deviceapi.AppEnded) {
	app := a.Target()
	f, err := s.o.Queries.AppFaceGet(ctx, a.Package)
	if err != nil {
		f.VersionCode = 0
	}
	s.mu.Lock()
	if len(s.closed) >= maxClosed {
		clear(s.closed)
	}
	s.closed[app] = AppClosed{Kind: a.Kind, Error: a.Error, Own: a.Own, Display: a.Display, At: s.o.Now().Unix(), version: f.VersionCode}
	s.mu.Unlock()
	_ = s.o.History.Record(ctx, app, apphistory.Closed, apphistory.Who{Kind: apphistory.KindPopcan}, a.Kind)
	s.Changed()
}

// Forget drops what Closed remembers of an app, or of every app without one.
func (s *Service) Forget(app string) {
	s.mu.Lock()
	n := len(s.closed)
	if app == "" {
		clear(s.closed)
	} else {
		delete(s.closed, app)
	}
	gone := len(s.closed) < n
	s.mu.Unlock()
	if gone {
		s.Changed()
	}
}

// stays forgets the end of an app that is in front again: the phone tells nothing of a start from a notification or a link.
func (s *Service) stays(app string) {
	s.mu.Lock()
	c, ok := s.closed[app]
	s.mu.Unlock()
	if ok && s.o.Now().Sub(time.Unix(c.At, 0)) >= staysAfter {
		s.Forget(app)
	}
}

// closedOf is nil for another version and for an app installed again since, at updated in milliseconds.
func (s *Service) closedOf(app string, version, updated int64) *AppClosed {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.closed[app]
	if !ok || cmp.Or(c.version, version) != version || updated/1000 > c.At {
		return nil
	}
	return &c
}
