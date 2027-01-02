package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/opened"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/tasks"
)

const openingSkill = `import { fn, hooks, signin, step, switchTo } from "popcan"
const N = ["devices", "devices.control", "notifications", "apps:com.example.shop"]
export const meta = { name: "Shop", app: "com.example.shop", needs: N }
const O = N.filter((x) => x !== "notifications")
const open = () => switchTo("com.example.shop")
export const visit = fn({ why: "Look at the shop", mutates: true, needs: O }, () => { open(); return "seen" })
export const fail = fn({ why: "Look and fail", mutates: true, needs: O }, () => { open(); throw new Error("boom") })
export const hold = fn({ why: "Look for long", mutates: true, needs: N }, () => {
  open()
  hooks.waitNotification({ app: "com.example.shop", words: "shipped" }, { timeoutMs: 20000 })
  return "shipped"
})
const code = () => step("sign in", () => signin.request({ app: "com.example.shop", fields: ["code"], reason: "To look" }))
export const wait = fn({ why: "Look after a sign-in", mutates: true, needs: O }, () => { step("open", open); code(); return "seen" })
export const waitFirst = fn({ why: "Look once signed in", mutates: true, needs: O }, () => { code(); step("open", open); return "seen" })
export const waitFail = fn({ why: "Look and fail after a sign-in", mutates: true, needs: O }, () => { step("open", open); code(); throw new Error("boom") })
`

type openedEnv struct{ *signInEnv }

func (e openedEnv) features(f func(*deviceapitest.State)) {
	e.t.Helper()
	var want []string
	e.dev.Update(func(s *deviceapitest.State) { f(s); want = slices.Clone(s.Features) })
	if err := e.a.Fleet.Restart(e.t.Context()); err != nil {
		e.t.Fatal(err)
	}
	e.knows(want)
	e.dev = e.a.fakePhone.Device(fleet.PhoneID)
}

// knows waits for a phone with these features.
func (e openedEnv) knows(want []string) {
	e.t.Helper()
	e.until("the phone is back", func() bool {
		has := false
		err := e.a.Fleet.Do(e.t.Context(), func(c *deviceapi.Client) error {
			has = !slices.ContainsFunc(want, func(f string) bool { return !c.Hello().Has(f) }) && len(c.Hello().Features) == len(want)
			return nil
		})
		return err == nil && has
	})
}

func (e openedEnv) ready() {
	e.t.Helper()
	e.until("the shop is known to be there", func() bool {
		_, err := e.a.Store.Q.GetDevicePackage(e.t.Context(), db.GetDevicePackageParams{Device: fleet.PhoneID, Package: ruledApp})
		return err == nil
	})
}

// deaf has the phone answer no question for its tasks until the returned func is called.
func (e openedEnv) deaf() (hears func()) {
	old := e.dev.Handler("tasks.list")
	e.dev.Handle("tasks.list", func(*deviceapitest.Call) (any, error) { return nil, errors.New("not now") })
	return func() { e.dev.Handle("tasks.list", old) }
}

// codes answers the sign-in of a waiting run.
func (e openedEnv) codes(run string) {
	e.t.Helper()
	l := e.a.Surfaces.SignIn.OfRun(e.t.Context(), run)
	if len(l) != 1 {
		e.t.Fatalf("%+v", l)
	}
	e.answer(l[0].ID, signin.Answer{Values: map[string]string{"code": "4711"}})
}

// lastChat is the chat of the last start of an agent task, once it has nothing to do.
func (e openedEnv) lastChat(task string) agent.Chat {
	e.t.Helper()
	got, err := e.a.Agents.Tasks.Get(e.t.Context(), task)
	if err != nil {
		e.t.Fatal(err)
	}
	return e.idle(got.LastRunID)
}

func newOpenedEnv(t *testing.T) openedEnv {
	t.Helper()
	e := openedEnv{newSignInEnv(t)}
	waitSkills(t, e.a)
	e.features(func(s *deviceapitest.State) { s.Features = append(s.Features, deviceapi.FeatureAppClose) })
	e.home()
	e.saves(nil)
	e.set("agents.read", "all")
	e.ready()
	e.passes()
	return e
}

func (e openedEnv) saves(more scripthost.Files) {
	e.t.Helper()
	files := scripthost.Files{"index.ts": openingSkill}
	maps.Copy(files, more)
	if _, err := e.a.Agents.Skills.Save(e.t.Context(), "com-example-shop", files, "x", "Agent"); err != nil {
		e.t.Fatal(err)
	}
	e.approve("com-example-shop")
}

// ownDisplay has the skill run on a display of its own instead of the main screen.
func (e openedEnv) ownDisplay() {
	e.saves(scripthost.Files{"media.ts": "import { media } from \"popcan\"\nexport const screen = media.defineMedia({ camera: \"disabled\", display: { width: 1280, height: 720, dpi: 240 } })\n"})
}

func (e openedEnv) display() int {
	e.t.Helper()
	for _, t := range e.state().Tasks {
		if t.Package == ruledApp {
			return t.Display
		}
	}
	e.t.Fatal("the app is not open")
	return 0
}

func homeTask() deviceapi.Task {
	return deviceapi.Task{TaskID: 1, Package: deviceShell, Top: deviceShell + "/.HomeActivity"}
}

func (e openedEnv) home(more ...deviceapi.Task) {
	e.dev.Update(func(s *deviceapitest.State) { s.Tasks = slices.Concat(more, []deviceapi.Task{homeTask()}) })
}

