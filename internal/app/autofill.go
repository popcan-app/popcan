package app

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/autofill"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/vault"
	"github.com/popcan-app/popcan/internal/work"
)

const (
	// driveLinger is how long an agent counts as using the phone after its last call: a tap may be answered after its work ended.
	driveLinger  = 15 * time.Second
	driveTimeout = 5 * time.Second
	anyDisplay   = -1
)

var driverKinds = map[slots.Kind]string{slots.KindAgent: "agent", slots.KindMCP: "mcp", slots.KindRun: "skill", slots.KindTask: "task", slots.KindSchedule: "task"}

type drive struct {
	by      vault.StashActor
	display int
}

// drives remembers who but the owner used the phone lately, and on which display.
type drives struct {
	mu   sync.Mutex
	last map[drive]time.Time
}

func driverOf(h slots.Holder) vault.StashActor {
	kind, ok := driverKinds[h.Kind]
	if !ok {
		kind = "agent"
	}
	return vault.StashActor{Kind: kind, Name: h.Name}
}

func (d *drives) note(by vault.StashActor, display int, now time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.last == nil {
		d.last = map[drive]time.Time{}
	}
	for k, at := range d.last {
		if now.Sub(at) > driveLinger {
			delete(d.last, k)
		}
	}
	d.last[drive{by, display}] = now
}

func (d *drives) lately(now time.Time) []drive {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []drive
	for k, at := range d.last {
		if now.Sub(at) <= driveLinger {
			out = append(out, k)
		}
	}
	return out
}

// noteWork remembers the work behind a call to the phone.
func (d *drives) noteWork(ctx context.Context, display int) {
	if w, ok := work.From(ctx); ok {
		by := driverOf(w.Holder())
		if r, _ := chatref.From(ctx); r.Client != "" && by.Kind == "agent" {
			by.Kind = "mcp"
		}
		d.note(by, display, time.Now())
	}
}

// noteToken remembers a call through the API that is not from the owner's own session.
func (d *drives) noteToken(ctx context.Context, display int) {
	if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
		d.note(vault.StashActor{Kind: "mcp", Name: p.TokenID}, display, time.Now())
	}
}

// driving is who but the owner may have a hand on the app: whoever holds or lately used a display it is on. Nobody counts
// on a display the owner took over. An app that is on no known display may be on any.
func driving(s slots.Snapshot, lately []drive, on []int) []vault.StashActor {
	var out []vault.StashActor
	taken := func(display int) bool {
		return display == slots.MainDisplay && s.OwnerPinned ||
			slices.ContainsFunc(s.Leases, func(l slots.Lease) bool { return l.Display == display && l.Paused && !l.Revoked && !l.Lost })
	}
	add := func(by vault.StashActor, display int) {
		if display != anyDisplay && (taken(display) || len(on) > 0 && !slices.Contains(on, display)) {
			return
		}
		if !slices.Contains(out, by) {
			out = append(out, by)
		}
	}
	for _, l := range s.Leases {
		if h, ok := s.Driver(l.Display); ok {
			add(driverOf(h), l.Display)
		}
	}
	for _, d := range lately {
		add(d.by, d.display)
	}
	slices.SortFunc(out, func(a, b vault.StashActor) int {
		return slices.Compare([]string{a.Kind, a.Name}, []string{b.Kind, b.Name})
	})
	return out
}

func (a *App) driving(ctx context.Context, pkg string, user int) []vault.StashActor {
	s, lately := a.Slots.Snapshot(), a.drives.lately(time.Now())
	if len(s.Leases) == 0 && len(lately) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, driveTimeout)
	defer cancel()
	var on []int
	_ = a.Fleet.Do(ctx, func(c *deviceapi.Client) error {
		tasks, err := c.Tasks(ctx, nil)
		for _, t := range tasks {
			top, _, _ := strings.Cut(t.Top, "/")
			if (t.Package == pkg || top == pkg) && t.User == user {
				on = append(on, t.Display)
			}
		}
		return err
	})
	return a.signsInAlone(ctx, driving(s, lately, on))
}

// signsInAlone adds a hand nothing in Stash is open to, unless agents may use what is saved without asking.
func (a *App) signsInAlone(ctx context.Context, by []vault.StashActor) []vault.StashActor {
	if len(by) == 0 || a.agentPolicy(ctx).Decide(agentpolicy.SignIn) == agentpolicy.Go {
		return by
	}
	return append(by, vault.StashActor{Kind: "policy", Name: agentpolicy.KeySignIn})
}

// hideFilled keeps what autofill put on the phone out of whatever agents and records get.
func hideFilled(m *signin.Mask, now time.Time, sec vault.AutofillSecret) {
	m.Add(sec.Password, now.Add(signin.MaskTTL))
	m.Add(sec.OTP, now.Add(2*signin.CodeTTL))
}

// unfilledWords says what the owner can do about a login the phone did not fill in.
func unfilledWords(label, reason string) (title, body string) {
	if label == "" {
		label = "A login"
	}
	body = "The phone found no way to put it into the form. Open the login in Stash, copy what the form asks for and paste it on the phone."
	if reason == deviceapi.AutofillNoValue {
		body = "The form asks for something this login does not have, such as a user name or a one-time code. Add it to the login in Stash and pick the login again, or type it on the phone."
	}
	return label + " was not filled in", body
}

func (a *App) tellUnfilled(ctx context.Context, label, reason string) {
	title, body := unfilledWords(label, reason)
	if _, err := a.Surfaces.Inbox.Post(ctx, inbox.Message{Kind: inbox.KindInfo, Source: "system", Sender: "Stash", SenderKey: "system:stash", Title: title, Body: body}); err != nil {
		a.Log.Warn("a message about a login was not kept", "error", err)
	}
}

func (a *App) autofillAsks() autofill.Asks {
	if a.Surfaces.Asks == nil {
		return nil
	}
	return a.Surfaces.Asks
}

func (a *App) wireAutofill(ctx context.Context) {
	if a.Fleet == nil || a.Surfaces.Stash == nil {
		return
	}
	mask := a.Surfaces.Secrets
	if err := a.Surfaces.Stash.AutofillFilled(ctx, time.Now().Add(-signin.MaskTTL), func(password string, at time.Time) {
		mask.Add(password, at.Add(signin.MaskTTL))
	}); err != nil {
		a.Log.Warn("autofilled values could not be hidden again after the restart")
	}
	e := autofill.New(autofill.Options{
		Stash: a.Surfaces.Stash, Fleet: a.Fleet, Log: a.Log, Driving: a.driving, Machine: a.machines.service, Unfilled: a.tellUnfilled,
		AppName: a.appName, Profile: a.profileName, Asks: a.autofillAsks(),
		Hide: func(sec vault.AutofillSecret) { hideFilled(mask, time.Now(), sec) },
	})
	a.background(ctx, e.Run)
}
