package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/traffic"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agentcli/host"
	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/applive"
	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/capacity"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/disks"
	"github.com/popcan-app/popcan/internal/gitssh"
	"github.com/popcan-app/popcan/internal/housekeeping"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/mcp"
	"github.com/popcan-app/popcan/internal/mcpclient"
	"github.com/popcan-app/popcan/internal/mcpservices"
	"github.com/popcan-app/popcan/internal/models"
	"github.com/popcan-app/popcan/internal/network"
	"github.com/popcan-app/popcan/internal/notify"
	"github.com/popcan-app/popcan/internal/npmget"
	"github.com/popcan-app/popcan/internal/packs"
	"github.com/popcan-app/popcan/internal/pages"
	"github.com/popcan-app/popcan/internal/recent"
	"github.com/popcan-app/popcan/internal/repair"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/secrets/stash"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/skillfiles"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/sources"
	"github.com/popcan-app/popcan/internal/stats"
	"github.com/popcan-app/popcan/internal/tasks"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/usage"
	"github.com/popcan-app/popcan/internal/views"
	"github.com/popcan-app/popcan/internal/wallet"
	"github.com/popcan-app/popcan/internal/weather"
	"github.com/popcan-app/popcan/internal/webhooks"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgetimage"
	"github.com/popcan-app/popcan/internal/widgets"
)

type Agents struct {
	Devices      agenttools.Devices
	WebContent   agenttools.WebContent
	Logs         agenttools.Logs
	AppData      agenttools.AppData
	SkillAppData agenttools.AppData
	// Live remembers which databases of apps it could read.
	Live *applive.Service

	Skills *skills.Service
	Runs   *runs.Service
	// VisitorRuns are the runs of visitors of published pages, apart from all others.
	VisitorRuns *runs.Service
	Tasks       *tasks.Service
	Usage       *usage.Service
	Agent       *agent.Service
	// Models routes calls of skills to the models the owner picked by role.
	Models *models.Router
	// External runs agent CLIs in their own containers.
	External *host.Host
	Repairs  *repair.Service
	Widgets  *widgets.Service
	Assets   *assets.Service
	Data     *agentdata.Store
	Storage  *skillfiles.Store
	Views    *views.Service
	// Sources runs the sources of widget modules and keeps what they answer.
	Sources *sources.Service
	Pages   *pages.Service
	Weather *weather.Service
	Box     *toolbox.Box
	// MCPServers are the MCP servers the owner added for chats.
	MCPServers *mcpclient.Service
	// Services are the closed lists of tools other programs reach with a key of their own.
	Services *mcpservices.Service
	// CloseStreams ends what MCP clients keep open, so a server that stops does not wait for them.
	CloseStreams context.CancelFunc
}

var agentBaseScopes = []string{"skills.read", "skills.run", "skills.draft", "devices.read", "widgets.read", "widgets.write", "wallet.read", "wallet.write", "data.read", "data.write", "inbox.write", "tasks.write", "models.use", packs.ScopeRead, packs.ScopeWrite, toolbox.ExternalScope}

func splitList(s string) []string {
	var out []string
	for f := range strings.FieldsFuncSeq(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
		out = append(out, f)
	}
	return out
}

func (a *App) agentSettings(ctx context.Context) agent.Settings {
	s := a.Settings
	p := a.agentPolicy(ctx)
	scopes := append([]string{"devices.control", "devices.write", "codes.read", "mail.read"}, agentBaseScopes...)
	if s.Bool(ctx, "agent.httpFetch") {
		scopes = append(scopes, "net.fetch")
	}
	if p.Decide(agentpolicy.Send) != agentpolicy.Refuse {
		scopes = append(scopes, "mail.write")
	}
	if a.serverAppsOn(ctx) {
		scopes = append(scopes, serverapps.ScopeRead, serverapps.ScopeDraft, serverapps.ScopeRun)
	}
	if p.Working {
		scopes = slices.DeleteFunc(scopes, func(scope string) bool { return p.MayScope(scope) != nil })
	}
	ask := agent.AskInbox
	if p.Decide(agentpolicy.Step) == agentpolicy.Go {
		ask = agent.AskNever
	}
	return agent.Settings{
		Enabled: p.Working && s.Bool(ctx, "agent.enabled"), Consent: s.Bool(ctx, "agent.consent"),
		DailyBudget: int64(s.Int(ctx, "agent.dailyTokenBudget")), CacheTTL: s.Get(ctx, "agent.cacheTtl"), Scopes: scopes,
		Rules: s.Get(ctx, "agent.rules"), Ask: ask, Hints: s.Bool(ctx, "agent.hints"),
	}
}

