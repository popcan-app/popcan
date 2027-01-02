package app

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/work"
)

const (
	// startWait is longer than the phone takes to say that an app which ended at once stays away.
	startWait = 6 * time.Second
	maxStarts = 1000
)

// appStarts knows which app each work started last, so that an end after the answer of the start is told with the next step.
type appStarts struct {
	mu   sync.Mutex
	last map[string]appStart
}

type appStart struct {
	app string
	err error
}

func (s *appStarts) began(ctx context.Context, app string) {
	w, ok := work.From(ctx)
	if s == nil || !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last == nil || len(s.last) >= maxStarts {
		s.last = map[string]appStart{}
	}
	s.last[w.ID] = appStart{app: app}
}

func (s *appStarts) forget(ctx context.Context) {
	if w, ok := work.From(ctx); s != nil && ok {
		s.mu.Lock()
		delete(s.last, w.ID)
		s.mu.Unlock()
	}
}

func (s *appStarts) closed(c deviceapi.AppEnded) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, x := range s.last {
		if x.app == c.Target() {
			s.last[id] = appStart{app: x.app, err: closedError(c)}
		}
	}
}

// ended is the end of the app the work of ctx started last, told once.
func (s *appStarts) ended(ctx context.Context) error {
	w, ok := work.From(ctx)
	if s == nil || !ok {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.last[w.ID].err
	if err != nil {
		delete(s.last, w.ID)
	}
	return err
}

func closedError(c deviceapi.AppEnded) error {
	verb, why := "was closed", c.Kind
	switch c.Kind {
	case deviceapi.ClosedCrash, deviceapi.ClosedMissing, deviceapi.ClosedQuit:
		verb = "closed itself"
	}
	if c.Error != "" {
		why += ", " + c.Error
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s (%s).", c.Target(), verb, why)
	if c.Cleared {
		b.WriteString(" Popcan took its empty window away.")
	}
	b.WriteString(" Do not start it again and again, and do not look for a way around a check of the app. Tell the owner.")
	return fmt.Errorf("%w: %s", agenttools.ErrAppClosed, b.String())
}

// startApp makes the call that starts an app and waits until the phone says how the start went. Without an answer, or on
// a phone that gives none, the start counts as good.
func (d agentDevices) startApp(ctx context.Context, pkg string, user int, call func(*deviceapi.Client) error) error {
	d.starts.forget(ctx)
	if pkg == "" || pkg == agenttools.Browser && user == 0 || pkg == deviceShell {
		return d.do(ctx, call)
	}
	app := deviceapi.FormatAppTarget(pkg, user)
	said, stop, err := d.m.Subscribe(ctx)
	if err != nil {
		return d.do(ctx, call)
	}
	defer stop()
	tells := false
	if err := d.do(ctx, func(c *deviceapi.Client) error {
		tells = c.Hello().Has(deviceapi.FeatureAppEnded)
		return call(c)
	}); err != nil || !tells {
		return err
	}
	over := time.NewTimer(startWait)
	defer over.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-over.C:
			d.starts.began(ctx, app)
			return nil
		case ev, ok := <-said:
			if !ok {
				return nil
			}
			switch ev.Name {
			case deviceapi.EventAppStarted:
				if s, err := deviceapi.DecodeAppStarted(ev.Data); err == nil && s.Target() == app {
					d.starts.began(ctx, app)
					return nil
				}
			case deviceapi.EventAppEnded:
				if c, err := deviceapi.DecodeAppEnded(ev.Data); err == nil && c.Target() == app {
					return closedError(c)
				}
			}
		}
	}
}
