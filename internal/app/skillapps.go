package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/skills"
)

const (
	answerResume = "Resume"
	answerDelete = "Delete integration"
	heldAsker    = "skills-held"
)

// wireSkillApps ties skills to the apps installed on the devices (DECISIONS 129): the presence
// reconciler, what a paused skill hides, the owner's notices and what Delete integration removes.
func (a *App) wireSkillApps(ctx context.Context) {
	ag := &a.Agents
	sk := ag.Skills
	p := &presence{a: a, q: a.Store.Q, sk: sk, now: time.Now}
	sk.SetRelist(p.refresh)
	paused := func(ctx context.Context, slug string) bool { return sk.PausedRef(ctx, slug+"#") }
	ag.Widgets.SetPaused(paused)
	if w := a.Surfaces.Wallet; w != nil {
		w.SetPaused(func(ctx context.Context, owner, pkg string) bool {
			if slug, ok := strings.CutPrefix(owner, "skill:"); ok {
				return paused(ctx, slug)
			}
			return sk.InstalledNowhere(ctx, pkg)
		})
	}
	if in := a.Surfaces.Inbox; in != nil {
		sk.OnState(func(ctx context.Context, c skills.StateChange) { a.skillStateNotice(ctx, c) })
		in.OnResolved(heldAsker, inbox.CallbackFunc(func(ctx context.Context, r inbox.Resolution) error { return resolveHeldCard(ctx, sk, r) }))
	}
	sk.OnDelete(skills.DeleteHook{
		Count: func(ctx context.Context, slug string, f *skills.Footprint) error {
			list, err := ag.Tasks.OfSkill(ctx, slug)
			if err != nil {
				return err
			}
			for _, t := range list {
				f.Tasks = append(f.Tasks, t.Name)
			}
			return nil
		},
		Delete: ag.Tasks.DeleteSkill,
	})
	if w := a.Surfaces.Wallet; w != nil {
		sk.OnDelete(skills.DeleteHook{
			Count: func(ctx context.Context, slug string, f *skills.Footprint) error {
				var err error
				f.WalletItems, f.SealedCodes, err = w.OwnerCount(ctx, "skill:"+slug)
				return err
			},
			Delete: func(ctx context.Context, slug string) error { return w.DeleteOwner(ctx, "skill:"+slug) },
		})
	}
	sk.OnDelete(skills.DeleteHook{
		Count: func(ctx context.Context, slug string, f *skills.Footprint) error {
			list, err := ag.Widgets.List(ctx, "skill:"+slug)
			if err != nil {
				return err
			}
			for _, w := range list {
				f.Widgets = append(f.Widgets, w.Title)
			}
			return nil
		},
		Delete: func(ctx context.Context, slug string) error {
			list, err := ag.Widgets.List(ctx, "skill:"+slug)
			if err != nil {
				return err
			}
			for _, w := range list {
				if err := ag.Widgets.Remove(ctx, "", w.ID); err != nil {
					return err
				}
			}
			return nil
		},
	})
	if ag.Assets != nil {
		sk.OnDelete(skills.DeleteHook{
			Count: func(ctx context.Context, slug string, f *skills.Footprint) error {
				var err error
				f.Assets, _, err = ag.Assets.OwnerAssets(ctx, "skill:"+slug)
				return err
			},
			Delete: func(ctx context.Context, slug string) error { return ag.Assets.DeleteOwner(ctx, "skill:"+slug) },
		})
	}
	sk.OnDelete(skills.DeleteHook{
		Count: func(_ context.Context, slug string, f *skills.Footprint) error {
			files, err := ag.Data.Files(agentdata.Owner{Kind: "skill", ID: slug})
			if err != nil {
				return err
			}
			for _, x := range files {
				f.Data = append(f.Data, skills.FootprintFile{Name: x.Name, Bytes: x.Size})
			}
			return nil
		},
		Delete: func(ctx context.Context, slug string) error {
			return ag.Data.DeleteOwner(ctx, agentdata.Owner{Kind: "skill", ID: slug})
		},
	})
	sk.OnDelete(skills.DeleteHook{
		Count: func(_ context.Context, slug string, f *skills.Footprint) error {
			files, err := ag.Storage.Files(slug)
			if err != nil {
				return err
			}
			for _, x := range files {
				f.Storage++
				f.StorageBytes += x.Bytes
			}
			return nil
		},
		Delete: func(_ context.Context, slug string) error { return ag.Storage.Delete(slug) },
	})
	a.presence.Store(p)
	p.reconcile(ctx)
}

