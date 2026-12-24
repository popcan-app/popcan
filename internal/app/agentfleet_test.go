package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/settings"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/webcontent"
)

type phoneCall struct{ method, as string }

type callLog struct {
	mu   sync.Mutex
	l    []phoneCall
	list []string
}

func (c *callLog) take() []phoneCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	l := c.l
	c.l = nil
	return l
}

func (c *callLog) kept() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.list
}

func keptPhone(t *testing.T, features ...string) (agentDevices, *a11ySync, *deviceapitest.Server, *callLog) {
	t.Helper()
	ad, dev := startedPhone(t)
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	y := &a11ySync{s: settings.New(st.Q, time.Now, settings.Builtin)}
	ad.kept = y.kept
	log := &callLog{}
	for _, m := range []string{"ui.tree", "ui.act", "display.screenshot", "input.tap", "input.swipe", "input.key", "display.launch", "apps.list", "logs.read", "web.pages"} {
		h := dev.Handler(m)
		dev.Handle(m, func(c *deviceapitest.Call) (any, error) {
			log.mu.Lock()
			log.l = append(log.l, phoneCall{c.Method, c.As})
			log.mu.Unlock()
			if h == nil {
				return map[string]any{}, nil
			}
			return h(c)
		})
	}
	dev.Handle("a11y.set", func(c *deviceapitest.Call) (any, error) {
		var p struct {
			ExcludePackages []string `json:"excludePackages"`
		}
		if err := json.Unmarshal(c.Params, &p); err != nil {
			return nil, err
		}
		log.mu.Lock()
		defer log.mu.Unlock()
		log.l, log.list = append(log.l, phoneCall{c.Method, c.As}), p.ExcludePackages
		return deviceapi.A11yState{Mode: "off", Packages: []string{}, ExcludePackages: p.ExcludePackages}, nil
	})
	dev.Update(func(s *deviceapitest.State) { s.Features = append(s.Features, features...) })
	return ad, y, dev, log
}

func TestCallsOfAgentsAreMarked(t *testing.T) {
	ad, _, _, log := keptPhone(t, deviceapi.FeatureA11yMode, deviceapi.FeatureAgentCalls, deviceapi.FeatureLogs, "web")
	ctx := t.Context()
	for name, call := range map[string]func() error{
		"tree":       func() error { _, err := ad.UITree(ctx, 0); return err },
		"screenshot": func() error { _, err := ad.Screenshot(ctx, 0); return err },
		"tap":        func() error { return ad.Tap(ctx, 0, 100, 300) },
		"swipe":      func() error { return ad.Swipe(ctx, 0, 100, 900, 100, 300, 200) },
		"key":        func() error { return ad.Key(ctx, 0, "home") },
		"launch":     func() error { return ad.LaunchApp(ctx, 0, "com.example.notes", 0) },
		"apps":       func() error { _, err := ad.Apps(ctx, 0); return err },
		"logs":       func() error { _, err := agentLogs{m: ad.phone()}.Read(ctx, agenttools.LogQuery{}); return err },
		"web":        func() error { _, err := webcontent.New(ad.phone()).Pages(ctx, nil); return err },
	} {
		t.Run(name, func(t *testing.T) {
			log.take()
			err := call()
			l := slices.DeleteFunc(log.take(), func(c phoneCall) bool { return c.method == "a11y.set" })
			if len(l) == 0 {
				t.Fatalf("no call reached the phone: %v", err)
			}
			for _, c := range l {
				if c.as != "agent" {
					t.Fatalf("%s came as %q", c.method, c.as)
				}
			}
		})
	}
	if err := ad.m.Do(ctx, func(c *deviceapi.Client) error { _, err := c.Apps(ctx, false); return err }); err != nil {
		t.Fatal(err)
	}
	if l := log.take(); len(l) != 1 || l[0].as != "" {
		t.Fatalf("the owner's call: %v", l)
	}
}

func TestThePhoneHasTheListBeforeAnAgentCalls(t *testing.T) {
	ad, y, _, log := keptPhone(t, deviceapi.FeatureA11yMode, deviceapi.FeatureAgentCalls)
	ctx := t.Context()
	look := func(want ...string) {
		t.Helper()
		if _, err := ad.Apps(ctx, 0); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, c := range log.take() {
			got = append(got, c.method)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if err := y.s.Set(ctx, "a11y.excludePackages", "com.example.bank"); err != nil {
		t.Fatal(err)
	}
	look("a11y.set", "apps.list")
	look("apps.list")
	if err := y.s.Set(ctx, "a11y.excludePackages", "com.example.bank,org.example.pay"); err != nil {
		t.Fatal(err)
	}
	look("a11y.set", "apps.list")
	if want := []string{"com.example.bank", "org.example.pay"}; !slices.Equal(log.kept(), want) {
		t.Fatalf("the phone has %v", log.kept())
	}
}

func TestAgentsWaitForAPhoneThatCanKeepApps(t *testing.T) {
	ad, y, dev, log := keptPhone(t, deviceapi.FeatureA11yMode)
	ctx := t.Context()
	if _, err := ad.Apps(ctx, 0); err != nil {
		t.Fatalf("with an empty list: %v", err)
	}
	if err := y.s.Set(ctx, "a11y.excludePackages", "com.example.bank"); err != nil {
		t.Fatal(err)
	}
	log.take()
	if _, err := ad.Apps(ctx, 0); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatalf("a phone that cannot tell agents apart: %v", err)
	}
	dev.Handle("a11y.set", func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "internal"} })
	if err := y.s.Set(ctx, "a11y.excludePackages", "org.example.pay"); err != nil {
		t.Fatal(err)
	}
	if _, err := ad.Apps(ctx, 0); err == nil {
		t.Fatal("called without the list on the phone")
	}
	if slices.ContainsFunc(log.take(), func(c phoneCall) bool { return c.method == "apps.list" }) {
		t.Fatal("the call reached the phone")
	}
}

