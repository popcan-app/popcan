package app

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/apphistory"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/opened"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/work"
)

const (
	openedLook  = 5 * time.Second
	closingWait = 6 * time.Second
	// againSoon: a cold start costs more than an app that rests for this long.
	againSoon = 10 * time.Minute
	// overdue is how long a start that is due may still come.
	overdue     = 2 * time.Minute
	pileSetting = "opened.pile"
)

func (a *App) wireOpened(ctx context.Context) error {
	var err error
	a.Opened, err = opened.New(ctx, opened.Options{
		Q: a.Store.Q, Now: a.openedNow, Log: a.Log, Soon: a.neededSoon,
		Skip: func(app string) bool { return app == deviceShell || app == agenttools.Browser },
	})
	if err == nil {
		a.Slots.SetOpened(a.Opened)
	}
	return err
}

// openTasks are the apps with a task on any display.
func (a *App) openTasks(ctx context.Context) ([]opened.Shown, error) {
	ctx, cancel := context.WithTimeout(ctx, openedLook)
	defer cancel()
	var out []opened.Shown
	err := a.Fleet.Do(ctx, func(c *deviceapi.Client) error {
		tasks, err := c.Tasks(ctx, nil)
		for _, t := range tasks {
			if t.Package != "" {
				out = append(out, opened.Shown{App: deviceapi.FormatAppTarget(t.Package, t.User), Display: t.Display})
			}
		}
		return err
	})
	return out, err
}

func (a *App) workGranted(w *work.Work) {
	display, ok := a.Works.DisplayOf(w)
	if !ok {
		return
	}
	ctx := context.Background()
	a.Opened.Begin(ctx, w.Chain(), w.ChainChat(), display, a.Slots.Snapshot().OwnerPresent, func() ([]opened.Shown, error) { return a.openTasks(ctx) })
}

// openingApp is told of every app an agent or a skill is about to open.
func (a *App) openingApp(ctx context.Context, target string) {
	w, ok := work.From(ctx)
	if !ok {
		return
	}
	ctx = context.WithoutCancel(ctx)
	if chain := w.Chain(); chain != "" {
		a.Opened.Know(ctx, chain, func() ([]opened.Shown, error) { return a.openTasks(ctx) })
		a.Opened.Launching(ctx, chain, target)
	} else {
		a.Opened.OwnerHas(ctx, target)
	}
	a.afterClosing(ctx, target)
	a.starts.opens(target)
}

// ownerOpened is told of an app the owner opens in the panel, or a program with a key of the owner.
func (a *App) ownerOpened(ctx context.Context, target string) {
	if a.Opened != nil {
		ctx = context.WithoutCancel(ctx)
		a.Opened.OwnerHas(ctx, target)
		a.afterClosing(ctx, target)
		a.starts.opens(target)
	}
}

// afterClosing lets an app that is just being closed close first, or it would be gone right after it was opened.
func (a *App) afterClosing(ctx context.Context, target string) {
	ctx, cancel := context.WithTimeout(ctx, closingWait)
	defer cancel()
	a.Slots.Settled(ctx, target)
}

// runChain names the automation a run belongs to, and the chat that does it; who asked live has none.
func (a *App) runChain(ctx context.Context, req runs.Request) (chain, chat string) {
	if req.Work != nil {
		return req.Work.Chain(), req.Work.ChainChat()
	}
	switch req.Caller.Kind {
	case skills.CallerSource:
		return opened.Source(req.Caller.ID), ""
	case skills.CallerCheck:
		return opened.Check(req.Caller.ID), ""
	}
	if w, ok := work.From(ctx); ok {
		return w.Chain(), w.ChainChat()
	}
	if req.ResumeOf != "" {
		old, err := a.Agents.Runs.Get(ctx, req.ResumeOf)
		if err != nil {
			return "", ""
		}
		return old.Chain, ""
	}
	if req.Caller.Kind == "task" && req.TaskID != "" && (!req.ByHand || a.leavesOpen(ctx, req.TaskID)) {
		return opened.Task(req.TaskID), ""
	}
	return "", ""
}

