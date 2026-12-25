package home

import (
	"context"
	"strconv"
)

const builtinBy = "Popcan"

func builtin(id, icon, accent, size string, body HomeWidgetBody) HomeWidget {
	return HomeWidget{ID: id, Title: "title", Icon: icon, Accent: accent, Size: size, Tone: "plain", By: builtinBy, Builtin: true, Body: body}
}

type InboxCounts struct{ Needs, Unread int }

func InboxSource(counts func(context.Context) InboxCounts) WidgetSource {
	return SourceFunc{ID: "inbox", Fn: func(ctx context.Context) ([]HomeWidget, error) {
		c := counts(ctx)
		w := builtin("needs", "bell", "agent", "s", HomeWidgetBody{Kind: "stat", Value: strconv.Itoa(c.Needs), Caption: "caption", Args: map[string]string{"unread": strconv.Itoa(c.Unread)}, Link: "/inbox"})
		w.Tone = "tint"
		return []HomeWidget{w}, nil
	}}
}

type BackupFacts struct {
	LastFinished int64
	LastOK       bool
	Count        int
}

func BackupSource(facts func(context.Context) BackupFacts) WidgetSource {
	return SourceFunc{ID: "backups", Fn: func(ctx context.Context) ([]HomeWidget, error) {
		f := facts(ctx)
		w := builtin("last", "hard-drive", "ok", "s", HomeWidgetBody{Kind: "stat", Caption: "none", Link: "/backups"})
		w.UpdatedAt = f.LastFinished
		switch {
		case f.LastFinished == 0:
		case f.LastOK:
			w.Body.Caption, w.Body.Args = "kept", map[string]string{"count": strconv.Itoa(f.Count)}
		default:
			w.Accent, w.Body.Caption = "danger", "failed"
		}
		return []HomeWidget{w}, nil
	}}
}

type NewsFacts struct {
	Off    bool
	Title  string
	Unread int
	At     int64
}

func NewsSource(facts func(context.Context) NewsFacts) WidgetSource {
	return SourceFunc{ID: "news", Fn: func(ctx context.Context) ([]HomeWidget, error) {
		f := facts(ctx)
		if f.Off || f.Title == "" {
			return nil, nil
		}
		w := builtin("latest", "newspaper", "brand", "m", HomeWidgetBody{Kind: "text", Text: f.Title, Caption: "caption", Args: map[string]string{"unread": strconv.Itoa(f.Unread)}})
		w.UpdatedAt = f.At
		return []HomeWidget{w}, nil
	}}
}

func WalletSource(needs func(context.Context) int) WidgetSource {
	return SourceFunc{ID: "wallet", Fn: func(ctx context.Context) ([]HomeWidget, error) {
		n := needs(ctx)
		accent := "warn"
		if n == 0 {
			accent = "ok"
		}
		return []HomeWidget{builtin("needs", "wallet", accent, "s", HomeWidgetBody{Kind: "stat", Value: strconv.Itoa(n), Caption: "caption", Link: "/wallet"})}, nil
	}}
}

// PanelSource are the widgets the panel fills itself: this server and today's events.
func PanelSource() WidgetSource {
	return SourceFunc{ID: "panel", Fn: func(context.Context) ([]HomeWidget, error) {
		return []HomeWidget{
			builtin("today", "calendar", "primary", "m", HomeWidgetBody{Kind: KindPanel, Link: "/calendar"}),
			builtin("server", "hard-drive", "neutral", "m", HomeWidgetBody{Kind: KindPanel}),
		}, nil
	}}
}