func (a *App) wireAgent(ctx context.Context) error {
	now := time.Now
	q := a.Store.Q
	ag := &a.Agents

	repo, err := skills.OpenRepo(filepath.Join(a.Config.DataDir, "skills"), now)
	if err != nil {
		return err
	}
	repo.SetLog(a.Log)
	if err := repo.Heal(); err != nil {
		a.Log.Warn("skills repository could not be restored to its last commit")
	}
	nameApps(ctx, a, repo)
	ag.Data = agentdata.New(filepath.Join(a.Config.DataDir, "agentdata"), now).WithPolicies(q)
	a.closers = append(a.closers, ag.Data.Close)
	ag.Storage = skillfiles.New(filepath.Join(a.Config.DataDir, "storage"), skillfiles.DefaultLimits)
	agentdata.Register(a.API, ag.Data)

	if err := a.wireAssets(ctx); err != nil {
		return err
	}
	if a.Surfaces.Wallet != nil && ag.Assets != nil {
		a.Surfaces.Wallet.SetAssets(ag.Assets)
		a.wireWalletLooks(ctx, ag.Assets)
	}
	ag.Widgets = widgets.New(q, now)
	ag.Widgets.SetAssets(func(ctx context.Context, id string) bool {
		_, err := ag.Assets.Get(ctx, id)
		return err == nil
	})
	ag.Widgets.SetGlass(func(ctx context.Context, id string) (widgetdef.PhotoTones, bool) {
		g, err := ag.Assets.Glass(ctx, id)
		return widgetdef.PhotoTones{Light: g.Light, Dark: g.Dark, Average: g.Average}, err == nil
	})
	ag.Widgets.SetMakers(func(ctx context.Context, owner string) string {
		kind, id, _ := strings.Cut(owner, ":")
		switch kind {
		case "agent", "token":
			if id == agent.CallerID {
				return agent.CallerLabel
			}
			name := "MCP client"
			if t, err := q.GetAPIToken(ctx, id); err == nil && t.Name != "" {
				name = t.Name
			}
			if kind == "agent" {
				return agent.LabelFor(name)
			}
			return name
		}
		return widgets.MakerName(owner)
	})
	ag.Widgets.SetPictures(widgetimage.New(ag.Assets.Shown), a.Auth)
	widgets.Register(a.API, ag.Widgets)
	if a.Surfaces.Home != nil {
		a.Surfaces.Home.Add(ag.Widgets.Home())
	}

	post := func(ctx context.Context, sender, title, body string) error {
		if a.Surfaces.Inbox == nil {
			return agenttools.ErrUnavailable
		}
		m := inbox.Message{Kind: inbox.KindMessage, Source: "agent", Sender: sender, Title: title, Body: body, Push: inbox.PushMessage}
		if page, ok := pageOf(sender); ok {
			m.Sender, m.SenderKey = "Visitors of "+page, sender
		}
		_, err := a.Surfaces.Inbox.Post(ctx, m)
		return err
	}
	var ring *traffic.Ring
	var replay skills.Replayer
	var browserUnread func(ctx context.Context) bool
	if a.Network != nil {
		ring, replay = a.Network.Ring, a.Network.Replay
		browserUnread = func(ctx context.Context) bool {
			return a.Network.Capture(ctx, traffic.Browser).State == network.CaptureBrowser
		}
	}
	engine, forVisitors, err := a.scriptEngines(ctx)
	if err != nil {
		return err
	}
	ag.Usage = usage.New(q, now, time.Local).Configure(usage.Config{
		Prices: func(ctx context.Context) string { return a.Settings.Get(ctx, "usage.prices") },
		MonthlyBudget: func(ctx context.Context) int64 {
			return int64(a.Settings.Int(ctx, "usage.monthlyBudgetUsd")) * 1_000_000
		},
		Counted: a.Stats.Tokens,
		Models:  a.Surfaces.Link.Models,
		Advice:  a.Surfaces.Link.Advice,
		Hints:   func(ctx context.Context) bool { return a.Settings.Bool(ctx, "usage.hints") },
	})
	a.wireModels(now)
	bundler, _ := engine.(npmget.Bundler)
	packages := npmget.New(npmget.Options{
		Dir: filepath.Join(a.Config.DataDir, "npm"), Q: q, Bundler: bundler, Now: now,
		Registry: func(ctx context.Context) string { return a.Settings.Get(ctx, npmget.Registry) },
		Closes:   a.closesHole,
	})
	ag.Skills = skills.New(repo, q, engine, skills.Deps{
		Traffic: ring, Replay: replay, BrowserUnread: browserUnread, Devices: ag.Devices, WebContent: ag.WebContent, Files: sharedFiles{a}, AppData: ag.SkillAppData, Data: ag.Data, Widgets: ag.Widgets, Assets: ag.Assets, Wallet: a.Surfaces.Wallet, Calendar: a.Surfaces.Bookings, Notify: post, Mail: a.skillMail(), SMS: a.skillSMS(), Calls: a.skillCalls(), Codes: a.skillCodes(), Arrivals: a.arrivals(), Readable: a.readable,
		HTTPPolicy: func(ctx context.Context) fetch.Policy {
			return fetch.Policy{HTTPSOnly: true, Deny: splitList(a.Settings.Get(ctx, "agent.httpDeny")), DenyLists: "Agent settings"}
		},
		Fetch:        a.skillFetch,
		AI:           ag.Models,
		Traces:       a.Traces,
		SignIns:      skillSignIns{a},
		Keys:         a.skillKey,
		NetworkReady: a.networkReady,
		SlotFilled: func(ctx context.Context, key string) bool {
			filled, err := a.Surfaces.Stash.SlotFilled(ctx, key)
			return filled || err != nil
		},
		Storage:    ag.Storage,
		Asks:       skillAsks{a},
		Rules:      skillAsks{a},
		Hide:       a.hide,
		ScreenText: func(ctx context.Context) bool { return a.Settings.Get(ctx, "privacy.screenText") != "none" },
		ReviewDrafts: func(ctx context.Context) bool {
			return chatref.Client(ctx) != "" || chatref.Event(ctx) != "" || chatref.Assist(ctx) || a.agentPolicy(ctx).Decide(agentpolicy.Step) != agentpolicy.Go
		},
		Deletes:  func(ctx context.Context) agentpolicy.Level { return a.agentPolicy(ctx).Decide(agentpolicy.Delete) },
		AutoPays: func(ctx context.Context) bool { return a.agentPolicy(ctx).PaysAlone() },
		May:      agentRules{a}.Need,
		AppFacts: a.appFacts,
		AppNow:   a.appNow,
		Packages: packages,
		Scratch:  filepath.Join(a.Config.DataDir, housekeeping.DirTemp),
	}, now)
	a.findTypeScript(ag.Skills)
	ag.Skills.SetDrawLane(a.Capacity.Views())
	if a.Surfaces.Inbox != nil {
		ag.Skills.SetNotices(skillNotices{in: a.Surfaces.Inbox, audit: a.Audit, loc: a.Settings.Location})
		a.Surfaces.Inbox.OnResolved(skillsAsker, inbox.CallbackFunc(func(ctx context.Context, r inbox.Resolution) error {
			return resolveSkillCard(ctx, ag.Skills, r)
		}))
	}
	a.prepareSkills(ctx, ag.Skills)
	a.wirePublicPages(ctx, engine, packages, now)
	skills.Register(a.API, ag.Skills)
	mirror := skills.NewRemote(skills.RemoteOptions{Repo: repo, Q: q, Secrets: stash.New(a.Surfaces.Stash), Transport: skills.SSHTransport{}, Now: now})
	ag.Skills.SetRemote(mirror)
	skills.RegisterRemote(a.API, mirror)
	a.GitAccess = gitssh.NewAccess(gitssh.NewKeys(q, stash.New(a.Surfaces.Stash), now), ag.Skills.Clone(), a.Settings, gitssh.Limits{}, a.Log)
	gitssh.Register(a.API, a.GitAccess, a.recentOwner)
	a.background(ctx, func(ctx context.Context) { a.GitAccess.Run(ctx, 30*time.Second) })

	usage.Register(a.API, ag.Usage, func(ctx context.Context) int64 { return int64(a.Settings.Int(ctx, "agent.dailyTokenBudget")) })
	a.background(ctx, func(ctx context.Context) {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			_ = ag.Usage.Prune(ctx)
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	})

	ag.Runs = runs.New(q, ag.Skills, now, runs.Config{Workers: capacity.Max + capacity.Half(capacity.Max), Units: a.Capacity.Runs(), UnitWait: runLeaseWait, Outside: capacity.NewSem(func() int { return capacity.Half(a.Capacity.Limit()) }), Leases: runLeases{works: a.Works, skills: ag.Skills, sessions: a.Sessions, begun: a.runBegun, leaves: a.leavesOpen}, Hide: a.hide, TaskOf: a.chatTask, Chain: a.runChain, AppVersion: a.skillAppVersion})
	ag.VisitorRuns = runs.New(q, ag.Skills, now, runs.Config{Workers: visitorWorkers, Queue: visitorQueue, Hide: a.hide})
	// Starting fails what the last server left unfinished, so both start before anything can run.
	ag.VisitorRuns.Start(ctx)
	a.closers = append(a.closers, ag.VisitorRuns.Close)
	ag.Runs.Start(ctx)
	a.closers = append(a.closers, ag.Runs.Close)
	runs.Register(a.API, ag.Runs, ag.Skills)
	failing := func(ctx context.Context, refs []string) map[string]bool {
		out := map[string]bool{}
		for ref, h := range ag.Runs.Health(ctx, refs) {
			out[ref] = h.Status != runs.StatusDone && h.Status != runs.StatusCancelled
		}
		return out
	}
	ag.Widgets.SetHealth(failing)
	if a.Surfaces.Wallet != nil {
		a.Surfaces.Wallet.SetRunner(walletRunner{sk: ag.Skills, runs: ag.Runs})
		a.Surfaces.Wallet.SetHealth(failing)
	}
	a.wireWidgetTaps(ctx)
	a.Shell.Add(ag.Runs)

	ag.Tasks = tasks.New(q, ag.Runs, tasks.Access{Skills: ag.Skills, Tokens: a.Auth, Agent: a.agentScopes}, now, time.Local)
	if a.Surfaces.SendLimits != nil {
		ag.Tasks.SetLimits(a.Surfaces.SendLimits)
	}
	ag.Tasks.OnStarted(func() { a.Stats.Add(stats.TasksRuns, 1) })
	tasks.Register(a.API, ag.Tasks, a.recentOwner)
	a.Shell.Add(ag.Tasks)
	var follow *ownerFollow
	ag.Runs.OnFinish(func(r runs.SkillRun) {
		bg := context.WithoutCancel(ctx)
		if r.Status == runs.StatusWaiting {
			ag.Tasks.Report(bg, r.TaskID, r.ID, r.Status)
			if a.runAsked(bg, r.ID) == "" {
				follow.run(bg, r.ID, false)
			}
			return
		}
		a.takeBack(bg, r)
		secs := int64(0)
		if r.StartedAt > 0 && r.FinishedAt >= r.StartedAt {
			secs = r.FinishedAt - r.StartedAt
		}
		_ = ag.Usage.RecordRun(bg, r.Skill, r.Status == runs.StatusFailed, secs)
		a.countRun(r)
		ag.Tasks.Report(bg, r.TaskID, r.ID, r.Status)
	})

	ag.Tasks.OnRefused(func(t tasks.Task, reason string) {
		on := ""
		if t.Hook != nil {
			on = startedOn(t.Hook.On)
		}
		bg := context.WithoutCancel(ctx)
		_ = a.Notify.Failed(bg, notify.Failure{Sender: "Tasks", Title: "A task failed: " + t.Name, Body: "It did not start" + on + ": " + reason + "."})
		skill, _, _ := strings.Cut(t.Ref, "#")
		a.emit(bg, webhooks.EventTaskFailed, map[string]string{"task": t.ID, "name": t.Name, "run": "", "skill": skill})
	})

	agentFetch := fetch.New(func(ctx context.Context) fetch.Policy {
		return fetch.Policy{Allow: splitList(a.Settings.Get(ctx, "agent.httpAllow")), Deny: splitList(a.Settings.Get(ctx, "agent.httpDeny")), Lists: "Agent settings"}
	})
	var agentNet toolbox.Traffic
	if a.Network != nil {
		agentNet = agentTraffic{Ring: a.Network.Ring, settings: a.Settings, net: a.Network}
	}
	settle, _ := ag.Devices.(toolbox.Settler)
	var asker toolbox.Asker
	if a.Surfaces.Inbox != nil {
		asker = ownerAsk{asks: a.Surfaces.Asks, held: a.heldApp, task: a.taskOfChat}
	}
	box := toolbox.Deps{
		Files:   sharedFiles{a},
		Owner:   asker,
		Traffic: agentNet, Settle: settle,
		Skills: ag.Skills, Runs: ag.Runs, Devices: ag.Devices, Web: ag.WebContent, Logs: ag.Logs, Fetch: agentFetch, Widgets: ag.Widgets, Wallet: a.Surfaces.Wallet, Assets: ag.Assets, Data: ag.Data, Works: a.Works, AppData: ag.AppData,
		SignIn: a.Surfaces.SignIn, Mask: a.Surfaces.Secrets,
		Signals: a.Signals, CodeAccess: a.toolCodeAccess,
		KeptApps: a.keptApps,
		Policy:   a.agentPolicy,
		Purchases: func(ctx context.Context, t wallet.WalletTable) int {
			page, err := ag.Views.Page(ctx, views.TableRequest{Skill: t.Skill, View: t.View, Item: t.Item, Limit: 1})
			if err != nil {
				return 0
			}
			return int(page.Total)
		},
		ScreenText: func(ctx context.Context) bool { return a.Settings.Get(ctx, "privacy.screenText") != "none" },
		Notify: func(ctx context.Context, c toolbox.Caller, title, body string) error {
			return post(ctx, c.Label, title, body)
		},
		Tasks: ag.Tasks, TaskNotice: a.taskNotice,
		Calendar: a.Surfaces.Calendar, Contacts: a.Surfaces.Contacts, Zone: time.Local, Chats: clientChats{a}, Attachments: chatFiles{a},
	}
	if a.AppStore != nil {
		box.Store = agentStore{a}
	}
	if a.Surfaces.Inbox != nil {
		box.Notifications, box.Inbox = a.Surfaces.Inbox, a.Surfaces.Inbox
	}
	if dev, ok := ag.Devices.(agentDevices); ok {
		box.RunScreen = dev.runScreen
	}
	if a.Surfaces.Mail != nil && a.Surfaces.Stash != nil && a.Signals != nil {
		box.Mail = a.mailTools(ag.WebContent)
		a.Surfaces.Mail.OnLink(a.ownerOpens)
	}
	if a.Surfaces.Calls != nil {
		box.Calls = a.Surfaces.Calls
	}
	box.Repairs = repairVerdicts{a}
	box.ServerApps = func(ctx context.Context) serverapps.Service {
		s := a.serverSide.ready.Load()
		if s == nil || !a.serverAppsOn(ctx) {
			return nil
		}
		return *s
	}
	box.Disks = func(ctx context.Context) (disks.DiskList, error) { return a.Disks.List(ctx) }
	box.Pages = livePages{a}
	box.Packs, box.PackSharing = agentPacks{a}, agentPacks{a}
	ag.Box, err = toolbox.Default(box)
	if err != nil {
		return err
	}
	ag.Box.SetRules(agentRules{a})
	a.API.Limit(agentRules{a}.token)
	if a.Surfaces.Stash != nil {
		ag.MCPServers = mcpclient.New(q, stash.New(a.Surfaces.Stash), Version, now)
		ag.MCPServers.SetNotify(a.mcpSignInNotice)
		mcpclient.Register(a.API, ag.MCPServers)
		ag.Box.SetExternal(ag.MCPServers)
		ag.Skills.SetMCP(ag.MCPServers)
		a.background(ctx, ag.MCPServers.Run)
	}
	var streams context.Context
	streams, ag.CloseStreams = context.WithCancel(context.WithoutCancel(ctx))
	a.API.Mux.Handle(mcp.Path, mcp.Handler(mcp.Config{
		Auth: a.Auth, Box: ag.Box, Version: Version, Origin: api.OriginOf, Stop: streams,
		Enabled: func(ctx context.Context) bool { return a.Settings.Bool(ctx, "mcp.enabled") },
		OnCall: func(ctx context.Context, c toolbox.Caller, tool string, _ bool) {
			if tool == toolbox.RunCard {
				return
			}
			_ = ag.Usage.RecordClient(ctx, c.ID, c.Label)
			a.Stats.Mark(stats.UsedMCP)
		},
	}))

	a.wireMCPServices(ctx, now)
	a.wireVisitors(forVisitors, now)

	deps := agent.Deps{Q: q, Box: ag.Box, Settings: a.agentSettings, Usage: ag.Usage, Now: now, Work: a.chatWork, Token: a.Auth.TokenPrincipal, Providers: models.Providers, Target: a.assistTarget, AppName: a.appName, RunRef: a.runRef, Limit: a.Capacity.Limit, Hide: a.hideWritten, Hidden: signin.Hidden, Extract: ag.Models.Extract, Restored: a.restored, Started: a.countChat, Refused: a.Stats.AgentFault, AboutApp: a.aboutApp}
	if a.Works != nil {
		deps.ScreenWait, deps.GiveScreen = a.screenWait, a.Works.Give
	}
	if a.Surfaces.Stash != nil {
		deps.Secrets = stash.New(a.Surfaces.Stash)
	}
	if a.Surfaces.Inbox != nil {
		deps.Approvals = agentApprovals{in: a.Surfaces.Inbox, asks: a.Surfaces.Asks, works: a.Works, held: a.heldApp, task: a.taskOfChat}
		deps.Inbox = a.Surfaces.Inbox
		deps.Unread = func(ctx context.Context, chat string) bool { return a.Surfaces.Asks.Unread(ctx, chat) }
	}
	ext, err := a.externalAgents()
	if err != nil {
		return err
	}
	deps.External = ext
	ag.External = ext
	deps.Workspace = chatDrafts{ag.Skills}
	ag.Agent = agent.New(deps)
	ag.Models.Connect(ag.Agent)
	if a.Surfaces.Calls != nil {
		a.Surfaces.Calls.SetListener(ag.Models)
	}
	if a.Surfaces.Inbox != nil {
		a.Surfaces.Inbox.OnResolved(agent.ApprovalAsker, a.stepAnswered(ag.Agent))
		a.Surfaces.Inbox.TakeBackAll(ctx, agent.ApprovalAsker, "", "The chat that asked was stopped by a restart.")
		a.Surfaces.Inbox.OnChat(ag.Agent.Ring)
	}
	ag.Agent.Start(ctx)
	a.closers = append(a.closers, ext.Close, ag.Agent.Close)
	ext.Start(ag.Agent.ExternalEnabled(ctx))
	agent.Register(a.API, ag.Agent)
	var waiting recent.Waiting
	if a.Surfaces.Inbox != nil {
		waiting = a.Surfaces.Inbox.ChatsWaiting
	}
	recent.Register(a.API, recent.New(ag.Agent, ag.Runs, waiting))
	if err := a.wireVoice(ctx); err != nil {
		return err
	}
	a.wireA11y(ctx)
	a.Shell.Add(ag.Agent)
	ag.Tasks.SetAgent(ag.Agent)
	ag.Agent.OnWrote(a.setupHeard)
	ag.Agent.OnGone(func() { a.endAsks(context.WithoutCancel(ctx)) })
	ag.Agent.OnFinish(a.countAnswer)
	ag.Agent.OnFinish(func(c agent.Chat) {
		if why := a.chatAsked(context.WithoutCancel(ctx), c.ID); why != "" {
			a.endAsks(context.WithoutCancel(ctx))
		}
		if c.Stopped() {
			a.Surfaces.Asks.EndChat(context.WithoutCancel(ctx), c.ID, stoppedChat)
		}
		a.setupRests(c)
		if c.Source != agent.SourceTask {
			return
		}
		status := runs.StatusDone
		if c.Status == agent.StatusFailed {
			status = runs.StatusFailed
		} else if a.Surfaces.SignIn.Waiting(ctx, c.ID) || a.Surfaces.Asks.Waiting(ctx, c.ID) {
			status = runs.StatusWaiting
		}
		ag.Tasks.Report(context.WithoutCancel(ctx), c.TaskID, c.ID, status)
	})

	rd := repair.Deps{Q: q, Runs: ag.Runs, Skills: ag.Skills, Agent: ag.Agent, Works: a.Works, Tasks: ag.Tasks, Now: now, Retry: ag.Tasks, Offline: repair.NewOffline(now), Shown: a.moduleShown, Newer: a.packNewer}
	ag.Skills.OnReach(rd.Offline.Reach)
	if a.Surfaces.Inbox != nil {
		rd.Asks = repairAsk{a.Surfaces.Inbox}
		rd.Reports = repairReports{a.Surfaces.Inbox}
	}
	ag.Repairs = repair.New(rd)
	ag.Repairs.OnDone(a.countRepair)
	if a.Surfaces.Inbox != nil {
		a.Surfaces.Inbox.OnResolved(repair.Asker, repairAnswered(a.Surfaces.Inbox, ag.Repairs))
	}
	ag.Skills.OnYield(ag.Repairs.Yield)
	ag.Tasks.OnRescheduled(ag.Repairs.Restore)
	ag.Repairs.Start(ctx)
	// After the repair's own hook: only a retry it booked keeps the notice back.
	ag.Runs.OnFinish(func(r runs.SkillRun) {
		if r.TaskID == "" || r.Status != runs.StatusFailed {
			return
		}
		bg := context.WithoutCancel(ctx)
		name := r.TaskID
		if t, err := ag.Tasks.Get(bg, r.TaskID); err == nil {
			name = t.Name
		}
		if !ag.Repairs.Retrying(bg, r) {
			_ = a.Notify.Failed(bg, notify.Failure{Sender: "Tasks", Title: "A task failed: " + name, Body: "Run " + r.ID + " of " + r.Skill + startedOn(r.Event) + " failed. Open Tasks to see its steps."})
		}
		a.emit(bg, webhooks.EventTaskFailed, map[string]string{"task": r.TaskID, "name": name, "run": r.ID, "skill": r.Skill})
	})
	a.closers = append(a.closers, ag.Repairs.Close)
	// After the hook of the repairs, which may go on with the lease of a failed run.
	ag.Runs.OnFinish(func(r runs.SkillRun) { a.runOver(context.WithoutCancel(ctx), r) })
	repair.Register(a.API, ag.Repairs)

	a.wireHoles(packages, now)

	follow = a.followOwner(ctx)
	a.pauseAgents(context.WithoutCancel(ctx))
	ag.Skills.OnDelete(skills.DeleteHook{Delete: func(ctx context.Context, slug string) error {
		a.dropAsks(context.WithoutCancel(ctx), slug)
		return errors.Join(a.Surfaces.Inbox.RevokeGrantsUnder(ctx, sendGrants(slug)), a.Surfaces.Inbox.RevokeGrantsUnder(ctx, keyGrants(slug)))
	}})

	a.wireHooks(ctx)
	a.wireSkillApps(ctx)
	a.wireDeclared(ctx)
	a.wireViews(ctx)

	a.gate.start()
	ag.Tasks.SetHeld(a.agentsHeld(ctx))
	ag.Tasks.SetWindow(func(t time.Time) (time.Time, time.Time) {
		w, loc := a.upkeepWindow(context.WithoutCancel(ctx))
		return w.Next(t.In(loc))
	})
	ag.Tasks.Start(ctx, 20*time.Second)
	a.closers = append(a.closers, ag.Tasks.Close)
	ag.Tasks.Fire(ctx, "server-started")
	ag.Agent.GoOnCut(ctx)
	a.chainsKnown.Store(true)
	// Closed first: what the stop cuts off goes on after the start, so no automation is over because of it.
	a.closers = append(a.closers, func() error { a.chainsKnown.Store(false); return nil })
	return nil
}

