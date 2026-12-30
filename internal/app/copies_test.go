package app

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/capacity"
	"github.com/popcan-app/popcan/internal/codes"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/savedfiles"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/toolbox"
)

const shopCopy = shopApp + "@10"

func newCopyEnv(t *testing.T, features ...string) *signInEnv {
	t.Helper()
	e := newSignInEnv(t)
	ctx := t.Context()
	e.dev.Update(func(s *deviceapitest.State) {
		s.Features = append(s.Features, append(features, deviceapi.FeatureProfiles)...)
		s.Profiles = []deviceapi.AndroidProfile{{User: 0, Type: "owner", Name: "Owner", Running: true}, {User: 10, Type: "clone", Name: "Work", Running: true}}
		s.Notifications = nil
	})
	if err := e.a.Fleet.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.a.Fleet.Start(ctx); err != nil {
		t.Fatal(err)
	}
	e.dev = e.a.fakePhone.Device(fleet.PhoneID)
	e.until("the phone is back with its features", func() bool {
		d, err := e.a.Fleet.Get(ctx)
		return err == nil && d.Connected && d.Ready && slices.Contains(d.Features, deviceapi.FeatureProfiles)
	})
	e.set("agents.read", "all")
	return e
}

func copyNotice(key, title, text string) deviceapi.Notification {
	n := shopNotice(key, title, text)
	n.User = 10
	n.Actions = []deviceapi.NotificationAction{{Index: 0, Title: "Done"}, {Index: 1, Title: "Reply", Inputs: []deviceapi.NotificationInput{{Key: "text", FreeForm: true}}}}
	return n
}

