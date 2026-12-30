package app

import (
	"context"
	"fmt"
	"time"

	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/netapply"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/skills"
)

const (
	exitWait     = 2 * time.Minute
	exitPoll     = 2 * time.Second
	declaredPoll = 5 * time.Second
)

// inForce is what the approved skills declare, read once for everything that acts on it.
type inForce struct {
	networks map[string]netapply.Wish
	denied   map[string][]string
}

func inForceOf(all map[string]declare.Declared) *inForce {
	f := &inForce{networks: map[string]netapply.Wish{}, denied: map[string][]string{}}
	for app, n := range skills.NetworkFor(all) {
		f.networks[app] = netapply.Wish{
			Offline: n.Transport == declare.Offline, Country: n.ExitCountry, Tag: n.ExitTag, Otherwise: n.WhenUnavailable,
			Private: n.Inspect != nil && !*n.Inspect,
		}
	}
	for app, m := range skills.MediaFor(all) {
		if m.Camera == declare.MediaDisabled {
			f.denied[app] = append(f.denied[app], "camera")
		}
		if m.Microphone == declare.MediaDisabled {
			f.denied[app] = append(f.denied[app], "mic")
		}
	}
	return f
}

func (a *App) declaredNetworks() map[string]netapply.Wish {
	if f := a.declared.Load(); f != nil {
		return f.networks
	}
	return nil
}

func (a *App) declaredDenied() map[string][]string {
	if f := a.declared.Load(); f != nil {
		return f.denied
	}
	return nil
}

// readDeclared has the limits of apps in place before the phone is reached. wireDeclared reads them again with the rest.
func (a *App) readDeclared(ctx context.Context) {
	all, err := skills.InForce(ctx, a.Store.Q)
	if err != nil {
		a.Log.Warn("the declarations of skills could not be read", "err", err)
		return
	}
	a.declared.Store(inForceOf(all))
}

// wireDeclared acts on the approved declarations: now, and whenever an approval changes. Nothing here writes a choice of
// the owner or deletes a value.
func (a *App) wireDeclared(ctx context.Context) {
	sk := a.Agents.Skills
	apply := func(ctx context.Context) {
		a.declaredMu.Lock()
		defer a.declaredMu.Unlock()
		all, err := sk.InForce(ctx)
		if err != nil {
			a.Log.Warn("the declarations of skills could not be read", "err", err)
			return
		}
		if a.Surfaces.Stash != nil {
			if err := a.Surfaces.Stash.SyncSlots(ctx, all); err != nil {
				a.Log.Warn("the Stash slots of skills could not be made", "err", err)
			}
		}
		if err := a.Agents.Tasks.SyncHooks(ctx, all); err != nil {
			a.Log.Warn("the hooks of skills could not be made", "err", err)
		}
		a.declared.Store(inForceOf(all))
		if a.perms != nil {
			a.perms.Kick()
		}
		if n := a.netApply.Load(); n != nil {
			n.Kick()
		}
	}
	sk.OnDeclared(apply)
	apply(ctx)
	sk.SweepStorage()
	if a.Surfaces.Own != nil {
		a.Surfaces.Own.SetSource(&backupFiles{inForce: sk.InForce, data: a.Agents.Data, storage: a.Agents.Storage, phone: a.backupPhone()})
		a.Surfaces.Own.SetWorkspace(partsWorkspace{skills: sk, data: a.Agents.Data, storage: a.Agents.Storage})
		if p := a.backupPhone(); p != nil {
			a.Surfaces.Own.SetAppMover(phoneMover{p})
		}
		if a.Surfaces.Own.FilesWaiting() > 0 {
			a.background(ctx, a.restoreAppFiles)
		}
	}
}

// networkReady holds a run back until the exit its skill declared is there. It answers why a run cannot start.
func (a *App) networkReady(ctx context.Context, ns []declare.DeclaredNetwork) string {
	n := a.netApply.Load()
	if n == nil {
		return ""
	}
	end := time.Now().Add(exitWait)
	for {
		why, wait := blockedBy(ctx, n, ns)
		if why == "" || !wait || time.Now().After(end) {
			return why
		}
		select {
		case <-ctx.Done():
			return why
		case <-time.After(exitPoll):
		}
	}
}

type choices interface {
	Choices(ctx context.Context) (map[string]routing.Choice, error)
}

func blockedBy(ctx context.Context, c choices, ns []declare.DeclaredNetwork) (why string, wait bool) {
	now, err := c.Choices(ctx)
	if err != nil {
		return "the network settings could not be read", false
	}
	for _, n := range ns {
		st := now[n.App].State
		if st != routing.ChosenBlocked && st != routing.ChosenWaiting {
			continue
		}
		where := ""
		if n.ExitCountry != "" {
			where += " in " + n.ExitCountry
		}
		if n.ExitTag != "" {
			where += " tagged " + n.ExitTag
		}
		return fmt.Sprintf("no exit%s is up, so %s has no network; connect one in Network, or choose an exit for the app", where, n.App), st == routing.ChosenWaiting
	}
	return "", false
}