// clientChats reaches the agent, which is made after the tools that call it.
type clientChats struct{ a *App }

func (x clientChats) Send(ctx context.Context, c toolbox.Caller, chat, message string) (toolbox.ChatView, error) {
	return agent.Clients{S: x.a.Agents.Agent}.Send(ctx, c, chat, message)
}

func (x clientChats) Status(ctx context.Context, c toolbox.Caller, chat string, wait time.Duration) (toolbox.ChatView, error) {
	return agent.Clients{S: x.a.Agents.Agent}.Status(ctx, c, chat, wait)
}

func (x clientChats) List(ctx context.Context, c toolbox.Caller) ([]toolbox.ChatView, error) {
	return agent.Clients{S: x.a.Agents.Agent}.List(ctx, c)
}

func (a *App) agentScopes(ctx context.Context) []string {
	st := a.agentSettings(ctx)
	if !st.Enabled {
		return nil
	}
	return st.Scopes
}

func (a *App) taskNotice(ctx context.Context, c toolbox.Caller, t tasks.Task, change string) {
	if a.Surfaces.Inbox == nil {
		return
	}
	who := toolbox.TaskActor(ctx, c)
	when := t.Cron
	switch {
	case t.Event != "":
		when = "on " + t.Event
	case t.Hook != nil:
		when = "on " + t.Hook.Text()
	case t.Every != "" && t.Every[0] >= '0' && t.Every[0] <= '9':
		when = "every " + t.Every
	case t.Every != "":
		when = t.Every
	case when == "":
		when = "only when somebody starts it"
	}
	what := t.Prompt
	if t.Kind == tasks.KindScript {
		what = t.Ref
	}
	var title, body string
	switch change {
	case toolbox.TaskRemoved:
		title = "A schedule was removed: " + t.Name
		body = who + " removed this schedule (" + when + ")."
	case toolbox.TaskChanged:
		title = "A schedule was changed: " + t.Name
		body = who + " changed this schedule. It runs " + when + ": " + what
	default:
		title = "A new schedule: " + t.Name
		body = who + " scheduled this to run " + when + ": " + what + "\nYou can change or remove it in Tasks."
	}
	key := "schedules:agent:" + agent.CallerID
	if c.Kind == "token" {
		key = "schedules:token:" + c.ID
	}
	m := inbox.Message{Kind: inbox.KindInfo, Source: "agent", Sender: who, SenderKey: key, Task: t.Name, Title: title, Body: body}
	if change != toolbox.TaskRemoved {
		m.TaskID = t.ID
	}
	_, _ = a.Surfaces.Inbox.Post(ctx, m)
}