func (e openedEnv) state() (st deviceapitest.State) {
	e.dev.Update(func(s *deviceapitest.State) {
		st.Tasks, st.CloseCalls, st.Frozen = slices.Clone(s.Tasks), slices.Clone(s.CloseCalls), maps.Clone(s.Frozen)
	})
	return st
}

func (e openedEnv) isOpen(app string) bool {
	return slices.ContainsFunc(e.state().Tasks, func(t deviceapi.Task) bool { return deviceapi.FormatAppTarget(t.Package, t.User) == app })
}

func (e openedEnv) task(in tasks.Input) tasks.Task {
	e.t.Helper()
	in.Name, in.Enabled = "Shop", true
	if in.Kind == "" {
		in.Kind = tasks.KindScript
	}
	if in.Event == "" && in.Cron == "" {
		in.Event = "server-started"
	}
	task, err := e.a.Agents.Tasks.Create(e.t.Context(), auth.Principal{Kind: "owner"}, in)
	if err != nil {
		e.t.Fatal(err)
	}
	return task
}

func (e openedEnv) fires() {
	e.t.Helper()
	e.until("the task starts", func() bool { return e.a.Agents.Tasks.Fire(e.t.Context(), "server-started") == 1 })
}

// starts runs a task as its schedule does, so that a second server does not start it once more.
func (e openedEnv) starts(ref string) tasks.Task {
	e.t.Helper()
	task := e.task(tasks.Input{Ref: ref, Cron: farCron()})
	e.until("the task starts", func() bool {
		if _, err := e.a.Store.DB.ExecContext(e.t.Context(), "UPDATE tasks SET next_at = 1 WHERE id = ?", task.ID); err != nil {
			e.t.Fatal(err)
		}
		return e.a.Agents.Tasks.Tick(e.t.Context()) == 1
	})
	return task
}

func (e openedEnv) runIs(status string) runs.SkillRun {
	e.t.Helper()
	var r runs.SkillRun
	defer func() {
		if r.Status != status {
			e.t.Logf("the last run: %+v", r)
		}
	}()
	e.until("a run is "+status, func() bool {
		l, _ := e.a.Agents.Runs.List(e.t.Context(), "com-example-shop", "", 5)
		if len(l) > 0 {
			r = l[0]
		}
		return r.Status == status
	})
	return r
}

// passes does what the ticker does, often enough for a chain to be seen idle twice.
func (e openedEnv) passes() {
	for range 3 {
		e.a.syncSlots(e.t.Context())
	}
}

func (e openedEnv) closes(why string) {
	e.t.Helper()
	e.until(why, func() bool { return !e.isOpen(ruledApp) })
	if !slices.Contains(e.state().CloseCalls, ruledApp) {
		e.t.Fatal("the app is gone without having been closed")
	}
	if e.state().Frozen[ruledApp] {
		e.t.Fatal("a closed app is frozen")
	}
}

func (e openedEnv) stays(why string) {
	e.t.Helper()
	e.passes()
	if s := e.state(); !e.isOpen(ruledApp) || slices.Contains(s.CloseCalls, ruledApp) {
		e.t.Fatalf("%s: %+v, asked to close %v", why, s.Tasks, s.CloseCalls)
	}
}

func (e openedEnv) submit(req runs.Request) runs.SkillRun {
	e.t.Helper()
	r, err := e.a.Agents.Runs.Submit(e.t.Context(), req)
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

func TestAnAppAnAutomationOpenedClosesHoweverItEnds(t *testing.T) {
	t.Parallel()
	for name, own := range map[string]bool{"the main screen": false, "a display of its own": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newOpenedEnv(t)
			if own {
				e.ownDisplay()
			}
			closesHoweverItEnds(t, e, own)
		})
	}
}

func closesHoweverItEnds(t *testing.T, e openedEnv, own bool) {
	t.Helper()
	ctx := t.Context()
	for _, c := range []struct{ fn, status string }{{"visit", runs.StatusDone}, {"fail", runs.StatusFailed}, {"hold", runs.StatusCancelled}} {
		ref := "com-example-shop#" + c.fn
		for name, start := range map[string]func() (clean func()){
			"event": func() func() {
				task := e.task(tasks.Input{Ref: ref})
				e.fires()
				return func() { _ = e.a.Agents.Tasks.Delete(ctx, task.ID) }
			},
			"schedule": func() func() {
				task := e.starts(ref)
				return func() { _ = e.a.Agents.Tasks.Delete(ctx, task.ID) }
			},
			"source": func() func() {
				e.submit(runs.Request{Ref: ref, CallerLabel: "Source", Caller: skills.Caller{Kind: skills.CallerSource, ID: ref, Unattended: true}})
				return func() {}
			},
			"check": func() func() {
				e.submit(runs.Request{Ref: ref, CallerLabel: "Daily check", Caller: skills.Caller{Kind: skills.CallerCheck, ID: "svc", Unattended: true}})
				return func() {}
			},
		} {
			e.home()
			e.dev.Update(func(s *deviceapitest.State) { s.CloseCalls = nil })
			clean := start()
			if c.fn == "hold" {
				e.until("the app is open", func() bool { return e.isOpen(ruledApp) })
				if (e.display() > 0) != own {
					t.Fatalf("on display %d", e.display())
				}
				if _, err := e.a.Agents.Runs.Cancel(ctx, e.runIs(runs.StatusRunning).ID); err != nil {
					t.Fatal(name, err)
				}
			}
			e.runIs(c.status)
			if name == "source" && c.status == runs.StatusFailed {
				e.passes()
				if !e.isOpen(ruledApp) {
					t.Fatal("closed although it is tried again in minutes")
				}
				if _, err := e.a.Store.DB.ExecContext(ctx, "UPDATE module_sources SET next_at = ?", time.Now().Add(time.Hour).Unix()); err != nil {
					t.Fatal(err)
				}
				e.passes()
			}
			e.closes(name + " " + c.status + " closes its app")
			clean()
		}
	}
}