func (a *App) chatChain(ctx context.Context, c agent.Chat) string {
	if a.Opened == nil {
		return ""
	}
	switch {
	case c.Source == agent.SourceTask && c.TaskID != "":
		chain := opened.Task(c.TaskID)
		// The owner who writes instead of pressing an answer goes on with the automation.
		if on, _ := a.Opened.Chain(chain); c.ByHand && on.Chat != c.ID && !a.leavesOpen(ctx, c.TaskID) {
			return ""
		}
		return chain
	case c.Source == agent.SourceRepair && !c.ByHand:
		return opened.Repair(c.ID)
	}
	return ""
}

func (a *App) leavesOpen(ctx context.Context, task string) bool {
	if task == "" || a.Agents.Tasks == nil {
		return false
	}
	t, err := a.Agents.Tasks.Get(ctx, task)
	return err == nil && t.LeaveOpen
}

// chainGoes says whether something of a chain is at work or waits for the owner. ending is the chat whose own work ends.
func (a *App) chainGoes(ctx context.Context, c opened.Chain, ending string) bool {
	if a.Works.InChain(c.Name) {
		return true
	}
	running, queued := a.Agents.Runs.Active()
	for _, r := range slices.Concat(running, queued, a.Agents.Runs.Waiting(ctx)) {
		if r.Chain == c.Name {
			return true
		}
	}
	if c.Chat == "" {
		return false
	}
	x := a.Surfaces
	if x.SignIn.Waiting(ctx, c.Chat) || x.Asks.Waiting(ctx, c.Chat) || x.Asks.Unread(ctx, c.Chat) {
		return true
	}
	if c.Chat == ending {
		return false
	}
	chat, err := a.Agents.Agent.Get(ctx, c.Chat)
	return err == nil && (chat.Status == agent.StatusRunning || chat.Cut == agent.CutGoesOn)
}

func (a *App) workEnding(w *work.Work) {
	ctx := context.Background()
	c, ok := a.Opened.Chain(w.Chain())
	if !ok || !a.chainsKnown.Load() || a.chainGoes(ctx, c, w.Chat()) {
		return
	}
	a.chainOver(ctx, c, w.ID)
	a.tidySoon()
}

// tidySoon closes what is due without waiting for the next look: who waited for the owner has no lease whose end would.
func (a *App) tidySoon() {
	select {
	case a.tidyApps <- struct{}{}:
	default:
	}
}

func (a *App) chainOver(ctx context.Context, c opened.Chain, holder string) {
	if task, ok := opened.TaskOf(c.Name); ok && a.leavesOpen(ctx, task) {
		a.Slots.Leave(ctx, holder, a.Opened.Leave(ctx, c.Name))
		return
	}
	var shown []opened.Shown
	if len(c.Displays) > 0 {
		var err error
		// What it reached through a link is only known from the phone, so settleChains ends the chain once it answers.
		if shown, err = a.openTasks(ctx); err != nil {
			return
		}
	}
	a.Opened.Over(ctx, c.Name, shown)
}

// runOver ends the chain of a run that held no phone when it ended, as one does that waited for the owner.
func (a *App) runOver(ctx context.Context, r runs.SkillRun) {
	if r.Status == runs.StatusWaiting || !a.chainsKnown.Load() {
		return
	}
	c, ok := a.Opened.Chain(r.Chain)
	if !ok || a.chainGoes(ctx, c, "") {
		return
	}
	a.chainOver(ctx, c, "")
	a.tidySoon()
}

// settleChains ends the chains nothing goes on with: a restart cut them off, or what they waited for never came.
func (a *App) settleChains(ctx context.Context) {
	if !a.chainsKnown.Load() {
		return
	}
	for _, c := range a.Opened.Going() {
		if a.Opened.Idle(c.Name, !a.chainGoes(ctx, c, "")) {
			a.chainOver(ctx, c, "")
		}
	}
	a.Slots.Tidy(ctx)
}

