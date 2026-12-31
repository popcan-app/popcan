package app

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/admin"
	"github.com/popcan-app/popcan/internal/audit"
	"github.com/popcan-app/popcan/internal/housekeeping"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/notify"
	"github.com/popcan-app/popcan/internal/settings"
)

const (
	digestEvery  = 5 * time.Minute
	webhookEvery = 15 * time.Second
)

var panelPrefs = []string{
	"agent.enabled", "agents.work",
	"a11y.captions", "a11y.contrast", "a11y.density", "a11y.forwardTab", "a11y.fullResolution", "a11y.keys.back", "a11y.keys.home", "a11y.keys.notifications",
	"a11y.keys.recents", "a11y.keys.view", "a11y.mode", "a11y.reading", "a11y.recognize", "a11y.reduceMotion", "a11y.releaseKey", "a11y.view", "a11y.visualAlerts",
	"appearance.blur", "appearance.glass", "appearance.sidebarWidth",
	"develop.bottom", "develop.panelHeight", "develop.panelOpen", "develop.side", "develop.sideWidth",
	"panel.language", "panel.openOn", "panel.pinned", "panel.shortcuts", "panel.timeFormat", "panel.weekStart", "server.timeZone",
	"voice.endOfSpeechMs", "voice.intent", "voice.keys.stop", "voice.keys.talk", "voice.mode", "voice.noiseSuppression", "voice.speakReplies",
}

type serverPolicy struct{ s *settings.Store }

func days(s *settings.Store, ctx context.Context, key string) time.Duration {
	n, err := strconv.Atoi(s.Get(ctx, key))
	if err != nil || n <= 0 {
		return 0
	}
	return time.Duration(n) * 24 * time.Hour
}

func (p serverPolicy) SessionTTL(ctx context.Context) time.Duration {
	return days(p.s, ctx, "security.sessionDays")
}

func (p serverPolicy) TokenMaxAge(ctx context.Context) time.Duration {
	return days(p.s, ctx, "access.tokenMaxDays")
}

type intValues struct{ s *settings.Store }

func (v intValues) Int(ctx context.Context, key string) int { return v.s.Int(ctx, key) }

func (a *App) wireServer(ctx context.Context) {
	now := time.Now
	a.Auth.SetPolicy(serverPolicy{a.Settings})
	signer, err := audit.OpenSigner(ctx, a.Store.Q, now)
	if err != nil {
		a.Log.Warn("audit signer unavailable", "error", err)
	}
	a.Audit = audit.New(a.Store.Q, now, signer)
	audit.Register(a.API, a.Audit)
	a.Notify = notify.New(a.Settings, func(ctx context.Context, f notify.Failure) error {
		_, err := a.Surfaces.Inbox.Post(ctx, inbox.Message{Kind: inbox.KindInfo, Source: "system", Sender: f.Sender, SenderKey: "system:" + strings.ToLower(f.Sender), Title: f.Title, Body: f.Body, Push: inbox.PushFailure})
		return err
	}, now)
	a.background(ctx, func(ctx context.Context) {
		t := time.NewTicker(digestEvery)
		defer t.Stop()
		for {
			_ = a.Notify.Tick(ctx)
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	})
	a.wireUpkeep()
	a.wireCapacity(ctx)
	a.Housekeeping = housekeeping.New(housekeeping.Options{Q: a.Store.Q, DataDir: a.Config.DataDir, Values: intValues{a.Settings}, Audit: a.Audit, Now: now, OldTraces: a.shedTraces, PastCalls: a.shedCalls})
	housekeeping.Register(a.API, a.Housekeeping)
}

func (a *App) startHousekeeping(ctx context.Context) {
	if !scheduledUpkeep {
		return
	}
	a.background(ctx, func(ctx context.Context) {
		a.Housekeeping.Run(ctx, relieveEvery, func(ctx context.Context) {
			if freed, err := a.Housekeeping.Relieve(ctx); err != nil {
				a.Log.Warn("housekeeping failed", "error", err)
			} else if freed > 0 {
				a.Log.Info("housekeeping freed space", "bytes", freed)
			}
		})
	})
}

func (a *App) emit(ctx context.Context, event string, data map[string]string) {
	if err := a.Surfaces.Webhooks.Emit(ctx, event, data); err != nil {
		a.Log.Warn("webhook event dropped", "event", event, "error", err)
	}
}

func (a *App) wireServerLate(ctx context.Context) error {
	tasks := a.Agents.Tasks
	if err := tasks.SetLocation(ctx, a.Settings.Location(ctx)); err != nil {
		return err
	}
	a.Settings.Subscribe(func(key, _ string) {
		if key == "server.timeZone" || strings.HasPrefix(key, "upkeep.") {
			bg := context.WithoutCancel(ctx)
			if err := tasks.SetLocation(bg, a.Settings.Location(bg)); err != nil {
				a.Log.Warn("rescheduling tasks failed", "error", err)
			}
		}
	})
	return nil
}

func (a *App) forgetAgents(ctx context.Context) (admin.Forgotten, error) {
	var f admin.Forgotten
	ag := a.Agents
	if ag.Agent != nil {
		chats, err := ag.Agent.List(ctx, 0)
		if err != nil {
			return f, err
		}
		for _, c := range chats {
			if ag.Agent.Delete(ctx, c.ID) == nil {
				f.Chats++
			}
		}
		if err := ag.Agent.ForgetUploads(ctx); err != nil {
			return f, err
		}
	}
	if ag.External != nil {
		if err := ag.External.Forget(ctx); err != nil {
			return f, err
		}
	}
	if ag.Data != nil {
		owners, err := ag.Data.Owners()
		if err != nil {
			return f, err
		}
		for _, o := range owners {
			if o.Owner.Kind == "agent" && ag.Data.Reset(o.Owner) == nil {
				f.Stores++
			}
		}
	}
	n, err := a.Store.Q.ClearRunArtifacts(ctx, 0)
	if err != nil {
		return f, err
	}
	f.Artifacts = n
	n, err = a.Store.Q.ForgetSkillArtifacts(ctx)
	f.Artifacts += n
	return f, err
}
