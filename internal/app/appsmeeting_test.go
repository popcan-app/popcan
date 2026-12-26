package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/apphistory"
	"github.com/popcan-app/popcan/internal/apps"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/pagedef"
	"github.com/popcan-app/popcan/internal/pages"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/tasks"
	"github.com/popcan-app/popcan/internal/widgets"
	"github.com/popcan-app/popcan/internal/work"
)

func TestAnAppForTheOwnerOnlyStartsNoHook(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	task := e.hookedSkill()["New order"]
	b := &bridge{a: e.a, now: time.Now}
	e.rule(asks.Open, asks.Never)
	b.post(ctx, shopNotice("k1", "Order 7", "Private words"), true)
	if got := e.taken(task.ID); len(got) != 0 {
		t.Fatalf("a notification of an app agents may never use reached a skill: %v", got)
	}
	if x, _ := e.a.Agents.Tasks.Get(ctx, task.ID); x.LastStatus != tasks.StatusNoAccess {
		t.Fatalf("%+v", x)
	}
	w := skills.Await{Filter: hooks.Filter{On: hooks.Notification, App: shopApp}, Since: time.Now(), Timeout: time.Second, Seen: func(string) bool { return false }}
	if _, err := e.a.arrivals().Await(ctx, skills.CommCaller{}, w); !errors.Is(err, skills.ErrCommDenied) {
		t.Fatal("a run waits for the notifications of an app agents may never use", err)
	}
	params := mustJSON(map[string]any{"event": map[string]any{"id": "n1", "app": shopApp, "title": "Order", "text": "x"}})
	if _, err := e.a.Agents.Skills.Call(ctx, skills.Caller{Kind: "task", ID: task.ID}, "com-example-shop#ordered", params, skills.Hooks{RunID: "run_a", TaskID: task.ID, Event: "notification:n1"}); !errors.Is(err, skills.ErrCommDenied) {
		t.Fatal("the rule came while the run was queued", err)
	}
	e.rule(asks.Open, asks.Default)
	b.post(ctx, shopNotice("k2", "Order 8", "x"), true)
	if r := e.ran(task.ID); r.Status != runs.StatusDone {
		t.Fatalf("%+v", r)
	}
}

func (e *signInEnv) payPage() (press func(key string) pages.PageAnswer) {
	e.t.Helper()
	ctx := e.t.Context()
	canary := canaryFiles(strings.Replace(payingSkill, `const N = [`, `const N = ["db", "widgets", `, 1))
	delete(canary, "widgets.tsx")
	canary["pages/seen.mdx"] += "\n<Button action=\"com-example-shop#pay\" params={{ amount: 5, size: \"M\" }}>Pay</Button>\n"
	if _, err := e.a.Agents.Skills.Save(ctx, "com-example-shop", canary, "x", "Agent"); err != nil {
		e.t.Fatal(err)
	}
	e.approve("com-example-shop")
	e.a.Agents.Views.Flush(ctx)
	page, err := e.a.Agents.Pages.Get(ctx, "com-example-shop", "page_seen", "")
	if err != nil || page.Page == nil {
		e.t.Fatalf("%+v %v", page, err)
	}
	action := ""
	page.Page.Walk(func(b *pagedef.PageBlock) {
		if b.Label == "Pay" {
			action = b.Tap
		}
	})
	return func(key string) pages.PageAnswer {
		e.t.Helper()
		a, err := e.a.Agents.Pages.Press(ctx, "com-example-shop", "page_seen", pages.PagePress{Action: action, Key: strings.Repeat(key, 20)})
		if err != nil {
			e.t.Fatal(err)
		}
		return a
	}
}

