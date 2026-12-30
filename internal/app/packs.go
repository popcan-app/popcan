package app

import (
	"context"
	"encoding/json"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/packs"
	packsources "github.com/popcan-app/popcan/internal/packs/sources"
	"github.com/popcan-app/popcan/internal/secrets/stash"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/textcap"
)

func (a *App) wirePacks() {
	from := packsources.New(packsources.Options{
		Store: a.Store, Secrets: stash.New(a.Surfaces.Stash), Folder: filepath.Join(a.Config.DataDir, "packs"),
		Version: Version, Log: a.Log, Now: time.Now, Loopback: a.packHost,
	})
	svc := packs.New(a.packOptions(from))
	a.closers = append(a.closers, svc.Close)
	a.Agents.Skills.SetPackOrigin(svc.Origin)
	from.OnNew(svc.Withdraw)
	sharer := a.newSharer(svc, from)
	packs.Register(a.API, svc, from, sharer)
	a.packSources = from
	a.sharer.Store(sharer)
	a.packs.Store(svc)
}

func (a *App) packOptions(from packs.From) packs.Options {
	o := packs.Options{
		Store: a.Store, From: from, Code: a.Agents.Skills, Workspace: packFiles{a}, Declares: a.Agents.Skills, Phone: packPhone{a}, Runs: packRuns{a}, Server: packServer{a},
		Filled: func(ctx context.Context, slot string) bool {
			filled, err := a.Surfaces.Stash.SlotFilled(ctx, slot)
			return filled && err == nil
		},
		Agreed: func(ctx context.Context) int {
			n, _ := strconv.Atoi(a.Settings.Get(ctx, packs.SettingNotice))
			return n
		},
		Agree: func(ctx context.Context, version int) error {
			return a.Settings.Set(ctx, packs.SettingNotice, strconv.Itoa(version))
		},
		Tell: a.tellPack, Version: Version, Processor: runtime.GOARCH, Now: time.Now, Log: a.Log,
	}
	if a.Agents.Agent != nil {
		o.Chats = packChats{a}
	}
	return o
}

// servePacks goes on with what a restart cut. The phone, the engine of the apps and the scripts are only there now.
func (a *App) servePacks(ctx context.Context) {
	a.background(ctx, a.packSources.Run)
	a.background(ctx, func(ctx context.Context) {
		if a.skillsRead != nil {
			select {
			case <-a.skillsRead:
			case <-ctx.Done():
				return
			}
		}
		a.packs.Load().Resume(ctx)
	})
}

// packNewer is nil for a module no pack brought.
func (a *App) packNewer(ctx context.Context, slug string) func() bool {
	if p := a.packs.Load(); p != nil {
		return p.Breaks(ctx, slug)
	}
	return nil
}

func (a *App) tellPack(ctx context.Context, t packs.Tell) {
	if a.Surfaces.Inbox == nil {
		return
	}
	title, body := packNotice(t)
	if title == "" {
		return
	}
	if _, err := a.Surfaces.Inbox.Post(ctx, inbox.Message{
		Kind: inbox.KindInfo, Source: "system", Sender: "Ready skills", SenderKey: "packs:" + packs.Ref(t.Source, t.Pack), Title: title, Body: body, Replaces: true,
	}); err != nil {
		a.Log.Warn("the owner was not told about a pack", "pack", t.Pack, "err", err)
	}
}

func packNotice(t packs.Tell) (title, body string) {
	name, from := textcap.Quote(t.Name, 80), textcap.Quote(t.SourceName, 80)
	at := " Open it in the panel: /apps/packs/" + packs.Ref(t.Source, t.Pack)
	switch t.Kind {
	case packs.TellAsks:
		return textcap.Quote(t.By, 80) + " suggests to add " + name, "It comes from " + from + ". Nothing was added. Its page says what it can do, and you decide there." + at
	case packs.TellNewer:
		return name + " broke, and there is a newer version", "Version " + strconv.Itoa(t.Version) + " may mend it, so no agent repairs it now. You decide whether it comes." + at
	case packs.TellWithdrawn:
		return name + " was stopped", from + " took version " + strconv.Itoa(t.Version) + " back. The reason it gives: " + textcap.Quote(t.Why, 300) + ". You can let it run anyway, take it away or wait for a newer version." + at
	case packs.TellServer:
		return from + " took back " + name, "The app goes on, because stopping it could lock you out. The reason it gives: " + textcap.Quote(t.Why, 300) + ". Look whether you still want it." + at
	}
	return "", ""
}

// agentPacks is for tools, which are there before the packs are.
type agentPacks struct{ a *App }

func (p agentPacks) Find(ctx context.Context, query string) ([]packs.Found, error) {
	if s := p.a.packs.Load(); s != nil {
		return s.Find(ctx, query)
	}
	return nil, packs.ErrNotFound
}

func (p agentPacks) Offer(ctx context.Context, ref, by string) (packs.Row, error) {
	if s := p.a.packs.Load(); s != nil {
		return s.Offer(ctx, ref, by)
	}
	return packs.Row{}, packs.ErrNotFound
}

func (p agentPacks) For(ctx context.Context, app string) string {
	if s := p.a.packs.Load(); s != nil {
		return s.For(ctx, app)
	}
	return ""
}

func (p agentPacks) Prepare(ctx context.Context, slug string, by skills.Caller, label string, news *string, params map[string]json.RawMessage, runs bool) (packs.Share, error) {
	if x := p.a.sharer.Load(); x != nil {
		return x.Prepare(ctx, slug, by, label, news, params, runs)
	}
	return packs.Share{}, packs.ErrNotFound
}