func farCron() string { return fmt.Sprintf("0 %d * * *", (time.Now().Hour()+6)%24) }

func TestAnAppSomebodyAskedForStaysOpen(t *testing.T) {
	t.Parallel()
	e := newOpenedEnv(t)
	ctx := t.Context()
	const ref = "com-example-shop#visit"
	_, token, err := e.a.Auth.CreateAPIToken(ctx, "Claude", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	client := e.mcp(token)
	for name, start := range map[string]func(){
		"the owner": func() { e.submit(runs.Request{Ref: ref, Caller: skillsOwner, CallerLabel: "You"}) },
		"a tap on a widget": func() {
			e.submit(runs.Request{Ref: ref, Caller: skills.Caller{Kind: "widget", ID: "w_1"}, CallerLabel: "Widget"})
		},
		"a program": func() {
			if res, out := e.call(client, "skills_call", map[string]any{"ref": ref}); res.IsError {
				t.Fatal(out)
			}
		},
		"Run now": func() {
			task := e.task(tasks.Input{Ref: ref})
			if _, err := e.a.Agents.Tasks.RunNow(ctx, auth.Principal{Kind: "owner"}, task.ID); err != nil {
				t.Fatal(err)
			}
		},
	} {
		e.home()
		start()
		e.until(name+" has the app open", func() bool { return e.isOpen(ruledApp) })
		e.runIs(runs.StatusDone)
		e.stays(name)
	}
}

func TestAnAppThatWasOpenBeforeStaysOpen(t *testing.T) {
	t.Parallel()
	e := newOpenedEnv(t)
	e.home(deviceapi.Task{TaskID: 2, Package: ruledApp, Top: ruledApp + "/.Main"})
	e.task(tasks.Input{Ref: "com-example-shop#visit"})
	e.fires()
	e.runIs(runs.StatusDone)
	e.stays("the app was open before")
}

func TestARunThatWaitsForTheOwnerKeepsItsApp(t *testing.T) {
	t.Parallel()
	for fn, status := range map[string]string{"wait": runs.StatusDone, "waitFail": runs.StatusFailed} {
		t.Run(fn, func(t *testing.T) {
			t.Parallel()
			e := newOpenedEnv(t)
			ref := "com-example-shop#" + fn
			e.task(tasks.Input{Ref: ref})
			e.fires()
			r := e.runIs(runs.StatusWaiting)
			e.stays("the run waits for the owner")
			l := e.a.Surfaces.SignIn.OfRun(t.Context(), r.ID)
			if len(l) != 1 {
				t.Fatalf("%+v", l)
			}
			e.answer(l[0].ID, signin.Answer{Values: map[string]string{"code": "4711"}})
			e.runIs(status)
			e.closes("the run that went on is over")
		})
	}
	t.Run("stopped", func(t *testing.T) {
		t.Parallel()
		e := newOpenedEnv(t)
		e.task(tasks.Input{Ref: "com-example-shop#wait"})
		e.fires()
		r := e.runIs(runs.StatusWaiting)
		if _, err := e.a.Agents.Runs.Cancel(t.Context(), r.ID); err != nil {
			t.Fatal(err)
		}
		e.closes("the waiting run was stopped")
	})
}

func TestAnAutomationThatLeavesItsAppOpen(t *testing.T) {
	t.Parallel()
	e := newOpenedEnv(t)
	e.ownDisplay()
	e.task(tasks.Input{Ref: "com-example-shop#visit", LeaveOpen: true})
	e.fires()
	e.runIs(runs.StatusDone)
	e.stays("the automation leaves it open")
	s := e.state()
	if s.Frozen[ruledApp] || e.display() != 0 {
		t.Fatalf("frozen %v, on %+v", s.Frozen, s.Tasks)
	}
}

func TestAPhoneThatCannotCloseFreezesUntilItCan(t *testing.T) {
	t.Parallel()
	e := newOpenedEnv(t)
	e.features(func(s *deviceapitest.State) {
		s.Features = slices.DeleteFunc(s.Features, func(f string) bool { return f == deviceapi.FeatureAppClose })
	})
	e.home()
	e.ownDisplay()
	e.ready()
	e.task(tasks.Input{Ref: "com-example-shop#visit"})
	e.fires()
	e.runIs(runs.StatusDone)
	e.stays("this image cannot close")
	e.until("it is frozen at least", func() bool { return e.state().Frozen[ruledApp] })
	open := e.state()
	e.features(func(s *deviceapitest.State) {
		s.Features, s.Kept = append(s.Features, deviceapi.FeatureAppClose), map[string]string{ruledApp: deviceapi.KeptService}
	})
	e.ready()
	e.dev.Update(func(s *deviceapitest.State) { s.Tasks, s.Frozen, s.Kept = open.Tasks, open.Frozen, nil })
	e.passes()
	e.closes("the new image can")
}

func TestAnAppDueAgainSoonOnlyRests(t *testing.T) {
	t.Parallel()
	e := newOpenedEnv(t)
	e.ownDisplay()
	ctx := t.Context()
	e.task(tasks.Input{Ref: "com-example-shop#visit"})
	other := e.task(tasks.Input{Ref: "com-example-shop#hold", Cron: farCron()})
	due := func(in time.Duration) {
		if _, err := e.a.Store.DB.ExecContext(ctx, "UPDATE tasks SET next_at = ? WHERE id = ?", time.Now().Add(in).Unix(), other.ID); err != nil {
			t.Fatal(err)
		}
	}
	due(9 * time.Minute)
	e.fires()
	e.runIs(runs.StatusDone)
	e.stays("another needs it in nine minutes")
	e.until("it is frozen", func() bool { return e.state().Frozen[ruledApp] })
	due(11 * time.Minute)
	e.passes()
	e.closes("nothing needs it soon")
}

func TestASourceDueAgainSoonKeepsItsApp(t *testing.T) {
	t.Parallel()
	e := newOpenedEnv(t)
	set := func(in time.Duration) {
		if _, err := e.a.Store.DB.ExecContext(t.Context(), "INSERT OR REPLACE INTO module_sources (skill, source, next_at) VALUES ('com-example-shop', 'visit', ?)", time.Now().Add(in).Unix()); err != nil {
			t.Fatal(err)
		}
	}
	soon := func() bool { return e.a.neededSoon(t.Context())(ruledApp, "") }
	for in, want := range map[time.Duration]bool{9 * time.Minute: true, 11 * time.Minute: false, -time.Minute: true, -time.Hour: false} {
		set(in)
		if got := soon(); got != want {
			t.Errorf("%v: %v", in, got)
		}
	}
}

func TestTheOwnerKeepsWhatTheyOpen(t *testing.T) {
	t.Parallel()
	launch := func(e openedEnv) {
		if code, body := e.send(e.owner, http.MethodPost, "/api/v1/device/apps/"+ruledApp+"/launch", `{"display":0}`); code != http.StatusOK {
			e.t.Fatal(code, body)
		}
	}
	t.Run("while it runs", func(t *testing.T) {
		t.Parallel()
		e := newOpenedEnv(t)
		e.task(tasks.Input{Ref: "com-example-shop#wait"})
		e.fires()
		r := e.runIs(runs.StatusWaiting)
		launch(e)
		if _, err := e.a.Agents.Runs.Cancel(t.Context(), r.ID); err != nil {
			t.Fatal(err)
		}
		e.stays("the owner opened it meanwhile")
	})
	t.Run("afterwards", func(t *testing.T) {
		t.Parallel()
		e := newOpenedEnv(t)
		e.dev.Update(func(s *deviceapitest.State) { s.Kept = map[string]string{ruledApp: deviceapi.KeptService} })
		e.task(tasks.Input{Ref: "com-example-shop#visit"})
		e.fires()
		e.runIs(runs.StatusDone)
		e.until("the phone was asked", func() bool { return len(e.state().CloseCalls) > 0 })
		launch(e)
		e.dev.Update(func(s *deviceapitest.State) { s.Kept, s.CloseCalls = nil, nil })
		e.stays("the owner opened it afterwards")
	})
}

func TestWhatThePhoneKeepsIsClosedLater(t *testing.T) {
	t.Parallel()
	e := newOpenedEnv(t)
	e.ownDisplay()
	e.task(tasks.Input{Ref: "com-example-shop#visit"})
	for _, why := range []string{deviceapi.KeptCall, deviceapi.KeptPlaying, deviceapi.KeptService, deviceapi.KeptFront} {
		e.home()
		e.dev.Update(func(s *deviceapitest.State) { s.Kept, s.CloseCalls = map[string]string{ruledApp: why}, nil })
		e.fires()
		e.runIs(runs.StatusDone)
		e.until("the phone was asked", func() bool { return len(e.state().CloseCalls) > 0 })
		e.passes()
		if !e.isOpen(ruledApp) || e.state().Frozen[ruledApp] {
			t.Fatalf("%s: open %v, frozen %v", why, e.isOpen(ruledApp), e.state().Frozen)
		}
		e.dev.Update(func(s *deviceapitest.State) { s.Kept = nil })
		e.passes()
		e.closes("nothing keeps it: " + why)
	}
	for _, why := range []string{deviceapi.KeptHome, deviceapi.KeptKeyboard} {
		e.home()
		e.dev.Update(func(s *deviceapitest.State) { s.Kept, s.CloseCalls = map[string]string{ruledApp: why}, nil })
		e.fires()
		e.runIs(runs.StatusDone)
		e.until("the phone was asked", func() bool { return len(e.state().CloseCalls) > 0 })
		e.until("it is forgotten", func() bool { return !e.a.Opened.Any() })
	}
}

func TestAWatchedDisplayKeepsItsApp(t *testing.T) {
	t.Parallel()
	e := newOpenedEnv(t)
	e.ownDisplay()
	e.task(tasks.Input{Ref: "com-example-shop#wait"})
	e.fires()
	r := e.runIs(runs.StatusWaiting)
	display := e.display()
	stop := e.a.Fleet.WatchDisplay(display)
	if _, err := e.a.Agents.Runs.Cancel(t.Context(), r.ID); err != nil {
		t.Fatal(err)
	}
	e.until("the phone was asked", func() bool { return len(e.state().CloseCalls) > 0 })
	e.passes()
	if !e.isOpen(ruledApp) {
		t.Fatal("closed before the owner's eyes")
	}
	stop()
	e.passes()
	e.closes("nobody looks")
}

func TestAnAppReachedThroughALinkClosesToo(t *testing.T) {
	t.Parallel()
	e := newOpenedEnv(t)
	e.ownDisplay()
	e.task(tasks.Input{Ref: "com-example-shop#wait"})
	e.fires()
	r := e.runIs(runs.StatusWaiting)
	display := e.display()
	e.dev.Update(func(s *deviceapitest.State) {
		s.Apps = append(s.Apps, deviceapi.App{Package: "com.example.notes", Label: "Notes"})
		s.Tasks = append(s.Tasks, deviceapi.Task{TaskID: 90, Display: display, Package: "com.example.notes", Top: "com.example.notes/.Main"})
	})
	if _, err := e.a.Agents.Runs.Cancel(t.Context(), r.ID); err != nil {
		t.Fatal(err)
	}
	e.closes("the run was stopped")
	e.until("what it reached through a link closes", func() bool { return !e.isOpen("com.example.notes") })
}

// again is a second server on what the first had on disk at this moment, as after a power cut, with the phone as it was.
func (e *openedEnv) again() {
	e.t.Helper()
	ctx := context.Background()
	dir := filepath.Join(e.t.TempDir(), "data")
	if err := os.CopyFS(dir, os.DirFS(e.dir)); err != nil {
		e.t.Fatal(err)
	}
	file := filepath.Join(dir, "popcan.db")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(file + suffix); err != nil && !os.IsNotExist(err) {
			e.t.Fatal(err)
		}
	}
	if _, err := e.a.Store.DB.ExecContext(ctx, "VACUUM INTO ?", file); err != nil {
		e.t.Fatal(err)
	}
	var phone deviceapitest.State
	e.dev.Update(func(s *deviceapitest.State) {
		phone = deviceapitest.State{
			Features: slices.Clone(s.Features), Apps: slices.Clone(s.Apps), Packages: slices.Clone(s.Packages),
			Tasks: slices.Clone(s.Tasks), Displays: slices.Clone(s.Displays), Frozen: maps.Clone(s.Frozen),
		}
	})
	a, err := Build(ctx, config.Config{DataDir: dir, Listen: ":0"}, file, store.NopLogger(), WithScripts(runnertest.New(e.t)), WithBackupEngine(e.engine), withQuickPhone)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { _ = a.Close() })
	if err := a.Fleet.Start(ctx); err != nil {
		e.t.Fatal(err)
	}
	old := e.signInEnv
	e.signInEnv = &signInEnv{engine: old.engine, t: old.t, a: a, dir: dir, owner: old.owner, log: old.log, wire: old.wire}
	e.dev = a.fakePhone.Device(fleet.PhoneID)
	e.features(func(s *deviceapitest.State) {
		s.Features, s.Apps, s.Packages = phone.Features, phone.Apps, phone.Packages
	})
	e.dev.Update(func(s *deviceapitest.State) {
		s.Tasks, s.Displays, s.Frozen = phone.Tasks, phone.Displays, phone.Frozen
	})
}