func (a *App) mcpSignInNotice(ctx context.Context, server string, more bool) {
	if a.Surfaces.Inbox == nil {
		return
	}
	title, body := "Sign in to "+server+" again", "This MCP server no longer takes your sign-in, so its tools fail."
	if more {
		title, body = "Sign in to "+server+" to give it more rights", "A tool of this MCP server needs rights your sign-in did not give."
	}
	_, _ = a.Surfaces.Inbox.Post(ctx, inbox.Message{
		Kind: inbox.KindInfo, Source: "system", Sender: "MCP servers", SenderKey: "system:mcp-servers",
		Title: title, Body: body + " Open Agents, models and tools in Settings and sign in there.", Push: inbox.PushFailure,
	})
}

const repairYes = "Repair"

type repairAnswerer interface {
	Answer(ctx context.Context, runID string, yes bool) (repair.Repair, error)
	Expired(ctx context.Context, runID string) error
}

func repairAnswered(in *inbox.Service, reps repairAnswerer) inbox.CallbackFunc {
	return func(ctx context.Context, r inbox.Resolution) error {
		if r.Decision == inbox.Expired {
			return reps.Expired(ctx, r.Ref)
		}
		rep, err := reps.Answer(ctx, r.Ref, r.Answer == repairYes)
		if err == nil && rep.Chat != "" {
			_ = in.SetChat(ctx, r.ItemID, rep.Chat)
		}
		return err
	}
}