func TestAKeptAppIsDenied(t *testing.T) {
	ad, _, dev, _ := keptPhone(t, deviceapi.FeatureA11yMode, deviceapi.FeatureAgentCalls, "web")
	refuse := func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "excluded"} }
	dev.Handle("ui.tree", refuse)
	dev.Handle("web.pages", refuse)
	if _, err := ad.UITree(t.Context(), 0); !errors.Is(err, agenttools.ErrKept) || !errors.Is(err, agenttools.ErrDenied) {
		t.Fatal(err)
	}
	if _, err := webcontent.New(ad.phone()).Pages(t.Context(), nil); !errors.Is(err, agenttools.ErrKept) {
		t.Fatal(err)
	}
}

func TestAKeptAppStartsNoHook(t *testing.T) {
	e := newSignInEnv(t)
	ctx := t.Context()
	task := e.hookedSkill()["New order"]
	b := &bridge{a: e.a, now: time.Now}
	if err := e.a.Settings.Set(ctx, "a11y.excludePackages", shopApp); err != nil {
		t.Fatal(err)
	}
	b.post(ctx, shopNotice("k1", "Order 7", "Private words"), true)
	if got := e.taken(task.ID); len(got) != 0 {
		t.Fatalf("a notification of a kept app reached a skill: %v", got)
	}
	if err := e.a.Settings.Set(ctx, "a11y.excludePackages", ""); err != nil {
		t.Fatal(err)
	}
	b.post(ctx, shopNotice("k2", "Order 8", "Words"), true)
	if got := e.taken(task.ID); len(got) != 1 {
		t.Fatalf("after the owner took it off the list: %v", got)
	}
}

func TestACodeOfAKeptAppIsTheOwners(t *testing.T) {
	e := newSignInEnv(t)
	ctx := t.Context()
	b := &bridge{a: e.a, now: time.Now}
	if err := e.a.Settings.Set(ctx, "mail.agentCodes", "true"); err != nil {
		t.Fatal(err)
	}
	if err := e.a.Settings.Set(ctx, "a11y.excludePackages", shopApp); err != nil {
		t.Fatal(err)
	}
	b.post(ctx, shopNotice("k1", "Shop", "Your sign-in code is 381 204"), true)
	if n, err := e.a.Store.Q.SignalCount(ctx); err != nil || n != 0 {
		t.Fatalf("%d signals of a kept app, %v", n, err)
	}
	if s := e.get(e.fullToken("mail.read", "inbox.read"), "/api/v1/codes"); !strings.Contains(s, `"items"`) || strings.Contains(s, "204") {
		t.Fatal("a token reads a code of a kept app, or no list at all")
	}
	if !strings.Contains(e.get(e.owner, "/api/v1/codes"), "204") {
		t.Fatal("the owner lacks the code")
	}
}

func TestATokenIsAnAgentAtTheAPIToo(t *testing.T) {
	e := newSignInEnv(t)
	token := e.fullToken("devices.read", "devices.write")
	log := &callLog{}
	tree := e.dev.Handler("ui.tree")
	e.dev.Handle("ui.tree", func(c *deviceapitest.Call) (any, error) {
		log.mu.Lock()
		log.l = append(log.l, phoneCall{c.Method, c.As})
		log.mu.Unlock()
		return tree(c)
	})
	for _, tc := range []struct{ who, as string }{{token, "agent"}, {e.owner, ""}} {
		log.take()
		if code, _ := e.ask(tc.who, http.MethodGet, "/api/v1/device/ui", ""); code != http.StatusOK {
			t.Fatalf("%d", code)
		}
		if l := log.take(); len(l) != 1 || l[0].as != tc.as {
			t.Fatalf("got %v, want a call as %q", l, tc.as)
		}
	}
	if err := e.a.Settings.Set(t.Context(), "a11y.excludePackages", shopApp); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"ui", "displays/0/screenshot", "displays/0/stream", "displays/0/video"} {
		if code, _ := e.ask(token, http.MethodGet, "/api/v1/device/"+path, ""); code != http.StatusForbidden {
			t.Errorf("%s for a token on a phone that cannot keep apps: %d", path, code)
		}
	}
	if code, _ := e.ask(token, http.MethodGet, "/api/v1/apps-data/"+shopApp+"/download?db=data/databases/a.db", ""); code != http.StatusForbidden {
		t.Errorf("a database of a kept app: %d", code)
	}
	if code, _ := e.ask(e.owner, http.MethodGet, "/api/v1/device/ui", ""); code != http.StatusOK {
		t.Errorf("the owner: %d", code)
	}
}