func TestARestartOfTheServerInTheMiddle(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		fn, status string
		before     bool
	}{
		"while it runs":            {"hold", runs.StatusRunning, false},
		"while it waits":           {"wait", runs.StatusWaiting, false},
		"with the app open before": {"hold", runs.StatusRunning, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newOpenedEnv(t)
			if c.before {
				e.home(deviceapi.Task{TaskID: 2, Package: ruledApp, Top: ruledApp + "/.Main"})
			}
			task := e.starts("com-example-shop#" + c.fn)
			e.runIs(c.status)
			e.until("the app is open", func() bool { return e.isOpen(ruledApp) })
			if _, ok := e.a.Opened.Chain(opened.Task(task.ID)); !ok {
				t.Fatal("no chain")
			}
			e.again()
			e.until("the server knows who waits", e.a.chainsKnown.Load)
			chains := e.a.Opened.Going()
			if len(chains) != 1 || chains[0].Name != opened.Task(task.ID) {
				t.Fatalf("chains after the restart: %+v", chains)
			}
			if c.fn == "wait" {
				e.stays("it still waits after the restart")
				if _, err := e.a.Agents.Runs.Cancel(t.Context(), e.runIs(runs.StatusWaiting).ID); err != nil {
					t.Fatal(err)
				}
			}
			e.passes()
			if c.before {
				e.stays("it was open before the run")
				return
			}
			e.closes("the run the restart cut off is over")
		})
	}
}