// resolveHeldCard runs the owner's answer to a pause or hold card. A card answered after the
// skill became active again deletes nothing: the integration runs, and its card is stale.
func resolveHeldCard(ctx context.Context, sk *skills.Service, r inbox.Resolution) error {
	if r.Decision != inbox.Answered {
		return nil
	}
	switch r.Answer {
	case answerResume:
		_, err := sk.Resume(ctx, r.Ref)
		return err
	case answerDelete:
		if !sk.PausedRef(ctx, r.Ref+"#") {
			return nil
		}
		return sk.Delete(ctx, r.Ref, "Owner")
	}
	return nil
}

func (a *App) skillStateNotice(ctx context.Context, c skills.StateChange) {
	if !c.Seen {
		return
	}
	in := a.Surfaces.Inbox
	f, _ := a.Agents.Skills.Footprint(ctx, c.Slug)
	switch c.To {
	case skills.StatePaused:
		_, _ = in.Ask(ctx, inbox.QuestionRequest{
			Asker: heldAsker, Ref: c.Slug, Sender: "Skills", SenderKey: "skills:" + c.Slug, Skill: c.Slug,
			Title:   fmt.Sprintf("%s paused: %s was removed from the phone", c.Slug, c.App),
			Body:    "Kept: " + kept(f) + ". Its functions, tasks and Wallet items wait until the app is installed again.",
			Options: []string{answerDelete, answerKeep}, TTL: 30 * 24 * time.Hour,
		})
	case skills.StateHeld:
		_, _ = in.Ask(ctx, inbox.QuestionRequest{
			Asker: heldAsker, Ref: c.Slug, Sender: "Skills", SenderKey: "skills:" + c.Slug, Skill: c.Slug,
			Title:   fmt.Sprintf("%s was installed again with a different signing key. Resume %s?", c.App, c.Slug),
			Body:    "It may be another app under the same name. Until you resume it, the skill does not run, so it cannot type stored sign-ins into that app or read its data.",
			Options: []string{answerResume, answerDelete}, TTL: 30 * 24 * time.Hour,
		})
	case skills.StateActive:
		_, _ = in.Post(ctx, inbox.Message{
			Kind: inbox.KindInfo, Source: "agent", Sender: "Skills", SenderKey: "skills:" + c.Slug,
			Title: fmt.Sprintf("%s resumed: %s is installed again", c.Slug, c.App), Body: "Its tasks run at their next time and its Wallet items are back.",
		})
	}
}

func kept(f skills.Footprint) string {
	var parts []string
	plural := func(n int, one, many string) {
		switch {
		case n == 1:
			parts = append(parts, "1 "+one)
		case n > 1:
			parts = append(parts, fmt.Sprintf("%d %s", n, many))
		}
	}
	plural(len(f.Tasks), "task", "tasks")
	plural(f.WalletItems, "Wallet item", "Wallet items")
	plural(len(f.Widgets), "widget", "widgets")
	if len(f.Data) > 0 {
		parts = append(parts, "data")
	}
	plural(f.Storage, "stored file", "stored files")
	if len(parts) == 0 {
		return "the code"
	}
	return strings.Join(parts, ", ")
}

// layoutSkills brings a repository from before the workspace to its folders. What it cannot do now
// the next write or start does.
func layoutSkills(ctx context.Context, a *App, repo *skills.Repo) {
	apps := map[string]string{}
	rows, err := a.Store.Q.ListSkillApps(ctx)
	if err == nil {
		for _, r := range rows {
			apps[r.Slug] = r.Package
		}
		err = repo.Layout(apps)
	}
	if err != nil {
		a.Log.Error("skills: the workspace's folders are not laid out yet", "err", err)
	}
}
