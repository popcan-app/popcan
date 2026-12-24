package app

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/calls"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/secrets/stash"
	"github.com/popcan-app/popcan/internal/softphone"
	"github.com/popcan-app/popcan/internal/voice"
	"github.com/popcan-app/popcan/internal/webhooks"
)

type softphones struct {
	mu    sync.Mutex
	media func(ctx context.Context) voice.Media
	cur   *softphone.Softphone
	key   voice.Media
	a     *App
}

func (s *softphones) Accept(ctx context.Context, offer string, prefer voice.Codec) (string, voice.PanelLeg, error) {
	m := s.media(ctx)
	s.mu.Lock()
	if s.cur == nil || m != s.key {
		s.cur, s.key = softphone.New(softphone.Options{Media: m, Log: s.a.Log}), m
	}
	cur := s.cur
	s.mu.Unlock()
	return cur.Accept(ctx, offer, prefer)
}

var callNotices = map[string]struct{ title, body string }{
	"missed":    {"Missed call", "A call to one of your lines was not answered."},
	"voicemail": {"New voicemail", "A caller left you a voicemail."},
}

func (a *App) wireCalls(ctx context.Context, phone voice.Phone) {
	soft := &softphones{a: a}
	svc := calls.New(calls.Options{
		Store: a.Store, Secrets: stash.New(a.Surfaces.Stash), Phone: phone, Softphone: soft, Settings: a.Settings,
		Names: a.Surfaces.Numbers.ContactNames, Dir: filepath.Join(a.Config.DataDir, "calls"), Now: time.Now, Log: a.Log,
		Notify: func(ctx context.Context, n calls.Notice) {
			t, ok := callNotices[n.Kind]
			if !ok {
				return
			}
			_, _ = a.Surfaces.Inbox.Post(ctx, inbox.Message{Kind: inbox.KindMessage, Sender: "Calls", SenderKey: "calls:" + n.Kind, Title: t.title, Body: t.body + " Call " + n.Call + " on line " + n.Line + "."})
		},
		AgentsMay: a.Surfaces.Numbers.AgentsMayReadEverything,
		Written: func(ctx context.Context, w calls.Written) {
			a.emit(ctx, webhooks.EventCallTranscribed, map[string]string{"call": w.Call, "line": w.Line, "kind": w.Kind})
			a.hookCall(ctx, w)
		},
	})
	soft.media = svc.WebRTCMedia
	a.Settings.Subscribe(func(key, _ string) {
		switch key {
		case calls.KeyTranscribe, "agent.dailyTokenBudget":
			svc.TranscriptsChanged(context.WithoutCancel(ctx))
		}
	})
	a.Surfaces.Calls = svc
	a.Surfaces.Numbers.OnLinesGone(svc.Sweep)
	calls.Register(a.API, svc)
	a.background(ctx, func(ctx context.Context) {
		svc.Run(ctx, 30*time.Second)
		if phone != nil {
			_ = phone.Close()
		}
	})
}