func TestThePileIsClosedOnce(t *testing.T) {
	t.Parallel()
	e := newOpenedEnv(t)
	ctx := t.Context()
	q := e.a.Store.Q
	exec := func(s string, args ...any) {
		t.Helper()
		if _, err := e.a.Store.DB.ExecContext(ctx, s, args...); err != nil {
			t.Fatal(err)
		}
	}
	apps := map[string]string{"com.pile.task": "task", "com.pile.hook": "hook", "com.pile.owner": "owner", "com.pile.paused": "task"}
	frozen := []string{"com.pile.unknown", "com.pile.task@10"}
	for app, by := range apps {
		frozen = append(frozen, app)
		exec("INSERT INTO app_events (app, action, kind, started_by, at, until) VALUES (?, 'used', 'skill', ?, 100, 100)", app, by)
	}
	exec("INSERT INTO audit (at, actor, action, target, detail) VALUES (200, 'owner', 'devices-apps-freeze', 'com.pile.paused', '200')")
	exec("DELETE FROM settings WHERE key = ?", pileSetting)
	exec("INSERT INTO app_events (app, action, kind, started_by, at, until, run) VALUES ('com.pile.waits', 'used', 'skill', 'task', 100, 100, 'run_waits')")
	exec("INSERT INTO runs (id, ref, skill, function, caller, caller_kind, device, status, steps, logs, queued_at) VALUES ('run_waits', 'com-example-shop#wait', 'com-example-shop', 'wait', 'Shop', 'task', 'phone', 'waiting', '[]', '[]', 100)")
	exec("INSERT INTO app_events (app, action, kind, started_by, at, until) VALUES (?, 'used', 'skill', 'task', 100, 100)", ruledApp)
	frozen = append(frozen, "com.pile.waits", ruledApp, "com.pile.woken")
	exec("INSERT INTO app_events (app, action, kind, started_by, at, until) VALUES ('com.pile.woken', 'used', 'skill', 'task', 100, 100)")
	for _, target := range frozen {
		if pkg, user, _ := deviceapi.ParseAppTarget(target); pkg != "com.pile.woken" {
			e.a.Slots.Frozen(pkg, user)
		}
	}
	e.a.setPile(frozen)
	e.a.chainsKnown.Store(false)
	e.a.takePile(ctx)
	if e.a.Opened.Any() {
		t.Fatal("taken before the server knows what waits")
	}
	e.a.chainsKnown.Store(true)
	e.a.takePile(ctx)
	rows, err := q.OpenedApps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range rows {
		if r.Chain != opened.Pile || r.OverAt == 0 {
			t.Fatalf("%+v", r)
		}
		got = append(got, r.App)
	}
	if !slices.Equal(got, []string{"com.pile.hook", "com.pile.task"}) {
		t.Fatalf("took %v", got)
	}
	for _, app := range got {
		e.a.Opened.Closed(ctx, app)
	}
	e.a.setPile(frozen)
	e.a.takePile(ctx)
	if e.a.Opened.Any() {
		t.Fatal("taken twice")
	}
}

