package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/browsersessions"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/store"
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
		"restart":    func(ctx context.Context) error { return ad.RestartApp(ctx, 0, "com.example.notes", 0) },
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

func (pagelessWeb) OpenBrowser(context.Context, int, agenttools.Session) (string, bool, error) {
	return "chrome_devtools_remote/T1", true, nil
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
	if page, _, err := (leasedWeb{inner: pagelessWeb{}, dev: ad}).OpenBrowser(ctx, 0, agenttools.Session{}); err != nil || page != "chrome_devtools_remote/T1" {
		t.Fatal(err, page)
	}
	if !slices.Contains(ws.View(w).Leases[0].Apps, agenttools.Browser) {
		t.Fatalf("Chromium not leased: %+v", ws.View(w))
	}
	ad.policy = gate{agenttools.Browser: true}
	if _, _, err := (leasedWeb{inner: pagelessWeb{}, dev: ad}).OpenBrowser(ctx, 0, agenttools.Session{}); !errors.Is(err, agenttools.ErrDenied) || !strings.Contains(err.Error(), "may not open Chromium") {
		t.Fatal(err)
	}
}

type listedWeb []agenttools.WebPage

func (l listedWeb) Pages(context.Context, *int) ([]agenttools.WebPage, error) {
	return slices.Clone(l), nil
}

func (l listedWeb) Page(context.Context, int, agenttools.PageOptions) (agenttools.Page, error) {
	return agenttools.Page{ID: l[0].ID}, nil
}

func (l listedWeb) Navigate(_ context.Context, _ int, page, _ string) (agenttools.Navigation, error) {
	return agenttools.Navigation{ID: cmp.Or(page, l[0].ID)}, nil
}

func (listedWeb) OpenBrowser(context.Context, int, agenttools.Session) (string, bool, error) {
	return "", false, agenttools.ErrUnavailable
}

type fetchingWeb struct {
	agenttools.WebContent
	sessions []string
	err      error
}

func (f *fetchingWeb) Fetch(_ context.Context, req fetch.BrowserRequest) (fetch.Response, error) {
	f.sessions = append(f.sessions, req.Session.Name)
	if f.err != nil {
		return fetch.Response{}, f.err
	}
	return fetch.Response{Status: 200, URL: req.URL}, nil
}

func TestABrowserRequestUsesTheSharedSignIn(t *testing.T) {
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
	if want := []string{"", "", ""}; !slices.Equal(inner.sessions, want) {
		t.Fatalf("%q", inner.sessions)
	}
	ad.policy = gate{agenttools.Browser: true}
	if err := ask(ctx); !errors.Is(err, agenttools.ErrDenied) || len(inner.sessions) != 3 {
		t.Fatal(err, inner.sessions)
	}
}

