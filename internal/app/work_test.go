package app

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/work"
)

func TestNoDeviceCallWithoutALease(t *testing.T) {
	m, _, id := fleetDevice(t)
	sm := slots.NewManager(nil, time.Now)
	ws := work.New(work.Options{Slots: sm})
	var traced []string
	ad := agentDevices{m: m, slots: sm, works: ws, wait: 20 * time.Millisecond, record: func(wk, kind string, data any) {
		traced = append(traced, kind+":"+data.(map[string]any)["op"].(string))
	}}
	ctx := context.Background()
	calls := map[string]func(context.Context) error{
		"tap":   func(ctx context.Context) error { return ad.Tap(ctx, id, 0, 1, 1) },
		"swipe": func(ctx context.Context) error { return ad.Swipe(ctx, id, 0, 1, 1, 2, 2, 10) },
		"key":   func(ctx context.Context) error { return ad.Key(ctx, id, 0, "back") },
		"text":  func(ctx context.Context) error { return ad.Text(ctx, id, 0, "hi") },
		"act": func(ctx context.Context) error {
			return ad.Act(ctx, id, 0, agenttools.Selector{Text: "Notes"}, agenttools.Action{Kind: "click"})
		},
		"launch":     func(ctx context.Context) error { return ad.LaunchApp(ctx, id, 0, "com.example.notes") },
		"stop":       func(ctx context.Context) error { return ad.StopApp(ctx, id, "com.example.notes") },
		"screenshot": func(ctx context.Context) error { _, err := ad.Screenshot(ctx, id, 0); return err },
		"tree":       func(ctx context.Context) error { _, err := ad.UITree(ctx, id, 0); return err },
		"logs": func(ctx context.Context) error {
			_, err := leasedLogs{inner: agentLogs{m: m}, dev: ad}.Read(ctx, id, agenttools.LogQuery{})
			if errors.Is(err, agenttools.ErrUnsupported) {
				return nil
			}
			return err
		},
		"web page": func(ctx context.Context) error {
			_, err := leasedWeb{inner: agenttools.WebContentOr(nil), dev: ad}.Page(ctx, id, 0, agenttools.PageOptions{})
			if errors.Is(err, agenttools.ErrUnavailable) {
				return nil
			}
			return err
		},
	}
	for name, f := range calls {
		if err := f(ctx); !errors.Is(err, agenttools.ErrLease) || !errors.Is(err, work.ErrNoLease) {
			t.Errorf("%s without a work: %v", name, err)
		}
	}
	w, _ := ws.Begin(work.KindChat, "agent:builtin", "chat", 0)
	wctx := work.With(ctx, w)
	for name, f := range calls {
		if err := f(wctx); err != nil {
			t.Errorf("%s with a work: %v", name, err)
		}
	}
	v := ws.View(w)
	if len(v.Leases) != 1 || v.Leases[0].Resources[0] != slots.Keyboard {
		t.Fatalf("text did not take the keyboard: %+v", v)
	}
	for _, a := range v.Leases[0].Apps {
		if a == deviceShell {
			t.Fatal("the device shell was leased")
		}
	}
	if len(traced) == 0 {
		t.Fatal("actions not traced")
	}

	other, _ := ws.Begin(work.KindRun, "owner:", "run", 0)
	sm.AddDisplay(id, 1)
	err := ad.LaunchApp(work.With(ctx, other), id, 1, "com.example.notes")
	var q *work.Queued
	if !errors.As(err, &q) || q.HeldBy.ID != w.ID {
		t.Fatalf("a second work took an app the first holds: %v", err)
	}
	if err := ad.Text(work.With(ctx, other), id, 1, "x"); !errors.As(err, &q) || !slices.Contains(q.WaitingFor, "keyboard") {
		t.Fatalf("keyboard is per device: %v", err)
	}
	ws.End(w)
	if err := ad.LaunchApp(work.With(ctx, other), id, 1, "com.example.notes"); err != nil {
		t.Fatal(err)
	}
	if got := ws.HolderOf(id, "com.example.notes"); got != other.ID {
		t.Fatalf("flows would be tagged %q", got)
	}
}