func TestAnAgentTaskClosesWhatItOpened(t *testing.T) {
	t.Parallel()
	e := newOpenedEnv(t)
	m := e.model()
	opens := use("device_launch_app", map[string]any{"package": ruledApp})
	task := e.task(tasks.Input{Kind: tasks.KindAgent, Prompt: "Look at the shop"})
	last := func() agent.Chat {
		t.Helper()
		got, err := e.a.Agents.Tasks.Get(t.Context(), task.ID)
		if err != nil {
			t.Fatal(err)
		}
		return e.idle(got.LastRunID)
	}

	m.push(opens)
	e.fires()
	if c := last(); c.Status != agent.StatusIdle {
		t.Fatalf("%+v", c)
	}
	e.closes("the task is done")

	m.push(opens, use("ask_owner", map[string]any{"question": "Which size?", "options": []string{"M", "L"}}))
	e.fires()
	c := last()
	card := e.card(c.ID)
	e.dev.Update(func(s *deviceapitest.State) { s.CloseCalls = nil })
	e.stays("the chat waits for an answer")
	e.reply(card, `{"q1":"M"}`)
	e.closes("the chat went on and is over")

	e.home()
	if _, err := e.a.Agents.Tasks.RunNow(t.Context(), auth.Principal{Kind: "owner"}, task.ID); err != nil {
		t.Fatal(err)
	}
	_ = last()
	m.push(opens)
	if _, err := e.a.Agents.Agent.Send(agent.OwnerWrote(t.Context()), c.ID, "Open the shop for me"); err != nil {
		t.Fatal(err)
	}
	e.idle(c.ID)
	e.dev.Update(func(s *deviceapitest.State) { s.CloseCalls = nil })
	e.stays("the owner asked for it in the chat")
}

func TestARepairClosesWhatItOpened(t *testing.T) {
	t.Parallel()
	e := newOpenedEnv(t)
	c := agent.Chat{ID: "chat_fix", Title: "Fix", Source: agent.SourceRepair}
	ctx, done := e.a.chatWork(t.Context(), c)
	dev, _ := e.a.Agents.Devices.(agentDevices)
	if err := dev.LaunchApp(ctx, 0, ruledApp, 0); err != nil {
		t.Fatal(err)
	}
	if !e.isOpen(ruledApp) {
		t.Fatal("not open")
	}
	done()
	e.closes("the repair is over")
}

func TestOnlyTheCopyThatWasOpenedCloses(t *testing.T) {
	t.Parallel()
	e := newOpenedEnv(t)
	ctx := t.Context()
	const chain = "task:clone"
	e.home(deviceapi.Task{TaskID: 2, Package: ruledApp, Top: ruledApp + "/.Main"}, deviceapi.Task{TaskID: 3, User: 10, Display: 4, Package: ruledApp, Top: ruledApp + "/.Main"})
	e.dev.Update(func(s *deviceapitest.State) {
		i := slices.IndexFunc(s.Packages, func(p deviceapi.Package) bool { return p.Package == ruledApp })
		s.Packages[i].Users = []int{0, 10}
		s.Profiles = append(s.Profiles, deviceapi.AndroidProfile{User: 10, Name: "agent-1", Running: true})
	})
	e.a.Opened.Begin(ctx, chain, "", 4, false, func() ([]opened.Shown, error) { return []opened.Shown{{App: ruledApp}}, nil })
	e.a.Opened.Launching(ctx, chain, ruledApp)
	e.a.Opened.Launching(ctx, chain, ruledApp+"@10")
	e.a.Opened.Over(ctx, chain, nil)
	e.a.Slots.Tidy(ctx)
	if got := e.state().CloseCalls; !slices.Equal(got, []string{ruledApp + "@10"}) {
		t.Fatalf("asked to close %v", got)
	}
}