// livePages reaches the pages, which are made after the tools.
type livePages struct{ a *App }

func (x livePages) Get(ctx context.Context, slug, name, query string) (pages.PageShown, error) {
	if x.a.Agents.Pages == nil {
		return pages.PageShown{}, pages.ErrNotFound
	}
	return x.a.Agents.Pages.Get(ctx, slug, name, query)
}

func (x livePages) Peek(ctx context.Context, slug, name, query string) (pages.PageShown, error) {
	if x.a.Agents.Pages == nil {
		return pages.PageShown{}, pages.ErrNotFound
	}
	return x.a.Agents.Pages.Peek(ctx, slug, name, query)
}

func (x livePages) Press(ctx context.Context, slug, name string, in pages.PagePress) (pages.PageAnswer, error) {
	if x.a.Agents.Pages == nil {
		return pages.PageAnswer{}, pages.ErrNotFound
	}
	return x.a.Agents.Pages.Press(ctx, slug, name, in)
}

// repairVerdicts reaches the repairs, which are made after the tools their chats use.
type repairVerdicts struct{ a *App }

func (x repairVerdicts) Verdict(ctx context.Context, chat string, v toolbox.RepairVerdict) error {
	reps := x.a.Agents.Repairs
	if reps == nil {
		return toolbox.ErrNoRepair
	}
	err := reps.Verdict(ctx, chat, repair.Verdict(v))
	switch {
	case errors.Is(err, repair.ErrNoRepair):
		return toolbox.ErrNoRepair
	case errors.Is(err, repair.ErrVerdict):
		return fmt.Errorf("%w: verdict must be fixed, unfixed, upstream or needs-owner, with a cause, in at most 4 KiB", toolbox.ErrArgs)
	}
	return err
}

