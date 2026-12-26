package app

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/apphistory"
	"github.com/popcan-app/popcan/internal/appinstall"
	"github.com/popcan-app/popcan/internal/applook"
	"github.com/popcan-app/popcan/internal/apps"
	"github.com/popcan-app/popcan/internal/appstore"
	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/catalogue/fdroid"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/permpolicy"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/storepics"
	"github.com/popcan-app/popcan/internal/work"
)

const (
	autoUpdates = "auto"
)

func (a *App) tokenName(ctx context.Context, id string) string {
	n, err := a.Store.Q.MailTokenName(ctx, id)
	if err != nil {
		return ""
	}
	return n
}

// wireWorkspaces builds what the Apps section needs: the list, the catalogues, the installs and the history.
func (a *App) wireWorkspaces(ctx context.Context, m *fleet.Manager, updates *appupdates.Service, perms *permpolicy.Applier) error {
	now := time.Now
	if err := a.endOldInstalls(ctx, now()); err != nil {
		return err
	}
	a.History = apphistory.New(a.Store.Q, now)
	a.History.Token = a.tokenName
	auto := func(ctx context.Context) bool { return a.Settings.Get(ctx, "apps.updates") == autoUpdates }
	pics, err := storepics.New(filepath.Join(a.Config.DataDir, "storepics"), now)
	if err != nil {
		return err
	}
	dir := filepath.Join(a.Config.DataDir, "catalogue")
	repo := func(id, name, base string) catalogue.Source {
		return fdroid.New(fdroid.Options{ID: id, Name: name, Base: base, Dir: filepath.Join(dir, id), Arch: updates.Arch, Repo: updates, Now: now, Log: a.Log})
	}
	if err := a.wirePlay(ctx, m); err != nil {
		return err
	}
	updates.Also = a.PlayUpdates.Wake
	found := allUpdates{updates, a.PlayUpdates}
	var store *appstore.Service
	a.Installs = appinstall.New(appinstall.Options{
		Phone: m, Queries: a.Store.Q, Updates: found, Now: now, Log: a.Log, Arch: updates.Arch,
		Source: func(ctx context.Context, id string) (catalogue.Source, bool) { return store.Open(ctx, id) },
		Busy:   func(ctx context.Context, pkg string) string { return a.Workspaces.Busy(ctx, pkg) },
		Auto:   auto,
		Quiet:  a.Upkeep.Open,
		Held:   a.Upkeep.Holding,
		BeforeUpdate: func(ctx context.Context, what string) error {
			err := a.backupBeforeUpdate(ctx, what)
			if errors.Is(err, backup.ErrBusy) {
				return appinstall.ErrLater
			}
			return err
		},
		Backs: func(ctx context.Context) bool {
			return a.Surfaces.Own != nil && a.Settings.Bool(ctx, "backups.beforeUpdates")
		},
		Anyone: func() string { return a.Workspaces.Anyone() },
		Permit: func(ctx context.Context, pkg, group, level string) error {
			return perms.Choose(ctx, pkg, group, level, func() error {
				return m.Do(ctx, func(c *deviceapi.Client) error {
					_, err := c.SetAppPermission(ctx, pkg, 0, group, level)
					return err
				})
			})
		},
		Audit: func(ctx context.Context, actor, action, target string, status int) {
			_ = a.Audit.Record(ctx, actor, action, target, status)
		},
		History: func(ctx context.Context, app, action string, who apphistory.Who, code string) {
			_ = a.History.Record(ctx, app, action, who, code)
		},
		Brought: a.broughtApp,
		Arrived: func(ctx context.Context, pkg, name string) {
			_ = a.Workspaces.Refresh(ctx)
			a.Workspaces.Named(ctx, pkg, name)
		},
		Changed: func() { a.Workspaces.Changed() },
	})
	store = appstore.New(ctx, appstore.Options{
		Builtin:   []catalogue.Source{a.Play, repo(appstore.FDroid, "F-Droid", fdroid.Main)},
		Added:     updates.Sources,
		Open:      func(s appupdates.Source) catalogue.Source { return repo(s.ID, s.Name, s.URL) },
		Drop:      func(id string) { _ = os.RemoveAll(filepath.Join(dir, filepath.Base(id))) },
		Pictures:  pics,
		Installed: func(ctx context.Context) []deviceapi.Package { return a.Workspaces.Installed(ctx) },
		Install:   a.Installs.Install,
		News:      a.PlayUpdates.News,
		Follow: func(ctx context.Context, source string) {
			if source != appstore.FDroid {
				return
			}
			have, err := updates.Sources(ctx)
			if err != nil || slices.ContainsFunc(have, func(s appupdates.Source) bool { return s.URL == fdroid.Main }) {
				return
			}
			if _, err := updates.AddSource(ctx, "F-Droid", fdroid.Main); err != nil {
				a.Log.Warn("following F-Droid for updates", "err", err)
			}
		},
	})
	a.closers = append(a.closers, store.Close)
	a.AppStore = store
	a.Workspaces = apps.New(apps.Options{
		Phone: m, Queries: a.Store.Q, Now: now, History: a.History, Jobs: a.Installs, Updates: found.Updates, Sources: updates.Sources, Store: a.storeCheck, News: store.News, Policy: a.Apps, Auto: auto, Approvals: agent.ApprovalAsker, Profiles: a.lookedAtProfiles,
		Works: func() []work.View {
			if a.Works == nil {
				return nil
			}
			return a.Works.List()
		},
		Slots: func() slots.Snapshot {
			if a.Slots == nil {
				return slots.Snapshot{}
			}
			return a.Slots.Snapshot()
		},
		Rules: func(ctx context.Context, app string) ([]asks.AppRule, error) {
			return a.Surfaces.Asks.AppRules(ctx, app)
		},
		Colour: func(png []byte) string {
			sw, err := assets.Colors(png)
			if err != nil {
				return ""
			}
			c, _ := applook.Pick(nil, sw)
			return c
		},
	})
	appinstall.Register(a.API, a.Installs, a.tokenName)
	appstore.Register(a.API, store, a.tokenName)
	apps.Register(a.API, a.Workspaces)
	return nil
}

