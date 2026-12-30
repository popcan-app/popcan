package skills

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/scripthost"
)

// ErrTooManyWaits: each wait keeps a place among the runs, so only a few may wait at a time.
var ErrTooManyWaits = errors.New("skills: too many runs wait for something already; use a hook in tasks.ts instead")

const (
	defaultHookWait = 2 * time.Minute
	maxHookWait     = 10 * time.Minute
	// MaxPhoneWait is how long a run may wait while it holds the phone.
	MaxPhoneWait = 3 * time.Minute
)

// Await is one wait of a run for something that happens outside it.
type Await struct {
	Filter  hooks.Filter
	Since   time.Time
	Timeout time.Duration
	// KeepPhone holds the phone while the run waits; otherwise others may use it meanwhile.
	KeepPhone bool
	// Seen says whether the run already got an event.
	Seen func(id string) bool
}

// Arrivals is how the hooks module waits; the run's work is in ctx.
type Arrivals interface {
	Await(ctx context.Context, c CommCaller, a Await) (hooks.Event, error)
}

var waits = map[string]string{"waitNotification": hooks.Notification, "waitMail": hooks.Mail, "waitSms": hooks.SMS, "waitCall": hooks.Call, "waitFile": hooks.File}

type waitFunc func(ctx context.Context, a Await) (hooks.Event, error)

// waitModule makes the waits. apps are the packages whose notifications the run may read.
func waitModule(wait waitFunc, apps appScope, since time.Time) scripthost.Module {
	var mu sync.Mutex
	got := map[string]bool{}
	m := scripthost.Module{}
	for name, kind := range waits {
		m[name] = scripthost.Func{Need: hooks.Need(kind), Call: func(ctx context.Context, a []any) (any, error) {
			var in struct {
				App   string `json:"app"`
				From  anyOf  `json:"from"`
				Words anyOf  `json:"words"`
				Kind  string `json:"kind"`
				Type  string `json:"type"`
			}
			var opts struct {
				TimeoutMs *int `json:"timeoutMs"`
				KeepPhone bool `json:"keepPhone"`
			}
			if len(a) == 0 || a[0] == nil || optObject(a, 0, &in) != nil || optObject(a, 1, &opts) != nil {
				return nil, errArgs
			}
			f, err := hooks.Filter{On: kind, App: in.App, From: in.From, Words: in.Words, Kind: in.Kind, Type: in.Type}.Valid()
			if err != nil {
				return nil, fmt.Errorf("%w: hooks.%s: %w", scripthost.ErrScript, name, err)
			}
			if pkg, _, _ := strings.Cut(f.App, "@"); kind == hooks.Notification && !apps.any && !slices.Contains(apps.apps, pkg) {
				return nil, fmt.Errorf("%w: hooks.%s reads notifications of the skill's own apps only (meta.app and meta.apps)", scripthost.ErrCapability, name)
			}
			most := maxHookWait
			if opts.KeepPhone {
				most = MaxPhoneWait
			}
			timeout := defaultHookWait
			if opts.TimeoutMs != nil {
				timeout = time.Duration(*opts.TimeoutMs) * time.Millisecond
			}
			if timeout < 0 || timeout > most {
				return nil, fmt.Errorf("%w: hooks.%s waits for at most %d ms, and for %d ms with keepPhone", scripthost.ErrScript, name, maxHookWait.Milliseconds(), MaxPhoneWait.Milliseconds())
			}
			if wait == nil {
				return nil, commErr(ErrCommUnavailable)
			}
			e, err := wait(ctx, Await{Filter: f, Since: since, Timeout: timeout, KeepPhone: opts.KeepPhone, Seen: func(id string) bool {
				mu.Lock()
				defer mu.Unlock()
				return got[kind+":"+id]
			}})
			switch {
			case errors.Is(err, hooks.ErrTimeout):
				return nil, fmt.Errorf("%w: hooks.%s: nothing like that arrived in time", scripthost.ErrScript, name)
			case errors.Is(err, ErrTooManyWaits):
				return nil, fmt.Errorf("%w: %s", scripthost.ErrScript, errtext.Of(ErrTooManyWaits))
			case err != nil:
				return nil, commErr(err)
			}
			mu.Lock()
			got[kind+":"+e.ID] = true
			mu.Unlock()
			return e, nil
		}}
	}
	return m
}

// anyOf is one text or a list of them.
type anyOf []string

func (v *anyOf) UnmarshalJSON(b []byte) error {
	var one string
	if json.Unmarshal(b, &one) == nil {
		*v = nil
		if one != "" {
			*v = anyOf{one}
		}
		return nil
	}
	return json.Unmarshal(b, (*[]string)(v))
}

func (s *Service) hooksModule(slug string, apps []string, since time.Time) scripthost.Module {
	m := hookDefines()
	var wait waitFunc
	if s.deps.Arrivals != nil {
		wait = func(ctx context.Context, a Await) (hooks.Event, error) {
			c := commCaller(ctx, slug)
			if c.Outside && a.Filter.On != hooks.Call {
				return hooks.Event{}, ErrCommDenied
			}
			return s.deps.Arrivals.Await(ctx, c, a)
		}
	}
	maps.Copy(m, waitModule(wait, appScope{apps: apps}, since))
	return m
}

// testHooksModule answers waits from fixtures/hooks.json, a list of events; each is given once.
func testHooksModule(files scripthost.Files) scripthost.Module {
	var all []hooks.Event
	if raw, ok := files["fixtures/hooks.json"]; ok && json.Unmarshal([]byte(raw), &all) == nil {
		for i := range all {
			if all[i].ID == "" {
				all[i].ID = fmt.Sprintf("fixture-%d", i+1)
			}
			if all[i].At == 0 {
				all[i].At = fixedTestClock().UnixMilli()
			}
			all[i] = all[i].Clean("")
		}
	}
	m := hookDefines()
	maps.Copy(m, waitModule(func(_ context.Context, a Await) (hooks.Event, error) {
		for _, e := range all {
			if a.Filter.Match(e) && !a.Seen(e.ID) {
				return e, nil
			}
		}
		return hooks.Event{}, hooks.ErrTimeout
	}, appScope{any: true}, time.Time{}))
	return m
}

// mayGetEvent looks again at the right to read what started a run: the skill or a setting may have changed while it was queued.
func (s *Service) mayGetEvent(ctx context.Context, g Grant, event string, params json.RawMessage) error {
	kind, id, ok := strings.Cut(event, ":")
	if !ok {
		return nil
	}
	if need := hooks.Need(kind); !slices.Contains(g.Needs, need) {
		return fmt.Errorf("%w: what started it needs %s", ErrDenied, need)
	}
	var p struct {
		Event struct {
			App string `json:"app"`
		} `json:"event"`
	}
	_ = json.Unmarshal(params, &p)
	if s.deps.Readable != nil && !s.deps.Readable(ctx, kind, id, p.Event.App) {
		return ErrCommDenied
	}
	return nil
}