func (x repairVerdicts) State(ctx context.Context, chat string) (toolbox.RepairState, error) {
	reps := x.a.Agents.Repairs
	if reps == nil {
		return toolbox.RepairState{}, toolbox.ErrNoRepair
	}
	it, skill, err := reps.ByChat(ctx, chat)
	if err != nil {
		return toolbox.RepairState{}, toolbox.ErrNoRepair
	}
	st := repairState(it, skill)
	st.Check = reps.Check(ctx, it.ID)
	return st, nil
}

func repairState(it repair.RepairItem, skill string) toolbox.RepairState {
	st := toolbox.RepairState{ID: it.ID, Skill: skill, Ref: it.Ref, Run: it.Run, Status: it.Status, CreatedAt: it.CreatedAt, FinishedAt: it.FinishedAt, RegressedAt: it.RegressedAt}
	if it.Verdict != nil {
		v := toolbox.RepairVerdict(*it.Verdict)
		st.Verdict = &v
	}
	return st
}

func (x repairVerdicts) Earlier(ctx context.Context, ref string) []toolbox.RepairState {
	reps := x.a.Agents.Repairs
	if reps == nil {
		return nil
	}
	skill, _, _ := strings.Cut(ref, "#")
	var out []toolbox.RepairState
	for _, it := range reps.Earlier(ctx, ref) {
		out = append(out, repairState(it, skill))
	}
	return out
}

