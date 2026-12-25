package app

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/vault"
)

const servicesTick = 10 * time.Minute

func (a *App) syncServices(ctx context.Context) {
	if err := a.Agents.Services.Sync(ctx); err != nil && ctx.Err() == nil {
		a.Log.Warn("services made from code are not all up to date", "err", err)
	}
}

// keepServices waits until the skills are read, then looks for daily checks that are due.
func (a *App) keepServices(ctx context.Context) {
	if a.skillsRead != nil {
		select {
		case <-ctx.Done():
			return
		case <-a.skillsRead:
		}
	}
	a.syncServices(ctx)
	t := time.NewTicker(servicesTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if a.Upkeep != nil && a.Upkeep.Holding() {
				continue
			}
			if err := a.Agents.Services.CheckDue(ctx); err != nil && ctx.Err() == nil {
				a.Log.Warn("the daily check of services failed", "err", err)
			}
			if err := a.Agents.Services.WarnDue(ctx); err != nil && ctx.Err() == nil {
				a.Log.Warn("keys of services that end soon could not be named", "err", err)
			}
		}
	}
}

func (a *App) skillKey(ctx context.Context, slug string, sl declare.DeclaredSlot, profile int) (skills.OpenedKey, error) {
	at := profile
	if !sl.PerProfile {
		at = 0
	}
	made, err := a.Surfaces.Stash.EnsureSlot(ctx, sl, at, slug)
	if err != nil {
		return skills.OpenedKey{}, scriptErr("Stash did not answer for the slot " + sl.Key)
	}
	from := signin.Slot{Key: made.Key, Profile: made.Profile}
	entry, level, err := a.Surfaces.SignIn.KeyAccess(ctx, from, profile)
	switch {
	case errors.Is(err, signin.ErrNoKey):
		return skills.OpenedKey{}, skills.ErrNoKeyValue
	case err != nil:
		return skills.OpenedKey{}, scriptErr("Stash did not answer for the slot " + sl.Key)
	case level == agentpolicy.Refuse:
		return skills.OpenedKey{}, scriptErr("the owner does not let skills use what is in the slot " + strconv.Quote(sl.Title))
	case level == agentpolicy.AskOwner:
		if err := a.mayKey(ctx, slug, made, entry); err != nil {
			return skills.OpenedKey{}, err
		}
	}
	v, err := a.Surfaces.SignIn.Key(ctx, from, profile, sl.Fields[0])
	switch {
	case errors.Is(err, signin.ErrNoKey):
		return skills.OpenedKey{}, skills.ErrNoKeyValue
	case err != nil:
		return skills.OpenedKey{}, scriptErr("Stash did not answer for the slot " + sl.Key)
	}
	return skills.OpenedKey{Value: v, Hide: a.Surfaces.Secrets.Text}, nil
}

// mayKey asks the owner before a run uses a key. A key that is open to skills waits only for the answer about signing in,
// and then the owner may allow it always for this skill.
func (a *App) mayKey(ctx context.Context, slug string, sl vault.StashSlot, entry vault.BoundLogin) error {
	run, ok := runs.From(ctx)
	if !ok || a.Surfaces.Asks == nil {
		return skills.ErrCommUnavailable
	}
	caller := skillAsks{a}.caller(ctx, skills.AskCaller{Skill: slug, Run: run.ID, After: run.After, Draft: run.Draft})
	caller.OnlyOwner = caller.OnlyOwner || entry.Access != vault.AccessAll
	at := sl.Key + ":" + strconv.Itoa(sl.Profile) + ":" + entry.ID
	t, err := a.Surfaces.Asks.Request(ctx, caller, asks.Request{
		Kind: asks.KindConfirm, Key: "key " + at, Title: "Skill " + slug + " wants to use " + strconv.Quote(entry.Name) + " from Stash", Body: "It fills the slot " + strconv.Quote(sl.Title) + ". Your answer covers this run.",
		Acts: []asks.Act{asks.SignIn}, Grant: keyGrants(slug) + at,
	})
	if err != nil {
		return scriptErr(toolbox.Message(err))
	}
	_, err = askAnswer(t, run.Draft)
	return err
}

func keyGrants(skill string) string { return "key:" + skill + ":" }