func TestAButtonOfAPageFollowsTheRulesOfTheApp(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	press := e.payPage()
	e.rule(asks.Pay, asks.Never)
	if a := press("a"); a.Outcome != widgets.OutcomeRefused || a.Reason != widgets.ReasonDenied || a.Inbox != "" {
		t.Fatalf("the owner is asked for what the app's rule forbids: %+v", a)
	}
	e.rule(asks.Pay, asks.Default)
	if err := e.a.Workspaces.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	a := press("b")
	if a.Outcome != widgets.OutcomeConfirm {
		t.Fatalf("%+v", a)
	}
	if _, r := e.overview(e.owner); r.State != apps.StateAsk || len(r.Asks) != 1 || r.Asks[0].Item != a.Inbox {
		t.Fatalf("the payment of a page does not show at its app: %+v", r)
	}
	it, err := e.a.Surfaces.Inbox.Get(t.Context(), a.Inbox)
	if err != nil {
		t.Fatal(err)
	}
	e.rule(asks.Pay, asks.Never)
	if err := e.a.Surfaces.Inbox.Decide(t.Context(), it.ID, it.Nonce, inbox.AllowOnce); !errors.Is(err, inbox.ErrNotPending) {
		t.Fatal("the question is still open although the rule says never by now", err)
	}
	time.Sleep(300 * time.Millisecond)
	if e.taps() != 0 {
		t.Fatal("it paid although the rule says never by now")
	}
}

