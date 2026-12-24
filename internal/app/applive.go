package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/deviceerr"
	"github.com/popcan-app/popcan/internal/applive"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/work"
)

var errAgentData = errors.New("the owner does not let agents read app data")

// liveData reaches apps' databases through the device API inside the caller's lease on
// the app, and only for apps agents may use.
type liveData struct{ dev agentDevices }

func (l liveData) gate(ctx context.Context, pkg string, user int) error {
	target := deviceapi.FormatAppTarget(pkg, user)
	if err := l.dev.may(ctx, target); err != nil {
		return err
	}
	return l.dev.leaseAgain(ctx, l.dev.anyDisplay(ctx), "appdata", []string{target}, nil, func() error { return l.dev.may(ctx, target) })
}

func (l liveData) Databases(ctx context.Context, pkg string, user int) ([]deviceapi.AppDatabase, error) {
	if err := l.gate(ctx, pkg, user); err != nil {
		return nil, err
	}
	var out []deviceapi.AppDatabase
	err := l.dev.phone().Do(ctx, func(c *deviceapi.Client) error {
		var err error
		out, err = c.AppDatabasesUser(ctx, pkg, user)
		return err
	})
	return out, err
}

func (l liveData) Query(ctx context.Context, q deviceapi.AppQuery) (deviceapi.AppQueryResult, error) {
	if err := l.gate(ctx, q.Package, q.User); err != nil {
		return deviceapi.AppQueryResult{}, err
	}
	var out deviceapi.AppQueryResult
	err := l.dev.phone().Do(ctx, func(c *deviceapi.Client) error {
		var err error
		out, err = c.AppQuery(ctx, q)
		return err
	})
	return out, err
}

const maxSummarized = 1024

// appData is agenttools.AppData over the live reads. For agents (mask) credential columns
// are masked, the owner's privacy.agentData switch applies and the first query of a work
// on an app carries the app's summary; skill code reads unmasked.
type appData struct {
	live    *applive.Service
	mask    bool
	secrets *signin.Mask
	allowed func(ctx context.Context) bool
	now     func() time.Time

	mu   sync.Mutex
	seen map[string]time.Time
}

func newAppData(live *applive.Service, mask bool, allowed func(context.Context) bool) *appData {
	return &appData{live: live, mask: mask, allowed: allowed, now: time.Now, seen: map[string]time.Time{}}
}

func (a *appData) check(ctx context.Context) error {
	if a.mask && a.allowed != nil && !a.allowed(ctx) {
		return errors.Join(agenttools.ErrDenied, errAgentData)
	}
	return nil
}

func liveErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, applive.ErrInvalid), errors.Is(err, applive.ErrStatement), errors.Is(err, applive.ErrCredential),
		errors.Is(err, applive.ErrRefused), errors.Is(err, applive.ErrMark), errors.Is(err, applive.ErrSchema):
		return errors.Join(agenttools.ErrInvalid, err)
	case errors.Is(err, applive.ErrNotFound):
		return errors.Join(agenttools.ErrNotFound, err)
	case errors.Is(err, applive.ErrTimeout):
		return errors.Join(agenttools.ErrTooLarge, err)
	}
	return deviceerr.Map(err)
}

func (a *appData) firstTouch(ctx context.Context, pkg string, profile int) bool {
	w, ok := work.From(ctx)
	if !ok {
		return false
	}
	key := w.ID + "\x00" + deviceapi.FormatAppTarget(pkg, profile)
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.seen[key]; ok {
		return false
	}
	if len(a.seen) >= maxSummarized {
		oldest := ""
		for k, t := range a.seen {
			if oldest == "" || t.Before(a.seen[oldest]) {
				oldest = k
			}
		}
		delete(a.seen, oldest)
	}
	a.seen[key] = a.now()
	return true
}

func (a *appData) Query(ctx context.Context, pkg string, profile int, db, sql string, args []any, limit int) (agenttools.AppRows, error) {
	if err := a.check(ctx); err != nil {
		return agenttools.AppRows{}, err
	}
	rows, err := a.live.Query(ctx, pkg, profile, db, sql, args, limit, a.mask)
	if err != nil {
		return agenttools.AppRows{}, liveErr(err)
	}
	if a.mask && a.firstTouch(ctx, pkg, profile) {
		rows.Summary, _ = a.live.Summary(ctx, pkg, profile)
	}
	return signin.Value(a.secrets, rows), nil
}

func (a *appData) Summary(ctx context.Context, pkg string, profile int) (string, error) {
	if err := a.check(ctx); err != nil {
		return "", err
	}
	if a.mask {
		a.firstTouch(ctx, pkg, profile)
	}
	s, err := a.live.Summary(ctx, pkg, profile)
	return a.secrets.Text(s), liveErr(err)
}

func (a *appData) Grep(ctx context.Context, pkg string, profile int, value, db string) ([]agenttools.AppHit, error) {
	if err := a.check(ctx); err != nil {
		return nil, err
	}
	hits, err := a.live.Grep(ctx, pkg, profile, value, db)
	return signin.Value(a.secrets, hits), liveErr(err)
}

func (a *appData) Diff(ctx context.Context, pkg string, profile int, since string) (agenttools.AppDiff, error) {
	if err := a.check(ctx); err != nil {
		return agenttools.AppDiff{}, err
	}
	d, err := a.live.Diff(ctx, pkg, profile, since)
	return signin.Value(a.secrets, d), liveErr(err)
}
