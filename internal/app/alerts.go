package app

import (
	"context"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/shell"
)

const (
	alertFor     = 2 * time.Minute
	maxAlerts    = 10
	maxAlertKeys = 200
	importantAt  = 4
)

// AlertKind says whether a notification is a call, an alarm or important enough to flash the panel, or nothing.
func AlertKind(n deviceapi.Notification) string {
	switch {
	case n.Category == "call":
		return "call"
	case n.Category == "alarm":
		return "alarm"
	case n.FullScreen, n.Importance >= importantAt:
		return "important"
	}
	return ""
}

// alerts keeps what flashed the panel lately: each notification once until it is removed.
type alerts struct {
	mu   sync.Mutex
	now  func() time.Time
	seen map[string]time.Time
	list []shell.Alert
	next int
}

func newAlerts(now func() time.Time) *alerts {
	return &alerts{now: now, seen: map[string]time.Time{}}
}

func short(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func (a *alerts) notice(n deviceapi.Notification) {
	kind := AlertKind(n)
	if kind == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.seen[n.Key]; ok {
		return
	}
	now := a.now()
	if len(a.seen) >= maxAlertKeys {
		oldest, at := "", now
		for k, t := range a.seen {
			if t.Before(at) {
				oldest, at = k, t
			}
		}
		delete(a.seen, oldest)
	}
	a.seen[n.Key] = now
	a.next++
	app := n.AppLabel
	if app == "" {
		app = n.Package
	}
	a.list = append(a.list, shell.Alert{ID: strconv.Itoa(a.next), Kind: kind, App: short(app, 80), Title: short(n.Title, 160), At: now.UnixMilli()})
	if len(a.list) > maxAlerts {
		a.list = a.list[len(a.list)-maxAlerts:]
	}
}

func (a *alerts) removed(key string) {
	a.mu.Lock()
	delete(a.seen, key)
	a.mu.Unlock()
}

func (a *alerts) recent() []shell.Alert {
	a.mu.Lock()
	defer a.mu.Unlock()
	since := a.now().Add(-alertFor).UnixMilli()
	var out []shell.Alert
	for _, x := range a.list {
		if x.At >= since {
			out = append(out, x)
		}
	}
	return out
}

// wireAlerts shows the phone's calls, alarms and important notifications in the owner's panel while
// a11y.visualAlerts is on.
func (a *App) wireAlerts() {
	a.alerts = newAlerts(time.Now)
	a.Shell.Add(shell.SourceFunc(func(ctx context.Context, s *shell.Status) {
		if p, ok := api.PrincipalFrom(ctx); !ok || p.Kind != "owner" || !a.Settings.Bool(ctx, "a11y.visualAlerts") {
			return
		}
		s.Alerts = a.alerts.recent()
	}))
}