func TestANotificationOfACopyReachesItsCopy(t *testing.T) {
	t.Parallel()
	e := newCopyEnv(t, deviceapi.FeatureNotificationUsers)
	ctx := t.Context()
	main := shopNotice("0|n", "Order 1", "For the main app")
	e.dev.Update(func(s *deviceapitest.State) {
		s.Notifications = []deviceapi.Notification{main, copyNotice("10|n", "Order 2", "For the copy, code 482913")}
	})
	b := &bridge{a: e.a, now: time.Now}
	b.resync(ctx)
	var item inbox.InboxItem
	for _, it := range notifications(t, e.a) {
		if it.App() == shopCopy {
			item = it
		} else if it.App() == shopApp && it.Sender != "Shop" {
			t.Errorf("the main app is called %q", it.Sender)
		}
	}
	if item.ID == "" || item.Sender != "Shop (Work)" {
		t.Fatalf("%+v", notifications(t, e.a))
	}
	if l, err := e.a.Surfaces.Codes.List(ctx, codes.Access{Allowed: true}); err != nil || len(l.Items) != 1 || l.Items[0].App != shopCopy || l.Items[0].Sender != "Shop (Work)" {
		t.Fatalf("%+v %v", l, err)
	}
	acts := map[string]func() error{
		"action": func() error { return e.a.Surfaces.Inbox.Act(ctx, item.ID, "Done") },
		"reply":  func() error { return e.a.Surfaces.Inbox.Reply(ctx, item.ID, "On my way") },
		"open":   func() error { return e.a.Surfaces.Inbox.Open(ctx, item.ID) },
	}
	for _, name := range []string{"action", "reply", "open"} {
		if err := acts[name](); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if l := e.dev.State().Notifications; len(l) != 1 || l[0].User != 0 {
		t.Fatalf("opened the wrong one: %+v", l)
	}
}

func TestAgentsSeeOfACopyWhatTheyMaySeeOfItsApp(t *testing.T) {
	t.Parallel()
	e := newCopyEnv(t, deviceapi.FeatureNotificationUsers)
	ctx := t.Context()
	e.dev.Update(func(s *deviceapitest.State) {
		s.Notifications = []deviceapi.Notification{copyNotice("10|n", "Order 2", "Private words 482913")}
	})
	(&bridge{a: e.a, now: time.Now}).resync(ctx)
	_, token, err := e.a.Auth.CreateAPIToken(ctx, "reader", []string{"inbox.read", "devices.read"})
	if err != nil {
		t.Fatal(err)
	}
	can := func(string) bool { return true }
	tool := func(name string, c toolbox.Caller) func() string {
		return func() string {
			res, err := e.a.Agents.Box.Call(ctx, c, name, json.RawMessage(`{}`))
			if err != nil {
				return err.Error()
			}
			return res.Text
		}
	}
	get := func(path string) func() string {
		return func() string { _, body := e.send(token, http.MethodGet, path, ""); return body }
	}
	ways := map[string]func() string{
		"notifications_recent": tool("notifications_recent", toolbox.Caller{Kind: "agent", ID: agent.CallerID, Can: can}),
		"inbox_list":           tool("inbox_list", toolbox.Caller{Kind: "token", ID: "tok", Lite: true, Can: can, Holds: can}),
		"the inbox":            get("/api/v1/inbox"), "the phone's list": get("/api/v1/device/notifications"),
	}
	for name, way := range ways {
		if got := way(); !strings.Contains(got, shopCopy) && !strings.Contains(got, `"user":10`) {
			t.Errorf("%s does not say whose copy it is: %s", name, got)
		}
	}
	e.set("a11y.excludePackages", shopApp)
	for name, way := range ways {
		if got := way(); strings.Contains(got, shopApp) {
			t.Errorf("%s tells of the copy of a kept app: %s", name, got)
		}
	}
	if e.a.readable(ctx, hooks.Notification, "", shopCopy) {
		t.Error("a hook would read the copy of a kept app")
	}
	if l, err := e.a.Surfaces.Codes.List(ctx, codes.Access{Agent: true, Allowed: true, Notifications: true, Kept: e.a.keptApps(ctx)}); err != nil || len(l.Items) != 0 {
		t.Errorf("a code of the copy of a kept app: %+v %v", l, err)
	}
}

func TestAHookOfTheMainAppLeavesItsCopyAlone(t *testing.T) {
	t.Parallel()
	e := newCopyEnv(t, deviceapi.FeatureNotificationUsers)
	ctx := t.Context()
	task := e.hookedSkill()["New order"]
	b := &bridge{a: e.a, now: time.Now}
	b.post(ctx, copyNotice("10|a", "Order 8", "Of the copy"), true)
	b.post(ctx, shopNotice("0|a", "Order 7", "Of the main app"), true)
	if r := e.ran(task.ID); string(r.Result) != `"Order 7/Of the main app"` {
		t.Fatalf("%s", r.Result)
	}
	if l, _ := e.a.Agents.Runs.List(ctx, "", task.ID, 5); len(l) != 1 {
		t.Fatalf("%d runs", len(l))
	}
	own := func(f hooks.Filter) hooks.Event {
		t.Helper()
		ev, err := arrivals{a: e.a, waits: capacity.NewSem(func() int { return 1 })}.Await(ctx, skills.CommCaller{Profile: 10}, skills.Await{Filter: f, KeepPhone: true, Timeout: time.Second, Seen: func(string) bool { return false }})
		if err != nil {
			t.Fatal(err)
		}
		return ev
	}
	if ev := own(hooks.Filter{On: hooks.Notification, App: shopApp}); ev.App != shopCopy || ev.Title != "Order 8" {
		t.Fatalf("a run in the profile got %+v", ev)
	}
}

func TestAPhoneThatDoesNotTellCopiesWorksAsBefore(t *testing.T) {
	t.Parallel()
	e := newCopyEnv(t)
	ctx := t.Context()
	n := copyNotice("10|n", "Order 2", "Of the copy")
	n.User = 0
	e.dev.Update(func(s *deviceapitest.State) { s.Notifications = []deviceapi.Notification{n} })
	(&bridge{a: e.a, now: time.Now}).resync(ctx)
	l := notifications(t, e.a)
	if len(l) != 1 || l[0].App() != shopApp || l[0].Sender != "Shop" {
		t.Fatalf("%+v", l)
	}
	if err := e.a.Surfaces.Inbox.Reply(ctx, l[0].ID, "Yes"); err != nil {
		t.Fatal(err)
	}
	if got := e.a.ownCopy(ctx, shopApp, 10); got != shopApp {
		t.Fatalf("a run in a profile would wait for %s, which never comes", got)
	}
}

func TestARemovedProfileTakesItsMutesAlong(t *testing.T) {
	t.Parallel()
	e := newCopyEnv(t, deviceapi.FeatureNotificationUsers)
	ctx := t.Context()
	if err := e.a.Surfaces.Inbox.SetAppForwarding(ctx, shopCopy, "Shop", false); err != nil {
		t.Fatal(err)
	}
	if code, body := e.send(e.owner, http.MethodDelete, "/api/v1/device/profiles/10", ""); code != http.StatusNoContent {
		t.Fatalf("%d %s", code, body)
	}
	if on, err := e.a.Surfaces.Inbox.AppForwarding(ctx, shopCopy); err != nil || !on {
		t.Fatalf("the next profile 10 starts muted: %v", err)
	}
}

func TestTheHistoryOfACopyIsItsOwn(t *testing.T) {
	t.Parallel()
	e := newCopyEnv(t, deviceapi.FeatureAppPermissions, deviceapi.FeatureAppEnabled, deviceapi.FeatureAppUsers)
	e.dev.Update(func(s *deviceapitest.State) {
		s.Packages = append(s.Packages, deviceapi.Package{Package: "com.example.copied", Users: []int{0, 10}})
	})
	base := "/api/v1/device/apps/com.example.copied"
	if code, body := e.send(e.owner, http.MethodPut, base+"/permissions/camera?user=10", `{"level":"deny"}`); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := e.send(e.owner, http.MethodPut, base+"/enabled?user=10", `{"enabled":true}`); code != http.StatusNoContent {
		t.Fatalf("%d %s", code, body)
	}
	for app, want := range map[string]int{"com.example.copied@10": 1, "com.example.copied": 1} {
		l, _, err := e.a.History.List(t.Context(), app, "", 10)
		if err != nil || len(l) != want {
			t.Errorf("%s: %+v %v", app, l, err)
		}
	}
}

func TestADeclaredLimitHoldsForACopy(t *testing.T) {
	t.Parallel()
	e := newCopyEnv(t, deviceapi.FeaturePermissionPolicy, deviceapi.FeatureAppUsers)
	ctx := t.Context()
	e.a.declared.Store(&inForce{denied: map[string][]string{shopApp: {"camera"}}})
	e.a.Workspaces.Copied(ctx, shopApp, 10)
	level := func() string {
		t.Helper()
		p, err := e.a.perms.Policy(ctx)
		if err != nil || p.Apps[shopApp]["camera"] != "deny" {
			t.Fatalf("%+v %v", p, err)
		}
		return p.Users["10"].Apps[shopApp]["camera"]
	}
	if got := level(); got != "deny" {
		t.Fatalf("the copy: %q", got)
	}
	if err := e.a.perms.Choose(ctx, shopCopy, "camera", "use", nil); err != nil {
		t.Fatal(err)
	}
	if got := level(); got != "use" {
		t.Fatalf("the owner's own choice for the copy: %q", got)
	}
}

func TestARemovedProfileTakesItsSavedFilesAlong(t *testing.T) {
	t.Parallel()
	e := newCopyEnv(t)
	ctx := t.Context()
	list := deviceapi.SavedFiles{Last: 2, Files: []deviceapi.SavedFile{
		{ID: 1, Path: "/Download/a.pdf", Package: shopApp, Kind: "print"}, {ID: 2, User: 10, Path: "/Download/a.pdf", Package: shopApp, Kind: "print"},
	}}
	if err := e.a.Saved.Hear(ctx, &list, nil, func(savedfiles.File) {}); err != nil {
		t.Fatal(err)
	}
	e.a.forgetProfile(ctx, 10)
	if l, err := e.a.Saved.List(ctx, savedfiles.Query{}); err != nil || len(l) != 1 || l[0].Profile != 0 {
		t.Errorf("%+v %v", l, err)
	}
}