func TestTheHistorySaysWhatBeganARun(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	e.set("agents.spend", "limit")
	press := e.payPage()
	if a := press("a"); a.Outcome != widgets.OutcomeStarted {
		t.Fatalf("%+v", a)
	}
	last := func() (ev apphistory.AppEvent) {
		l, _, err := e.a.History.List(t.Context(), ruledApp, "", 1)
		if err != nil || len(l) == 0 {
			return ev
		}
		return l[0]
	}
	e.until("the page's run is in the history", func() bool {
		ev := last()
		return ev.Kind == apphistory.KindSkill && ev.Label == "com-example-shop" && ev.StartedBy == apphistory.StartedPage
	})
	w, err := e.a.Works.Begin(work.KindTask, "task:t1", "run_x", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer e.a.Works.End(w)
	for _, tc := range []struct {
		r    runs.Running
		want string
	}{
		{runs.Running{ID: "run_x", Skill: "com-example-shop", Task: "task_1", Caller: "task", Event: hooks.SMS}, apphistory.StartedHook},
		{runs.Running{ID: "run_y", Skill: "com-example-shop", Task: "task_1", Caller: "task"}, apphistory.StartedTask},
		{runs.Running{ID: "run_z", Skill: "com-example-shop", Caller: "token"}, apphistory.StartedClient},
		{runs.Running{ID: "run_w", Skill: "com-example-shop", Caller: "widget"}, apphistory.StartedWidget},
	} {
		e.a.usedApps(runs.With(work.With(t.Context(), w), tc.r), []string{ruledApp}, true)
		if ev := last(); ev.StartedBy != tc.want || ev.Run != tc.r.ID || ev.Task != tc.r.Task {
			t.Errorf("%+v", ev)
		}
	}
}

func TestARunIsNamedBeforeItActs(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	e.payingSkill()
	if err := e.a.Workspaces.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	req := runs.Request{Ref: "com-example-shop#drop", Caller: skills.Caller{Kind: "task", ID: "task_1"}, TaskID: "task_1", ForTask: "task_1", Event: hooks.Mail}
	_, _, release, err := runLeases{works: e.a.Works, skills: e.a.Agents.Skills, begun: e.a.runBegun}.Hold(t.Context(), req, "run_early")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	_, r := e.overview(e.owner)
	if r.Use == nil || r.Use.Kind != apphistory.KindSkill || r.Use.Label != "com-example-shop" || r.Use.Run != "run_early" || r.Use.Task != "task_1" || r.Use.StartedBy != apphistory.StartedHook || r.Use.Title != "" {
		t.Fatalf("%+v", r.Use)
	}
}

func TestARunWaitsForTheInstallOfItsApp(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	dev, _ := e.a.Agents.Devices.(agentDevices)
	w, err := e.a.Works.Begin(work.KindRun, "task:t", "run", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer e.a.Works.End(w)
	end := time.Now().Add(700 * time.Millisecond)
	dev.updating = func(string) bool { return time.Now().Before(end) }
	ctx := work.With(t.Context(), w)
	if err := dev.lease(ctx, 0, "tap", []string{ruledApp}, nil); !errors.Is(err, agenttools.ErrUnavailable) {
		t.Fatal("a chat is told to try again", err)
	}
	if err := dev.lease(runs.With(ctx, runs.Running{ID: "run_a", Skill: "x"}), 0, "tap", []string{ruledApp}, nil); err != nil {
		t.Fatal("the run of an app-updated hook fails while the installer ends", err)
	}
	if time.Now().Before(end) {
		t.Fatal("it did not wait")
	}
	dev.updating = func(string) bool { return true }
	short, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	if err := dev.lease(runs.With(short, runs.Running{ID: "run_b", Skill: "x"}), 0, "tap", []string{ruledApp}, nil); err == nil {
		t.Fatal("it went on")
	}
}

func TestAnInstalledUpdateRunsItsHookOnTheApp(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	newer := deviceapi.Package{Package: shopApp, VersionName: "2.0", VersionCode: 2, Signers: []string{shopCert}, Enabled: true}
	const body = "the newer shop"
	sum := sha256.Sum256([]byte(body))
	e.dev.Update(func(s *deviceapitest.State) {
		s.Packages[0].VersionName, s.Packages[0].VersionCode = "1.0", 1
		s.APKs = map[string]deviceapi.Package{hex.EncodeToString(sum[:]): newer}
	})
	if err := e.a.Fleet.WaitReady(ctx, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	e.a.presence.Load().refresh(ctx)
	e.a.syncSlots(ctx)
	files := scripthost.Files{
		"index.ts": `import { devices, fn } from "popcan"
const N = ["devices", "devices.control", "apps:com.example.shop"]
export const meta = { name: "Shop", app: "com.example.shop", needs: N }
export const updated = fn({ why: "Look after an update", mutates: true, needs: N }, (p) => { devices.tap(0, 1, 1); return p.event.previousVersion + "-" + p.event.version })
`,
		"tasks.ts": "import { hooks } from \"popcan\"\nexport const b = hooks.onAppUpdated({ run: \"updated\", title: \"Shop updated\" })\n",
	}
	if _, err := e.a.Agents.Skills.Save(ctx, "com-example-shop", files, "x", "Agent"); err != nil {
		t.Fatal(err)
	}
	e.approve("com-example-shop")
	code, out := e.send(e.owner, http.MethodPost, "/api/v1/apps/files?name=shop.apk", body)
	var f struct{ ID, Verdict string }
	if err := json.Unmarshal([]byte(out), &f); err != nil {
		t.Fatal(err, out)
	}
	if code != http.StatusOK || f.Verdict != "update" {
		t.Fatal(code, out)
	}
	if code, out := e.send(e.owner, http.MethodPost, "/api/v1/apps/files/"+f.ID+"/install", "{}"); code != http.StatusOK {
		t.Fatal(code, out)
	}
	var l []tasks.Task
	e.until("the hook is in force", func() bool { l, _ = e.a.Agents.Tasks.List(ctx); return len(l) == 1 })
	if r := e.ran(l[0].ID); r.Status != runs.StatusDone || string(r.Result) != `"1.0-2.0"` {
		t.Fatalf("%+v %s", r, r.Result)
	}
}

func TestARuleChangedDuringTheWaitForThePhoneHolds(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	dev, _ := e.a.Agents.Devices.(agentDevices)
	for name, act := range map[string]func(ctx context.Context) error{
		"launch": func(ctx context.Context) error { return dev.LaunchApp(ctx, 0, ruledApp, 0) },
		"tap":    func(ctx context.Context) error { return dev.Tap(ctx, 0, 1, 1) },
		"look":   func(ctx context.Context) error { _, err := dev.UITree(ctx, 0); return err },
	} {
		e.rule(asks.Open, asks.Default)
		holder, err := e.a.Works.Begin(work.KindRun, "owner:", "Holder", 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := e.a.Works.Acquire(t.Context(), holder, work.Need{DisplaySet: true, Apps: []string{ruledApp}}, time.Second); err != nil {
			t.Fatal(err)
		}
		w, err := e.a.Works.Begin(work.KindMCP, "token:x", "Desk client", 0)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- act(work.With(t.Context(), w)) }()
		e.until("it waits", func() bool {
			return slices.ContainsFunc(e.a.Works.List(), func(v work.View) bool { return v.ID == w.ID && v.Waiting != nil })
		})
		time.Sleep(2 * longWait)
		e.rule(asks.Open, asks.Never)
		e.a.Works.End(holder)
		if err := <-done; !errors.Is(err, agenttools.ErrDenied) {
			t.Errorf("%s: the owner closed the app while the agent waited for it: %v", name, err)
		}
		e.a.Works.End(w)
	}
}

func TestAMessageAboveItsLimitShowsAtTheApp(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	e.limit(sendlimits.SMS, "0")
	files := scripthost.Files{"index.ts": `import { fn, sms } from "popcan"
const N = ["sms.send", "apps:com.example.shop"]
export const meta = { name: "Shop", app: "com.example.shop", needs: N }
export const tell = fn({ why: "Tell Ann", mutates: true, risk: ["sends"], needs: N }, () => sms.send({ to: "+15550142", text: "Hello" }).status)
`}
	if _, err := e.a.Agents.Skills.Save(t.Context(), "com-example-shop", files, "x", "Agent"); err != nil {
		t.Fatal(err)
	}
	e.approve("com-example-shop")
	if err := e.a.Workspaces.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	r, err := e.a.Agents.Runs.Submit(t.Context(), runs.Request{Ref: "com-example-shop#tell", Caller: skills.Caller{Kind: "task", ID: "t"}, CallerLabel: "Test"})
	if err == nil {
		r, err = e.a.Agents.Runs.Wait(t.Context(), r.ID, 20*time.Second)
	}
	if err != nil || r.Status != runs.StatusWaiting {
		t.Fatalf("%+v %v", r, err)
	}
	if _, row := e.overview(e.owner); row.State != apps.StateAsk || len(row.Asks) != 1 {
		t.Fatalf("%+v", row)
	}
}

func TestTwoLooksAtThePhoneMakeNoUpdateBackwards(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	task := e.hookedSkill()["Shop updated"]
	set := func(code int64) {
		e.dev.Update(func(s *deviceapitest.State) { s.Packages[0].VersionCode, s.Packages[0].LastUpdate = code, code })
	}
	set(1)
	p := e.a.presence.Load()
	p.refresh(ctx)
	real := e.dev.Handler("packages.list")
	slow, entered := make(chan struct{}), make(chan struct{})
	first := true
	e.dev.Handle("packages.list", func(c *deviceapitest.Call) (any, error) {
		out, err := real(c)
		if first {
			first = false
			close(entered)
			<-slow
		}
		return out, err
	})
	old := make(chan struct{})
	go func() { defer close(old); p.refresh(ctx) }()
	<-entered
	set(2)
	newer := make(chan struct{})
	go func() { defer close(newer); p.refresh(ctx) }()
	select {
	case <-newer:
	case <-time.After(500 * time.Millisecond):
	}
	close(slow)
	<-old
	<-newer
	if got := e.taken(task.ID); len(got) != 1 {
		t.Fatalf("one update is %d events", len(got))
	}
}

func TestRestoredFilesWaitForAnInstall(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	back := appFilesBack{e.a.Fleet, func(string) bool { return true }}
	if err := back.RestoreApp(t.Context(), backup.BackupApp{Package: shopApp, Signers: []string{shopCert}}, root, nil); !errors.Is(err, backup.ErrAppWaits) {
		t.Fatal("files went into an app while it was being installed", err)
	}
	if slices.Contains(e.dev.Calls(), "apps.stop") {
		t.Fatal("the app was stopped")
	}
}

func TestARestoredDatabaseInstallsNothing(t *testing.T) {
	t.Parallel()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Q.AppJobAdd(t.Context(), db.AppJobAddParams{ID: "job_old", App: shopApp, Kind: "update", Signers: "[]", Permissions: "{}", KindBy: "owner", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	a := &App{Store: st}
	if err := a.endOldInstalls(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if j, err := st.Q.AppJobGet(t.Context(), "job_old"); err != nil || j.Status != "queued" {
		t.Fatalf("a plain start ends installs: %+v %v", j, err)
	}
	WithRestored(0)(a)
	if err := a.endOldInstalls(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if j, err := st.Q.AppJobGet(t.Context(), "job_old"); err != nil || j.Status != "cancelled" || j.Reason != "restored" || j.FinishedAt == 0 {
		t.Fatalf("%+v %v", j, err)
	}
}
