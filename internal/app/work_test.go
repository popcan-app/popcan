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

func TestSwitchingAppsAndPastingNeedTheLease(t *testing.T) {
	m, srv, id := fleetDevice(t)
	sm := slots.NewManager(nil, time.Now)
	ws := work.New(work.Options{Slots: sm})
	ad := agentDevices{m: m, slots: sm, works: ws, wait: 20 * time.Millisecond}
	ctx := context.Background()
	for name, err := range map[string]error{
		"open":   ad.Open(ctx, id, 0, agenttools.Open{Package: "com.example.notes"}),
		"paste":  ad.Paste(ctx, id, 0, "482913"),
		"atomic": ad.Atomic(ctx, id, true),
	} {
		if !errors.Is(err, agenttools.ErrLease) {
			t.Errorf("%s without a work: %v", name, err)
		}
	}
	w, _ := ws.Begin(work.KindRun, "owner:", "run", 0)
	defer ws.End(w)
	wctx := work.With(ctx, w)
	for _, tc := range []struct {
		name string
		open agenttools.Open
		top  string
		err  error
	}{
		{"an app", agenttools.Open{Package: "com.example.notes"}, "com.example.notes", nil},
		{"a web link opens the browser", agenttools.Open{URI: "https://shop.example.com/confirm?t=1"}, agenttools.Browser, nil},
		{"a link no app is named for", agenttools.Open{URI: "geo:0,0"}, "", agenttools.ErrInvalid},
		{"a link with spaces", agenttools.Open{URI: "https://a b"}, "", agenttools.ErrInvalid},
	} {
		err := ad.Open(wctx, id, 0, tc.open)
		if !errors.Is(err, tc.err) {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if tc.err != nil {
			continue
		}
		if top, err := ad.TopApp(wctx, id, 0); err != nil || top != tc.top {
			t.Fatalf("%s: top %q %v", tc.name, top, err)
		}
		if !ws.Holds(w, id, tc.top) {
			t.Fatalf("%s: %s is not leased", tc.name, tc.top)
		}
	}
	if !slices.Contains(srv.State().Opened, "https://shop.example.com/confirm?t=1") {
		t.Fatalf("the link was not opened: %v", srv.State().Opened)
	}
	if err := ad.Paste(wctx, id, 0, "482913"); err != nil {
		t.Fatal(err)
	}
	calls := srv.Calls()
	i := slices.Index(calls, "clipboard.set")
	if i < 0 || !slices.Equal(calls[i:i+3], []string{"clipboard.set", "input.key", "clipboard.clear"}) || srv.State().Clipboard != "" {
		t.Fatalf("paste did not clear the clipboard: %v %q", calls, srv.State().Clipboard)
	}
	v := ws.View(w)
	if len(v.Leases) != 1 || !slices.Contains(v.Leases[0].Resources, slots.Clipboard) {
		t.Fatalf("paste did not take the clipboard: %+v", v)
	}
	if err := ad.Atomic(wctx, id, true); err != nil {
		t.Fatal(err)
	}
	if err := ad.Atomic(wctx, id, false); err != nil {
		t.Fatal(err)
	}
}

type pagelessWeb struct {
	agenttools.WebContent
	pages []agenttools.WebPage
}

func (p pagelessWeb) Pages(context.Context, string, *int) ([]agenttools.WebPage, error) {
	return p.pages, nil
}

func (pagelessWeb) Navigate(_ context.Context, _ string, _ int, _, url string) (agenttools.Navigation, error) {
	return agenttools.Navigation{ID: "chrome_devtools_remote/T1", URL: url, Loaded: true, Opened: true}, nil
}

type gate map[string]bool

func (g gate) AgentsAllowed(_ context.Context, _, pkg string) (bool, error) { return !g[pkg], nil }
func (gate) Blocked(context.Context, string) (map[string]bool, error)       { return nil, nil }

func TestNavigateWithoutAPageLeasesChromium(t *testing.T) {
	m, _, id := fleetDevice(t)
	sm := slots.NewManager(nil, time.Now)
	ws := work.New(work.Options{Slots: sm})
	ad := agentDevices{m: m, slots: sm, works: ws, wait: 20 * time.Millisecond}
	w, _ := ws.Begin(work.KindChat, "agent:builtin", "chat", 0)
	defer ws.End(w)
	ctx := work.With(context.Background(), w)
	if _, err := (leasedWeb{inner: pagelessWeb{pages: []agenttools.WebPage{{ID: "x"}}}, dev: ad}).Navigate(ctx, id, 0, "", "https://shop.example.com/"); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(ws.View(w).Leases[0].Apps, agenttools.Browser) {
		t.Fatal("a display with a page leased Chromium")
	}
	if _, err := (leasedWeb{inner: pagelessWeb{}, dev: ad}).Navigate(ctx, id, 0, "", "https://shop.example.com/"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(ws.View(w).Leases[0].Apps, agenttools.Browser) {
		t.Fatalf("Chromium not leased: %+v", ws.View(w))
	}
	ad.policy = gate{agenttools.Browser: true}
	if _, err := (leasedWeb{inner: pagelessWeb{}, dev: ad}).Navigate(ctx, id, 0, "", "https://shop.example.com/"); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatal(err)
	}
}
