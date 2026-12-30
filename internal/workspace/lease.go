package workspace

import (
	"errors"
	"fmt"
	"maps"
	"sync"
	"time"
)

const (
	// LeaseIdle is how long an authoring lease outlives its holder's last call.
	LeaseIdle = 15 * time.Minute
	// LeaseUnused is how long reading alone keeps it after the last change, so a client that polls
	// cannot hold a module forever.
	LeaseUnused = time.Hour
)

var ErrEditing = errors.New("workspace: the module is being edited")

// Editor is who edits a module. Background editors (repairs, scheduled prompts) give way to live ones.
type Editor struct {
	Actor      string
	Label      string
	Background bool
}

type Lease struct {
	Editor
	Since time.Time
	Until time.Time
	// Changed is when the holder last took the module to change it.
	Changed time.Time
}

// EditingError names who holds the module an editor asked for.
type EditingError struct {
	Slug string
	Lease
}

func (e *EditingError) Error() string {
	who := e.Label
	if who == "" {
		who = e.Actor
	}
	return fmt.Sprintf("workspace: %s is being edited by %s until %s; work on another module, try again later, or ask the owner to take it over", e.Slug, who, e.Until.UTC().Format("15:04 MST"))
}

func (e *EditingError) Unwrap() error { return ErrEditing }

// Leases keeps who edits which module. It lives in memory only, so a restart frees every module.
type Leases struct {
	mu      sync.Mutex
	now     func() time.Time
	m       map[string]Lease
	onYield []func(slug string)
}

func NewLeases(now func() time.Time) *Leases { return &Leases{now: now, m: map[string]Lease{}} }

// OnYield is called, outside the lock, when a background editor loses a module to a live one.
func (l *Leases) OnYield(f func(slug string)) {
	l.mu.Lock()
	l.onYield = append(l.onYield, f)
	l.mu.Unlock()
}

// Clear frees every module.
func (l *Leases) Clear() {
	l.mu.Lock()
	defer l.mu.Unlock()
	clear(l.m)
}

func (l *Leases) get(slug string) (Lease, bool) {
	cur, ok := l.m[slug]
	if ok && !l.now().Before(cur.Until) {
		delete(l.m, slug)
		return Lease{}, false
	}
	return cur, ok
}

// Take gives e the module, or renews it, unless another live editor holds it. force takes it anyway.
func (l *Leases) Take(slug string, e Editor, force bool) error {
	l.mu.Lock()
	now := l.now()
	maps.DeleteFunc(l.m, func(_ string, old Lease) bool { return !now.Before(old.Until) })
	cur, held := l.get(slug)
	same := held && cur.Actor == e.Actor
	yields := held && cur.Background && !e.Background
	if held && !force && !yields && (!same || e.Background && !cur.Background) {
		l.mu.Unlock()
		return &EditingError{Slug: slug, Lease: cur}
	}
	next := Lease{Editor: e, Since: now, Until: now.Add(LeaseIdle), Changed: now}
	if same && !yields {
		next.Since = cur.Since
	}
	l.m[slug] = next
	hooks := l.onYield
	l.mu.Unlock()
	if held && cur.Background && (yields || force) {
		for _, f := range hooks {
			f(slug)
		}
	}
	return nil
}

// Touch renews the modules actor holds among slugs; with none named, all of them. It goes no further
// than LeaseUnused after the last change.
func (l *Leases) Touch(actor string, slugs ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(slugs) == 0 {
		for s := range l.m {
			slugs = append(slugs, s)
		}
	}
	for _, s := range slugs {
		if cur, ok := l.get(s); ok && cur.Actor == actor {
			until, last := l.now().Add(LeaseIdle), cur.Changed.Add(LeaseUnused)
			if until.After(last) {
				until = last
			}
			if until.After(cur.Until) {
				cur.Until = until
				l.m[s] = cur
			}
		}
	}
}

// End frees the module if actor holds it; an empty actor frees it whoever does.
func (l *Leases) End(slug, actor string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cur, ok := l.get(slug)
	if !ok || actor != "" && cur.Actor != actor {
		return false
	}
	delete(l.m, slug)
	return true
}

// EndBackground is End for a background editor: a live one that took the module over keeps it.
func (l *Leases) EndBackground(slug, actor string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if cur, ok := l.get(slug); ok && cur.Actor == actor && cur.Background {
		delete(l.m, slug)
	}
}

func (l *Leases) Of(slug string) (Lease, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.get(slug)
}
