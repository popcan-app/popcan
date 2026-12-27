package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/work"
)

func TestNoDeviceCallWithoutALease(t *testing.T) {
	t.Parallel()
	m, _ := fleetDevice(t)
	sm := slots.NewManager(nil, time.Now)
	ws := work.New(work.Options{Slots: sm})
	var traced []string
	ad := agentDevices{m: m, slots: sm, works: ws, wait: 500 * time.Millisecond, record: func(wk, kind string, data any) {
		traced = append(traced, kind+":"+data.(map[string]any)["op"].(string))
	}}
	ctx := context.Background()
	calls := map[string]func(context.Context) error{
		"tap":   func(ctx context.Context) error { return ad.Tap(ctx, 0, 1, 1) },
		"swipe": func(ctx context.Context) error { return ad.Swipe(ctx, 0, 1, 1, 2, 2, 10) },
		"key":   func(ctx context.Context) error { return ad.Key(ctx, 0, "back") },
		"text":  func(ctx context.Context) error { return ad.Text(ctx, 0, "hi") },
		"act": func(ctx context.Context) error {
			return ad.Act(ctx, 0, agenttools.Selector{Text: "Notes"}, agenttools.Action{Kind: "click"})
		},
		"launch":     func(ctx context.Context) error { return ad.LaunchApp(ctx, 0, "com.example.notes", 0) },
		"stop":       func(ctx context.Context) error { return ad.StopApp(ctx, "com.example.notes", 0) },
		"screenshot": func(ctx context.Context) error { _, err := ad.Screenshot(ctx, 0); return err },
		"tree":       func(ctx context.Context) error { _, err := ad.UITree(ctx, 0); return err },
		"logs": func(ctx context.Context) error {
			_, err := leasedLogs{inner: agentLogs{m: m}, dev: ad}.Read(ctx, agenttools.LogQuery{})
			if errors.Is(err, agenttools.ErrUnsupported) {
				return nil
			}
			return err
		},
		"web page": func(ctx context.Context) error {
			_, err := leasedWeb{inner: agenttools.WebContentOr(nil), dev: ad}.Page(ctx, 0, agenttools.PageOptions{})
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
	sm.AddDisplay(1)
	err := ad.LaunchApp(work.With(ctx, other), 1, "com.example.notes", 0)
	var q *work.Queued
	if !errors.As(err, &q) || q.HeldBy.ID != w.ID {
		t.Fatalf("a second work took an app the first holds: %v", err)
	}
	if err := ad.Text(work.With(ctx, other), 1, "x"); !errors.As(err, &q) || !slices.Contains(q.WaitingFor, "keyboard") {
		t.Fatalf("keyboard is per phone: %v", err)
	}
	ws.End(w)
	if err := ad.LaunchApp(work.With(ctx, other), 1, "com.example.notes", 0); err != nil {
		t.Fatal(err)
	}
	if got := ws.HolderOf("com.example.notes"); got != other.ID {
		t.Fatalf("flows would be tagged %q", got)
	}
}

func TestSwitchingAppsAndPastingNeedTheLease(t *testing.T) {
	t.Parallel()
	m, srv := fleetDevice(t)
	sm := slots.NewManager(nil, time.Now)
	ws := work.New(work.Options{Slots: sm})
	ad := agentDevices{m: m, slots: sm, works: ws, wait: 500 * time.Millisecond}
	ctx := context.Background()
	for name, err := range map[string]error{
		"open":   ad.Open(ctx, 0, agenttools.Open{Package: "com.example.notes"}),
		"paste":  ad.Paste(ctx, 0, "482913"),
		"atomic": ad.Atomic(ctx, true),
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
		err := ad.Open(wctx, 0, tc.open)
		if !errors.Is(err, tc.err) {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if tc.err != nil {
			continue
		}
		if top, err := ad.TopApp(wctx, 0); err != nil || top != tc.top {
			t.Fatalf("%s: top %q %v", tc.name, top, err)
		}
		if !ws.Holds(w, tc.top) {
			t.Fatalf("%s: %s is not leased", tc.name, tc.top)
		}
	}
	if !slices.Contains(srv.State().Opened, "https://shop.example.com/confirm?t=1") {
		t.Fatalf("the link was not opened: %v", srv.State().Opened)
	}
	if err := ad.Paste(wctx, 0, "482913"); err != nil {
		t.Fatal(err)
	}
	calls := slices.DeleteFunc(srv.Calls(), func(c string) bool { return !strings.HasPrefix(c, "clipboard.") && !strings.HasPrefix(c, "input.") })
	if !slices.Equal(calls, []string{"clipboard.set", "input.key", "clipboard.clear"}) || srv.State().Clipboard != "" {
		t.Fatalf("paste did not clear the clipboard: %v %q", calls, srv.State().Clipboard)
	}
	v := ws.View(w)
	if len(v.Leases) != 1 || !slices.Contains(v.Leases[0].Resources, slots.Clipboard) {
		t.Fatalf("paste did not take the clipboard: %+v", v)
	}
	if err := ad.Atomic(wctx, true); err != nil {
		t.Fatal(err)
	}
	if err := ad.Atomic(wctx, false); err != nil {
		t.Fatal(err)
	}
}

type pagelessWeb struct {
	agenttools.WebContent
}

func (pagelessWeb) Navigate(_ context.Context, _ int, page, url string) (agenttools.Navigation, error) {
	return agenttools.Navigation{ID: page, URL: url, Loaded: true}, nil
}

func (pagelessWeb) OpenBrowser(context.Context, int, ...string) (string, error) {
	return "chrome_devtools_remote/T1", nil
}

type gate map[string]bool

func (g gate) AgentsAllowed(_ context.Context, pkg string) (bool, error) { return !g[pkg], nil }
func (gate) Guarded(context.Context) (map[string]bool, error)            { return nil, nil }

func TestOnlyOpeningLeasesChromium(t *testing.T) {
	t.Parallel()
	m, _ := fleetDevice(t)
	sm := slots.NewManager(nil, time.Now)
	ws := work.New(work.Options{Slots: sm})
	ad := agentDevices{m: m, slots: sm, works: ws, wait: 500 * time.Millisecond}
	w, _ := ws.Begin(work.KindChat, "agent:builtin", "chat", 0)
	defer ws.End(w)
	ctx := work.With(context.Background(), w)
	if _, err := (leasedWeb{inner: pagelessWeb{}, dev: ad}).Navigate(ctx, 0, "", "https://shop.example.com/"); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(ws.View(w).Leases[0].Apps, agenttools.Browser) {
		t.Fatal("navigating leased Chromium")
	}
	if page, err := (leasedWeb{inner: pagelessWeb{}, dev: ad}).OpenBrowser(ctx, 0); err != nil || page != "chrome_devtools_remote/T1" {
		t.Fatal(err, page)
	}
	if !slices.Contains(ws.View(w).Leases[0].Apps, agenttools.Browser) {
		t.Fatalf("Chromium not leased: %+v", ws.View(w))
	}
	ad.policy = gate{agenttools.Browser: true}
	if _, err := (leasedWeb{inner: pagelessWeb{}, dev: ad}).OpenBrowser(ctx, 0); !errors.Is(err, agenttools.ErrDenied) || !strings.Contains(err.Error(), "may not open Chromium") {
		t.Fatal(err)
	}
}

type fetchingWeb struct {
	agenttools.WebContent
	slots []string
}

func (f *fetchingWeb) Fetch(_ context.Context, slot string, req fetch.BrowserRequest) (fetch.Response, error) {
	f.slots = append(f.slots, slot)
	return fetch.Response{Status: 200, URL: req.URL}, nil
}

func TestABrowserRequestUsesTheHeldDisplaysSignIn(t *testing.T) {
	t.Parallel()
	m, _ := fleetDevice(t)
	sm := slots.NewManager(nil, time.Now)
	sm.AddDisplay(2)
	ws := work.New(work.Options{Slots: sm})
	ad := agentDevices{m: m, slots: sm, works: ws, wait: 500 * time.Millisecond}
	inner := &fetchingWeb{}
	ask := func(ctx context.Context) error {
		_, err := leasedWeb{inner: inner, dev: ad}.Fetch(ctx, fetch.BrowserRequest{URL: "https://shop.example.com/"})
		return err
	}
	w, _ := ws.Begin(work.KindChat, "agent:builtin", "chat", 0)
	defer ws.End(w)
	ctx := work.With(t.Context(), w)
	if err := ask(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := ask(ctx); err != nil {
		t.Fatal(err)
	}
	if len(ws.View(w).Leases) != 0 {
		t.Fatal("a request took a display")
	}
	if err := ws.Acquire(ctx, w, work.Need{Display: 2, DisplaySet: true}, time.Second); err != nil {
		t.Fatal(err)
	}
	if err := ask(ctx); err != nil {
		t.Fatal(err)
	}
	if want := []string{"display_0", "display_0", "display_2"}; !slices.Equal(inner.slots, want) {
		t.Fatalf("%q", inner.slots)
	}
	ad.policy = gate{agenttools.Browser: true}
	if err := ask(ctx); !errors.Is(err, agenttools.ErrDenied) || len(inner.slots) != 3 {
		t.Fatal(err, inner.slots)
	}
}