func (x repairVerdicts) Report(ctx context.Context, weeks int) (json.RawMessage, error) {
	reps := x.a.Agents.Repairs
	if reps == nil {
		return nil, toolbox.ErrNoRepair
	}
	rows, err := reps.Tally(ctx, weeks)
	if err != nil {
		return nil, err
	}
	return json.Marshal(rows)
}

// repairReports puts the end of a repair in the Inbox. A fix that broke again asks first about taking it back.
type repairReports struct{ in *inbox.Service }

func (r repairReports) Report(ctx context.Context, rep repair.Report) {
	if rep.Regressed && rep.Apply != "" {
		_, _ = r.in.Ask(ctx, inbox.QuestionRequest{
			Asker: skillsAsker, Ref: rep.Apply, Sender: agent.CallerLabel, SenderKey: "agent:" + agent.CallerID,
			Title: rep.Title, Body: rep.Body, Details: rep.Patch, Options: []string{answerRevert, answerKeep}, TTL: cardTTL,
			Skill: rep.Skill, Chat: rep.Repair.Chat,
		})
		return
	}
	_, _ = r.in.Post(ctx, inbox.Message{
		Kind: inbox.KindInfo, Source: "agent", Sender: agent.CallerLabel, SenderKey: "agent:" + agent.CallerID,
		Title: rep.Title, Body: rep.Body, Chat: rep.Repair.Chat,
	})
}

type repairAsk struct{ in *inbox.Service }

func (r repairAsk) Ask(ctx context.Context, runID, title, body string) error {
	_, err := r.in.Ask(ctx, inbox.QuestionRequest{
		Asker: repair.Asker, Ref: runID, Sender: agent.CallerLabel, SenderKey: "agent:" + agent.CallerID,
		Title: title, Body: body, Options: []string{repairYes, "Leave it"}, TTL: 24 * time.Hour,
	})
	return err
}