func TestSessionsOfTheBrowserFollowTheirWork(t *testing.T) {
	t.Parallel()
	m, dev := fleetDevice(t, deviceapi.FeatureBrowserSessions, "web")
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	sessions := browsersessions.New(browsersessions.Options{Store: st.Q, Phone: m})
	sm := slots.NewManager(nil, time.Now)
	ws := work.New(work.Options{Slots: sm, Over: sessions.End})
	var told []string
	ad := agentDevices{m: m, slots: sm, works: ws, sessions: sessions, wait: 500 * time.Millisecond, record: func(_, kind string, data any) {
		if kind == "session" {
			told = append(told, fmt.Sprint(data))
		}
	}}
	inner := &fetchingWeb{}
	ask := func(ctx context.Context, name string) error {
		_, err := leasedWeb{inner: inner, dev: ad}.Fetch(ctx, fetch.BrowserRequest{URL: "https://shop.example.com/", Session: agenttools.Session{Name: name}})
		return err
	}
	open := func(ctx context.Context, s agenttools.Session) error {
		return ad.Open(ctx, 0, agenttools.Open{URI: "https://shop.example.com/", Session: s})
	}
	w, err := ws.Begin(work.KindMCP, "token:tok_1", "Desk", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	ctx := work.With(t.Context(), w)
	if err := ask(ctx, "work"); !errors.Is(err, agenttools.ErrNotFound) || len(inner.sessions) != 0 {
		t.Fatal(err, inner.sessions)
	}
	opens := dev.Handler("browser.open")
	full := true
	dev.Handle("browser.open", func(c *deviceapitest.Call) (any, error) {
		if full {
			full = false
			return nil, &deviceapi.Error{Code: "too_many_windows"}
		}
		return opens(c)
	})
	if err := open(ctx, agenttools.Session{Name: "work", Keep: agenttools.KeepRun}); err != nil {
		t.Fatal("the windows of a run that just ended were not waited for", err)
	}
	if err := ask(ctx, "work"); err != nil {
		t.Fatal(err)
	}
	profile := inner.sessions[0]
	if tab := dev.State().Browsers[0]; profile == "" || profile == "work" || tab.Session != profile {
		t.Fatalf("%q %+v", profile, tab)
	}
	if want := []string{"map[for:page session:work]", "map[for:request session:work]"}; !slices.Equal(told, want) {
		t.Fatal(told)
	}
	l, err := sessions.List(t.Context())
	if err != nil || len(l.Sessions) != 2 || *l.Sessions[1].MadeBy != (browsersessions.MadeBy{Kind: "client", ID: "tok_1", Name: "Desk"}) {
		t.Fatalf("%+v %v", l, err)
	}
	ps := []agenttools.WebPage{{Session: profile}, {}, {Session: "s_gone"}}
	if (leasedWeb{dev: ad}).name(ctx, ps); ps[0].Session != "work" || ps[1].Session != "" || ps[2].Session != "unknown" {
		t.Fatalf("%+v", ps)
	}
	inner.WebContent = listedWeb{{ID: "mine", Session: profile}, {ID: "shared"}}
	foreign, err := ws.Begin(work.KindMCP, "token:tok_2", "Other", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		w   *work.Work
		ids []string
		err error
	}{{w, []string{"mine", "shared"}, nil}, {foreign, []string{"shared"}, agenttools.ErrDenied}} {
		in, web := work.With(t.Context(), c.w), leasedWeb{inner: inner, dev: ad}
		private, err := web.private(in)
		if err != nil || private[profile] != (c.err != nil) {
			t.Fatal(private, err)
		}
		if err := web.others(in, "mine"); !errors.Is(err, c.err) {
			t.Fatal(err)
		}
		if err := web.others(in, "shared"); err != nil {
			t.Fatal(err)
		}
		ws.Release(w)
		if p, err := web.Page(in, 0, agenttools.PageOptions{}); !errors.Is(err, c.err) || (p.ID == "mine") != (c.err == nil) {
			t.Fatal("the page the display shows", p, err)
		}
		if n, err := web.Navigate(in, 0, "", "https://shop.example.com/"); err != nil || n.ID != c.ids[0] {
			t.Fatal("navigated", n, err)
		}
		ps, err := web.Pages(in, nil)
		ws.Release(c.w)
		var ids []string
		for _, p := range ps {
			ids = append(ids, p.ID)
		}
		if err != nil || !slices.Equal(ids, c.ids) {
			t.Fatal(ids, err)
		}
	}
	inner.err = fetch.ErrNoSession
	if err := ask(ctx, "work"); !errors.Is(err, agenttools.ErrNotFound) || !strings.Contains(err.Error(), "opening a page in it makes it") {
		t.Fatal(err)
	}
	ws.End(w)
	if err := sessions.Tidy(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if _, ok := dev.State().BrowserSessions[profile]; ok {
		t.Fatal("the session outlived the lease it was made for")
	}
	if _, done, err := ad.session(ctx, agenttools.Session{Name: "late", Keep: agenttools.KeepRun}, true); err != nil {
		t.Fatal(err)
	} else {
		done(nil)
	}
	if err := sessions.Tidy(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if l, err := sessions.List(t.Context()); err != nil || len(l.Sessions) != 1 {
		t.Fatalf("a call after the end of its lease left a session: %+v %v", l, err)
	}
}

func TestARunAndAChatTurnAreScopesOfTheirOwn(t *testing.T) {
	t.Parallel()
	m, _ := fleetDevice(t, deviceapi.FeatureBrowserSessions)
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	sessions := browsersessions.New(browsersessions.Options{Store: st.Q, Phone: m})
	sm := slots.NewManager(nil, time.Now)
	a := &App{Works: work.New(work.Options{Slots: sm, Over: sessions.End}), Sessions: sessions}
	want := agenttools.Session{Name: "login", Keep: agenttools.KeepRun}
	open := func(ctx context.Context) string {
		t.Helper()
		sc, ok := browsersessions.From(ctx)
		if !ok || sc.ID == "" {
			t.Fatal("no scope")
		}
		use, done, err := sessions.Open(ctx, sc, want)
		if err != nil {
			t.Fatal(err)
		}
		done(nil)
		return use.Profile
	}
	held := func() (out []string) {
		l, err := sessions.List(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range l.Sessions {
			if !s.Shared && !s.Removing {
				out = append(out, s.MadeBy.Kind+":"+s.MadeBy.ID)
			}
		}
		slices.Sort(out)
		return out
	}
	turn, endTurn := a.chatWork(t.Context(), agent.Chat{ID: "chat_1", Title: "Orders"})
	mine := open(turn)
	w, _ := work.From(turn)
	run, _, release, err := runLeases{works: a.Works, sessions: sessions}.Hold(turn, runs.Request{Ref: "shop#orders", Work: w}, "run_1")
	if err != nil {
		t.Fatal(err)
	}
	if open(run) == mine || open(turn) != mine {
		t.Fatal("a run and the chat that started it share a session of a run")
	}
	if got := held(); !slices.Equal(got, []string{"chat:chat_1", "skill:shop"}) {
		t.Fatal(got)
	}
	release()
	if got := held(); !slices.Equal(got, []string{"chat:chat_1"}) {
		t.Fatal(got)
	}
	endTurn()
	if got := held(); len(got) != 0 {
		t.Fatal(got)
	}
	task, endTask := a.chatWork(t.Context(), agent.Chat{ID: "chat_2", Source: agent.SourceTask, TaskID: "task_1"})
	defer endTask()
	if open(task); !slices.Equal(held(), []string{"task:task_1"}) {
		t.Fatal(held())
	}
}