func TestPopcanAndTheBrowserAreNeverNoted(t *testing.T) {
	t.Parallel()
	e := newOpenedEnv(t)
	ctx := t.Context()
	e.a.Opened.Begin(ctx, "task:x", "", 0, false, func() ([]opened.Shown, error) { return nil, nil })
	for _, app := range []string{deviceShell, agenttools.Browser} {
		e.a.Opened.Launching(ctx, "task:x", app)
		if kept, err := (fleetProfiles{m: e.a.Fleet}).CloseApp(ctx, app, 0, nil); !errors.Is(err, slots.ErrAwake) || kept != "" {
			t.Errorf("%s: %q %v", app, kept, err)
		}
	}
	e.a.Opened.Over(ctx, "task:x", []opened.Shown{{App: deviceShell}, {App: agenttools.Browser}})
	if e.a.Opened.Any() {
		t.Fatal("noted")
	}
}

func TestWhatTheOwnerOpensByHandMeanwhileStays(t *testing.T) {
	t.Parallel()
	e := newOpenedEnv(t)
	task := e.task(tasks.Input{Ref: "com-example-shop#waitFirst"})
	e.fires()
	r := e.runIs(runs.StatusWaiting)
	e.home(deviceapi.Task{TaskID: 2, Package: ruledApp, Top: ruledApp + "/.Main"})
	e.a.Slots.Touched(0)
	e.until("it is the owner's", func() bool {
		l, err := e.a.Store.Q.AppChains(t.Context())
		return err == nil && len(l) == 1 && l[0].Chain == opened.Task(task.ID) && strings.Contains(l[0].Before, ruledApp)
	})
	e.codes(r.ID)
	e.runIs(runs.StatusDone)
	e.stays("the owner opened it before the run did")
}

func TestASkillInsideAnAgentTaskClosesItsApp(t *testing.T) {
	t.Parallel()
	e := newOpenedEnv(t)
	m := e.model()
	task := e.task(tasks.Input{Kind: tasks.KindAgent, Prompt: "Look at the shop"})
	calls := func(fn string) string { return use("skills_call", map[string]any{"ref": "com-example-shop#" + fn}) }

	m.push(calls("visit"))
	e.fires()
	e.lastChat(task.ID)
	e.runIs(runs.StatusDone)
	e.closes("the only call of the task is over")

	for name, end := range map[string]func(run string){
		"answered": func(run string) { e.codes(run); e.runIs(runs.StatusDone) },
		"stopped": func(run string) {
			if _, err := e.a.Agents.Runs.Cancel(t.Context(), run); err != nil {
				t.Fatal(err)
			}
		},
	} {
		e.home()
		m.push(calls("wait"))
		e.fires()
		r := e.runIs(runs.StatusWaiting)
		e.lastChat(task.ID)
		e.dev.Update(func(s *deviceapitest.State) { s.CloseCalls = nil })
		e.stays("the run inside waits for the owner")
		end(r.ID)
		e.closes("the run inside was " + name)
	}

	e.home()
	m.push(calls("visit"), use("ask_owner", map[string]any{"question": "Which size?", "options": []string{"M", "L"}}))
	e.fires()
	c := e.lastChat(task.ID)
	e.dev.Update(func(s *deviceapitest.State) { s.CloseCalls = nil })
	e.stays("the chat waits for an answer")
	e.reply(e.card(c.ID), `{"q1":"M"}`)
	e.closes("the chat is over")
}

func TestASkillInsideARepairClosesItsApp(t *testing.T) {
	t.Parallel()
	e := newOpenedEnv(t)
	ctx, done := e.a.chatWork(t.Context(), agent.Chat{ID: "chat_fix", Title: "Fix", Source: agent.SourceRepair})
	if _, err := e.a.Agents.Runs.Submit(ctx, runs.Request{Ref: "com-example-shop#visit", Caller: skills.Caller{Kind: "agent", ID: agent.CallerID}, CallerLabel: "Agent"}); err != nil {
		t.Fatal(err)
	}
	e.runIs(runs.StatusDone)
	e.stays("the repair goes on")
	done()
	e.closes("the repair is over")
}

func TestRunNowStaysLiveAfterAWait(t *testing.T) {
	t.Parallel()
	now := func(e openedEnv, task tasks.Task) {
		e.t.Helper()
		if _, err := e.a.Agents.Tasks.RunNow(e.t.Context(), auth.Principal{Kind: "owner"}, task.ID); err != nil {
			e.t.Fatal(err)
		}
	}
	t.Run("a skill", func(t *testing.T) {
		t.Parallel()
		e := newOpenedEnv(t)
		now(e, e.task(tasks.Input{Ref: "com-example-shop#waitFirst"}))
		e.codes(e.runIs(runs.StatusWaiting).ID)
		e.runIs(runs.StatusDone)
		e.stays("somebody pressed Run now")
	})
	t.Run("an agent", func(t *testing.T) {
		t.Parallel()
		e := newOpenedEnv(t)
		m := e.model()
		task := e.task(tasks.Input{Kind: tasks.KindAgent, Prompt: "Look at the shop"})
		m.push(use("ask_owner", map[string]any{"question": "Which size?", "options": []string{"M", "L"}}))
		now(e, task)
		c := e.lastChat(task.ID)
		m.push(use("device_launch_app", map[string]any{"package": ruledApp}))
		e.reply(e.card(c.ID), `{"q1":"M"}`)
		e.until("the app is open", func() bool { return e.isOpen(ruledApp) })
		e.idle(c.ID)
		e.stays("somebody pressed Run now")
	})
}