// neededSoon reads once what starts within againSoon.
func (a *App) neededSoon(ctx context.Context) func(app, chain string) bool {
	if !a.chainsKnown.Load() {
		return func(string, string) bool { return true }
	}
	chains, apps := map[string]bool{}, map[string]bool{}
	from, to := a.openedNow().Add(-overdue).Unix(), a.openedNow().Add(againSoon).Unix()
	needs := func(ref string, profile int) {
		list, _, err := a.Agents.Skills.Lease(ctx, ref)
		if err != nil {
			return
		}
		for _, target := range list {
			apps[target] = true
			if pkg, user, ok := deviceapi.ParseAppTarget(target); ok && user == 0 {
				apps[deviceapi.FormatAppTarget(pkg, profile)] = true
			}
		}
	}
	for _, t := range a.Agents.Tasks.Upcoming(ctx, maxUpcoming) {
		if t.NextAt < from || t.NextAt > to {
			continue
		}
		chains[opened.Task(t.ID)] = true
		if t.Ref != "" {
			needs(t.Ref, t.Profile)
		}
	}
	rows, _ := a.Store.Q.ListAllModuleSources(ctx)
	for _, r := range rows {
		if r.NextAt < from || r.NextAt > to {
			continue
		}
		ref := r.Skill + "#" + r.Source
		chains[opened.Source(ref)] = true
		needs(ref, 0)
	}
	return func(app, chain string) bool { return chains[chain] || apps[app] }
}

const maxUpcoming = 500

func (a *App) setPile(frozen []string) {
	a.pileMu.Lock()
	a.pile = append([]string{}, frozen...)
	a.pileMu.Unlock()
}

// takePile takes, once, the apps that automations left frozen before Popcan noted what they open. Any doubt leaves an app
// alone: the audit log does not say which copy an entry is about, and the owner can pause an app too.
func (a *App) takePile(ctx context.Context) {
	a.pileMu.Lock()
	defer a.pileMu.Unlock()
	if a.pile == nil || !a.chainsKnown.Load() {
		return
	}
	frozen := a.pile
	a.pile = nil
	q := a.Store.Q
	if _, err := q.GetSetting(ctx, pileSetting); !errors.Is(err, sql.ErrNoRows) {
		return
	}
	waited := map[string]bool{}
	for _, r := range a.Agents.Runs.Waiting(ctx) {
		list, _, _ := a.Agents.Skills.Lease(ctx, r.Ref)
		for _, target := range list {
			waited[target] = true
		}
	}
	for _, target := range frozen {
		if _, user, ok := deviceapi.ParseAppTarget(target); !ok || user != 0 || waited[target] || !a.Slots.Rests(target) || !a.leftByAutomation(ctx, target) {
			continue
		}
		a.Opened.Adopt(ctx, target)
	}
	if err := q.PutSetting(ctx, db.PutSettingParams{Key: pileSetting, Value: "taken", UpdatedAt: a.openedNow().Unix()}); err != nil {
		a.Log.Warn("opened apps: could not be stored", "what", "pile", "err", err)
	}
}

func (a *App) leftByAutomation(ctx context.Context, target string) bool {
	e, err := a.Store.Q.AppEventLastOpened(ctx, target)
	if err != nil {
		return false
	}
	if x := a.Surfaces; x.SignIn.Waiting(ctx, e.Chat) || x.Asks.Waiting(ctx, e.Chat) {
		return false
	}
	automatic := e.StartedBy == apphistory.StartedTask || e.StartedBy == apphistory.StartedHook
	if e.Run != "" {
		r, err := a.Store.Q.GetRun(ctx, e.Run)
		if err == nil && r.Status == runs.StatusWaiting {
			return false
		}
		automatic = automatic || err == nil && (r.CallerKind == skills.CallerSource || r.CallerKind == skills.CallerCheck)
	}
	if !automatic {
		return false
	}
	n, err := a.Store.Q.AuditAppTouched(ctx, db.AuditAppTouchedParams{Target: target, Since: e.At})
	return err == nil && n == 0
}