// endOldInstalls ends what was waiting when a backup was made: the owner did not ask for it now.
func (a *App) endOldInstalls(ctx context.Context, now time.Time) error {
	if !a.restored {
		return nil
	}
	return a.Store.Q.AppJobsEnd(ctx, db.AppJobsEndParams{Reason: "restored", Now: now.Unix()})
}

func (a *App) startWorkspaces(ctx context.Context) {
	a.background(ctx, a.Workspaces.Run)
	a.background(ctx, a.Workspaces.Watch)
	a.background(ctx, a.watchProfiles)
	a.background(ctx, a.Installs.Run)
	a.background(ctx, a.PlayUpdates.Run)
}

// appUser says who the work of ctx belongs to, without its title.
func (a *App) appUser(ctx context.Context) (apphistory.Who, bool) {
	w, ok := work.From(ctx)
	if !ok {
		return apphistory.Who{}, false
	}
	who := apphistory.Who{Work: w.ID, Actor: strings.TrimPrefix(w.Owner, "agent:")}
	if r, ok := runs.From(ctx); ok {
		return runUser(w.ID, r), true
	}
	if w.Kind == work.KindMCP {
		who.Kind, who.Label = apphistory.KindClient, w.Label
		return who, true
	}
	ref, _ := chatref.From(ctx)
	who.Kind, who.Label, who.Chat = apphistory.KindAgent, cmp.Or(ref.Agent, agent.CallerLabel), ref.Chat
	if task, err := a.chatTask(ctx); err == nil {
		who.Task = task
	}
	switch {
	case ref.Event != "":
		who.StartedBy = apphistory.StartedHook
	case who.Task != "":
		who.StartedBy = apphistory.StartedTask
	}
	return who, true
}

// runUser names a run by its skill. Task is the one it belongs to, also when a chat of that task started the run.
func runUser(wk string, r runs.Running) apphistory.Who {
	by := r.Caller
	switch {
	case r.Event != "":
		by = apphistory.StartedHook
	case by == "token":
		by = apphistory.StartedClient
	case skills.Outside(by):
		by, r.Task = apphistory.StartedClient, ""
	}
	return apphistory.Who{Kind: apphistory.KindSkill, Actor: r.Skill, Label: r.Skill, Work: wk, Task: r.Task, Run: r.ID, StartedBy: by}
}

func (a *App) runBegun(w *work.Work, run string, req runs.Request) {
	slug, _, err := skills.ParseRef(req.Ref)
	if a.Workspaces == nil || err != nil {
		return
	}
	a.Workspaces.Begun(runUser(w.ID, runs.Running{ID: run, Skill: slug, Task: req.ForTask, Caller: req.Caller.Kind, Event: req.Event}))
}

// copiedApp hears of a copy put into an Android profile, and of a removed profile with no package.
func (a *App) copiedApp(ctx context.Context, pkg string, user int) {
	if pkg == "" {
		a.forgetProfile(context.WithoutCancel(ctx), user)
		_ = a.Workspaces.Refresh(ctx)
		return
	}
	a.Workspaces.Copied(ctx, pkg, user)
	if a.perms != nil {
		a.perms.Kick()
	}
	by := appinstall.Caller(ctx, a.tokenName)
	_ = a.History.Record(ctx, deviceapi.FormatAppTarget(pkg, user), apphistory.Copied, apphistory.Who{Kind: by.Kind, Actor: by.Actor, Label: by.Label}, "")
}

// heldApp is the app the work of ctx is in, for a request that names none.
func (a *App) heldApp(ctx context.Context) []string {
	w, ok := work.From(ctx)
	if !ok || a.Workspaces == nil {
		return nil
	}
	if app := a.Workspaces.Held(w.ID); app != "" {
		return []string{app}
	}
	return nil
}

func (a *App) usedApps(ctx context.Context, targets []string, there bool) {
	who, ok := a.appUser(ctx)
	if !ok {
		return
	}
	for _, t := range targets {
		a.Workspaces.Seen(ctx, t, who, there)
	}
}