func TestAPhoneThatDidNotAnswerOnce(t *testing.T) {
	t.Parallel()
	t.Run("at the start", func(t *testing.T) {
		t.Parallel()
		e := newOpenedEnv(t)
		hears := e.deaf()
		e.a.Opened.Begin(t.Context(), "repair:chat_fix", "", 0, false, func() ([]opened.Shown, error) { return e.a.openTasks(t.Context()) })
		hears()
		ctx, done := e.a.chatWork(t.Context(), agent.Chat{ID: "chat_fix", Title: "Fix", Source: agent.SourceRepair})
		dev, _ := e.a.Agents.Devices.(agentDevices)
		if err := dev.LaunchApp(ctx, 0, ruledApp, 0); err != nil {
			t.Fatal(err)
		}
		done()
		e.closes("it looked again before it opened the app")
	})
	t.Run("at the end", func(t *testing.T) {
		t.Parallel()
		e := newOpenedEnv(t)
		e.ownDisplay()
		e.task(tasks.Input{Ref: "com-example-shop#wait"})
		e.fires()
		r := e.runIs(runs.StatusWaiting)
		display := e.display()
		e.dev.Update(func(s *deviceapitest.State) {
			s.Apps = append(s.Apps, deviceapi.App{Package: "com.example.notes", Label: "Notes"})
			s.Tasks = append(s.Tasks, deviceapi.Task{TaskID: 90, Display: display, Package: "com.example.notes", Top: "com.example.notes/.Main"})
		})
		hears := e.deaf()
		if _, err := e.a.Agents.Runs.Cancel(t.Context(), r.ID); err != nil {
			t.Fatal(err)
		}
		hears()
		e.passes()
		e.closes("the phone answers again")
		e.until("what it reached through a link closes", func() bool { return !e.isOpen("com.example.notes") })
	})
}

func TestTheOwnerKeepsTheAppOfANotificationTheyOpen(t *testing.T) {
	t.Parallel()
	e := newOpenedEnv(t)
	e.task(tasks.Input{Ref: "com-example-shop#wait"})
	e.fires()
	r := e.runIs(runs.StatusWaiting)
	e.dev.Update(func(s *deviceapitest.State) {
		s.Notifications = append(s.Notifications, deviceapi.Notification{Key: "0|shop|1", Package: ruledApp, ID: 1, Title: "Shipped"})
	})
	if code, body := e.send(e.owner, http.MethodPost, "/api/v1/device/notifications/"+url.PathEscape("0|shop|1")+"/open", ""); code >= 300 {
		t.Fatal(code, body)
	}
	if _, err := e.a.Agents.Runs.Cancel(t.Context(), r.ID); err != nil {
		t.Fatal(err)
	}
	e.stays("the owner opened its notification")
}

func TestWhatAnAppSaidWaitsForTheOwnerWhenItCloses(t *testing.T) {
	t.Parallel()
	e := newOpenedEnv(t)
	ctx := t.Context()
	if err := e.a.Store.Q.ServerAppCreate(ctx, db.ServerAppCreateParams{ID: "notes", Title: "Notes", State: "running"}); err != nil {
		t.Fatal(err)
	}
	e.set(serverapps.Setting, "true")
	e.task(tasks.Input{Ref: "com-example-shop#wait"})
	e.fires()
	r := e.runIs(runs.StatusWaiting)
	said := deviceapi.Notification{Key: "0|shop|7", Package: ruledApp, ID: 7, Title: "Your parcel is at the door"}
	e.dev.Update(func(s *deviceapitest.State) { s.Notifications = append(s.Notifications, said) })
	e.dev.Emit("notification.posted", said)
	if err := e.a.posts.Take(ctx, appposts.Post{App: "notes", Kind: appposts.Message, Title: "A paper is in"}); err != nil {
		t.Fatal(err)
	}
	waiting := func() (ids []string) {
		t.Helper()
		l, _, err := e.a.Surfaces.Inbox.List(ctx, inbox.FilterAll, "", 50)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range l {
			if it.Title == said.Title || it.Posts != nil {
				ids = append(ids, it.ID)
			}
		}
		return ids
	}
	e.until("both are in the Inbox", func() bool { return len(waiting()) == 2 })
	before := waiting()
	e.codes(r.ID)
	e.closes("the automation is over")
	if now := waiting(); !slices.Equal(now, before) {
		t.Fatalf("waiting before %v, after %v", before, now)
	}
	if code, body := e.send(e.owner, http.MethodPost, "/api/v1/device/apps/"+ruledApp+"/launch", `{"display":0}`); code != http.StatusOK {
		t.Fatal(code, body)
	}
	e.dev.Update(func(s *deviceapitest.State) { s.CloseCalls = nil })
	e.stays("the owner opened it after reading")
}

func TestAnOrderlyStopClosesNothingThatGoesOn(t *testing.T) {
	t.Parallel()
	for name, kind := range map[string]string{"an agent": tasks.KindAgent, "a skill": tasks.KindScript} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newOpenedEnv(t)
			starts := func() { e.fires(); e.runIs(runs.StatusRunning) }
			in := tasks.Input{Kind: kind, Ref: "com-example-shop#hold"}
			if kind == tasks.KindAgent {
				m := e.model()
				m.hold = make(chan struct{})
				m.push(use("device_launch_app", map[string]any{"package": ruledApp}))
				in = tasks.Input{Kind: kind, Prompt: "Look at the shop"}
				starts = func() { e.fires(); m.hold <- struct{}{} }
			}
			e.task(in)
			starts()
			e.until("the app is open", func() bool { return e.isOpen(ruledApp) })
			if err := e.a.Close(); err != nil {
				t.Fatal(err)
			}
			if !e.isOpen(ruledApp) || slices.Contains(e.state().CloseCalls, ruledApp) {
				t.Fatal("the stop of the server closed the app")
			}
		})
	}
}
