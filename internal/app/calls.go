package app

import (
	"cmp"
	"context"
	"path/filepath"
	"strconv"
	"time"

	"github.com/popcan-app/popcan/internal/calls"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/secrets/stash"
	"github.com/popcan-app/popcan/internal/signals"
	"github.com/popcan-app/popcan/internal/softphone"
	"github.com/popcan-app/popcan/internal/voice"
	"github.com/popcan-app/popcan/internal/voice/soundport"
	"github.com/popcan-app/popcan/internal/webhooks"
)

var callNotices = map[string]struct{ title, did string }{
	"missed":    {"Missed call", " called "},
	"voicemail": {"New voicemail", " left you a voicemail on "},
}

func (a *App) callNotice(ctx context.Context, n calls.Notice) {
	t, ok := callNotices[n.Kind]
	if !ok {
		return
	}
	who := cmp.Or(n.Peer, "A hidden number")
	if n.Name != "" {
		who = n.Name + " (" + n.Peer + ")"
	}
	line := "your line"
	if l, err := a.Store.Q.TelLineGet(ctx, n.Line); err == nil {
		line = cmp.Or(l.Label, l.Number, line)
	}
	_, _ = a.Surfaces.Inbox.Post(ctx, inbox.Message{Kind: inbox.KindMessage, Sender: "Calls", SenderKey: "calls:" + n.Kind, Title: t.title, Body: who + t.did + line + ".", Event: n.Call, Push: inbox.PushCall})
	if err := inbox.CloseEvents(ctx, a.Store.Q, "", time.Now()); err != nil {
		a.Log.Warn("messages about calls not closed")
	}
}

func (a *App) soundPort() *soundport.Holder {
	return soundport.NewHolder("", func(ctx context.Context) int {
		n, _ := strconv.Atoi(a.Settings.Get(ctx, calls.KeySoundPort))
		return n
	}, a.Log)
}

func (a *App) wireCalls(ctx context.Context, sound *soundport.Holder, phone voice.Phone) {
	svc := calls.New(calls.Options{
		Store: a.Store, Secrets: stash.New(a.Surfaces.Stash), Phone: phone, Softphone: softphone.New(softphone.Options{Sound: sound, Log: a.Log, MaxLegs: calls.MaxLegs}), Settings: a.Settings,
		Names: a.Surfaces.Numbers.ContactNames, Dir: filepath.Join(a.Config.DataDir, "calls"), Now: time.Now, Log: a.Log,
		Notify: a.callNotice,
		Rings: func(ctx context.Context, n calls.Notice) {
			a.Push.Ring(ctx, n.Call, cmp.Or(n.Name, n.Peer, "A hidden number"))
		},
		RingOver: a.Push.RingOver,
		WaitStopped: func(w calls.WaitStop) {
			switch {
			case a.Signals == nil:
			case w.Open:
				a.Signals.CallAwaited(w.Work)
			default:
				a.Signals.CallStopped(w.Work, !w.Settled)
			}
		},
		WaitCode: func(ctx context.Context, c calls.WaitCode) {
			if a.Signals != nil {
				a.Signals.FromCall(ctx, signals.Call{Work: c.Work, Ref: c.Ref, Line: c.Line, App: c.App, Code: c.Code})
			}
		},
		AgentsMay: a.Surfaces.Numbers.AgentsMayReadEverything,
		Written: func(ctx context.Context, w calls.Written) {
			a.emit(ctx, webhooks.EventCallTranscribed, map[string]string{"call": w.Call, "line": w.Line, "kind": w.Kind})
			a.hookCall(ctx, w)
		},
	})
	a.Settings.Subscribe(func(key, _ string) {
		switch key {
		case calls.KeyTranscribe, "agent.dailyTokenBudget":
			svc.TranscriptsChanged(context.WithoutCancel(ctx))
		}
	})
	a.Surfaces.Calls = svc
	a.Surfaces.Numbers.OnLinesGone(svc.Sweep)
	a.Surfaces.Numbers.OnDropSIP(svc.DeleteTrunk)
	calls.Register(a.API, svc, a.recentOwner)
	a.background(ctx, func(ctx context.Context) {
		svc.Run(ctx, 30*time.Second)
		if phone != nil {
			_ = phone.Close()
		}
		_ = sound.Close()
	})
}
