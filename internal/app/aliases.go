package app

import (
	"cmp"
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/aliases"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/secrets/stash"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/work"
)

func (a *App) wireAliases() {
	a.aliases = aliases.New(aliases.Deps{Q: a.Store.Q, Secrets: stash.New(a.Surfaces.Stash), Now: time.Now, Log: a.Log})
	aliases.Register(a.API, a.aliases, a.recentOwner)
}

// addressCaller is a skill as mail_address knows callers. A run made for a client gets what that client would.
func (s skillCodes) addressCaller(ctx context.Context) (toolbox.Caller, error) {
	run, ok := runs.From(ctx)
	if !ok {
		return toolbox.Caller{}, skills.ErrCommUnavailable
	}
	c := toolbox.Caller{Kind: skillKind, ID: run.Skill, Label: "Skill " + run.Skill}
	if run.Draft {
		c.Draft = run.ID
	}
	r, err := s.a.Agents.Runs.Get(ctx, run.ID)
	if err != nil || r.CallerKind == "token" || agent.ForClient(r.CallerKind, r.CallerID) || r.CallerKind == "task" && r.CallerID != r.TaskID {
		c.Client = cmp.Or(r.CallerID, "unknown")
		by, byErr := s.a.runCaller(ctx, r)
		c.Can = func(scope string) bool {
			return err == nil && byErr == nil && scope == "mail.write" && by.Allow != nil && by.Allow("mail.send")
		}
	}
	return c, nil
}

func (s skillCodes) Address(ctx context.Context, by skills.CommCaller, site string) (skills.SiteAddress, error) {
	w, ok := work.From(ctx)
	if !ok || s.a.Surfaces.Stash == nil {
		return skills.SiteAddress{}, skills.ErrCommUnavailable
	}
	c, err := s.addressCaller(ctx)
	if err != nil {
		return skills.SiteAddress{}, err
	}
	got, err := mailTools{a: s.a, profile: by.Profile}.Address(ctx, c, w, site, "")
	switch {
	case err != nil:
		return skills.SiteAddress{}, scriptErr(toolbox.Message(err))
	case len(got.Choose) > 0:
		return skills.SiteAddress{}, scriptErr("the owner has several logins at " + got.Site + " and has to say which address to use")
	case got.Address == "":
		return skills.SiteAddress{}, scriptErr(got.Next)
	}
	return skills.SiteAddress{Address: got.Address, Site: got.Site, New: got.Source == toolbox.AddressNew}, nil
}
