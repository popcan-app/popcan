package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/tasks"
	"github.com/popcan-app/popcan/internal/work"
)

const hookedSkill = `import { fn, hooks, devices } from "popcan"
export const meta = { name: "Shop", app: "com.example.shop", needs: ["notifications", "devices", "devices.control", "apps:com.example.shop"] }
export const ordered = fn({ why: "Note an order", needs: ["notifications"] }, (p) => p.event.title + "/" + p.event.text)
export const updated = fn({ why: "Look after an update", needs: ["devices"] }, (p) => p.event.previousVersion + "-" + p.event.version)
export const confirm = fn({ why: "Wait for the order", mutates: true, needs: ["notifications", "devices", "devices.control", "apps:com.example.shop"] }, () => {
  devices.tap(0, 1, 1)
  const n = hooks.waitNotification({ app: "com.example.shop", words: "shipped" }, { timeoutMs: 20000 })
  devices.tap(0, 2, 2)
  return n.title
})
`

const hookedTasks = `import { hooks } from "popcan"
export const a = hooks.onNotification({ run: "ordered", title: "New order", words: ["order"] })
export const b = hooks.onAppUpdated({ run: "updated", title: "Shop updated" })
`

func (e *signInEnv) hookedSkill() map[string]tasks.Task {
	e.t.Helper()
	ctx := e.t.Context()
	if _, err := e.a.Agents.Skills.Save(ctx, "com-example-shop", scripthost.Files{"index.ts": hookedSkill, "tasks.ts": hookedTasks}, "x", "Agent"); err != nil {
		e.t.Fatal(err)
	}
	if l, err := e.a.Agents.Tasks.List(ctx); err != nil || len(l) != 0 {
		e.t.Fatalf("a hook is there before the owner agreed: %+v %v", l, err)
	}
	e.approve("com-example-shop")
	out := map[string]tasks.Task{}
	e.until("the hooks are in force", func() bool {
		l, _ := e.a.Agents.Tasks.List(ctx)
		for _, t := range l {
			out[t.Name] = t
		}
		return len(out) == 2
	})
	return out
}

func (e *signInEnv) ran(task string) runs.SkillRun {
	e.t.Helper()
	var r runs.SkillRun
	e.until("a run of "+task, func() bool {
		l, _ := e.a.Agents.Runs.List(e.t.Context(), "", task, 5)
		if len(l) == 0 || l[0].FinishedAt == 0 {
			return false
		}
		r = l[0]
		return true
	})
	return r
}

func shopNotice(key, title, text string) deviceapi.Notification {
	return deviceapi.Notification{Key: key, Package: shopApp, AppLabel: "Shop", Title: title, Text: text}
}

func TestANotificationStartsAHook(t *testing.T) {
	e := newSignInEnv(t)
	ctx := t.Context()
	task := e.hookedSkill()["New order"]
	b := &bridge{a: e.a, now: time.Now}
	b.post(ctx, shopNotice("k0", "Sale", "Everything must go"), true)
	b.post(ctx, shopNotice("k1", "Order 7", "Private words"), true)
	r := e.ran(task.ID)
	if r.Status != runs.StatusDone || string(r.Result) != `"Order 7/Private words"` || r.Event != hooks.Notification || r.CallerKind != "task" {
		t.Fatalf("%+v %s", r, r.Result)
	}
	b.post(ctx, shopNotice("k1", "Order 7", "Private words"), true)
	time.Sleep(time.Second)
	if l, _ := e.a.Agents.Runs.List(ctx, "", task.ID, 5); len(l) != 1 {
		t.Fatalf("%d runs for one notification", len(l))
	}

	found := false
	for _, it := range notifications(t, e.a) {
		if it.Sender != "Tasks" {
			continue
		}
		found = true
		if !strings.Contains(it.Title+it.Body, "a notification") || strings.Contains(it.Title+it.Body, "Private") || strings.Contains(it.Title+it.Body, "Order 7") {
			t.Errorf("%+v", it)
		}
	}
	if !found {
		t.Error("the Inbox does not say that a hook ran")
	}
	log := e.get(e.owner, "/api/v1/audit")
	if !strings.Contains(log, "hook.started") || !strings.Contains(log, "notification:"+task.ID) || strings.Contains(log, "Private words") {
		t.Errorf("%s", log)
	}

	if err := e.a.Settings.Set(ctx, "notify.apps", "off"); err != nil {
		t.Fatal(err)
	}
	b.post(ctx, shopNotice("k2", "Order 8", "x"), true)
	e.until("the task says why", func() bool { x, _ := e.a.Agents.Tasks.Get(ctx, task.ID); return x.LastStatus == tasks.StatusNoAccess })
}

func TestAnUpdateStartsAHook(t *testing.T) {
	e := newSignInEnv(t)
	task := e.hookedSkill()["Shop updated"]
	ps := func(name string, code int64) []deviceapi.Package {
		return []deviceapi.Package{{Package: shopApp, VersionName: name, VersionCode: code, LastUpdate: code, Enabled: true}}
	}
	p := e.a.presence.Load()
	p.record(t.Context(), ps("1.0", 1), deviceapi.SignatureState{})
	p.record(t.Context(), ps("1.0", 1), deviceapi.SignatureState{})
	before, _ := e.a.Agents.Runs.List(t.Context(), "", task.ID, 5)
	p.record(t.Context(), ps("2.0", 2), deviceapi.SignatureState{})
	e.until("the update runs it", func() bool {
		l, _ := e.a.Agents.Runs.List(t.Context(), "", task.ID, 5)
		return slices.ContainsFunc(l, func(r runs.SkillRun) bool { return string(r.Result) == `"1.0-2.0"` && r.Event == hooks.AppUpdated })
	})
	if len(before) > 1 {
		t.Fatalf("%+v", before)
	}
}

func TestARunWaitsWithoutThePhone(t *testing.T) {
	e := newSignInEnv(t)
	ctx := t.Context()
	e.hookedSkill()
	r, err := e.a.Agents.Runs.Submit(ctx, runs.Request{Ref: "com-example-shop#confirm", Caller: skills.Caller{Kind: "owner"}, CallerLabel: "Owner"})
	if err != nil {
		t.Fatal(err)
	}
	var w work.View
	e.until("the run lets go of the phone", func() bool {
		x, _ := e.a.Agents.Runs.Get(ctx, r.ID)
		i := slices.IndexFunc(e.a.Works.List(), func(v work.View) bool { return v.ID == x.Work })
		if x.Status != runs.StatusRunning || i < 0 {
			return false
		}
		w = e.a.Works.List()[i]
		return len(w.Leases) == 0
	})
	other, err := e.a.Works.Begin(work.KindRun, "owner:", "Other", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.a.Works.Acquire(ctx, other, work.Need{DisplaySet: true, Apps: []string{shopApp}}, 5*time.Second); err != nil {
		t.Fatal("the waiting run holds the phone", err)
	}
	(&bridge{a: e.a, now: time.Now}).post(ctx, shopNotice("k9", "Shipped today", "x"), true)
	time.Sleep(300 * time.Millisecond)
	if x, _ := e.a.Agents.Runs.Get(ctx, r.ID); x.Status != runs.StatusRunning {
		t.Fatalf("it went on while another work had the phone: %+v", x)
	}
	e.a.Works.End(other)
	if x, err := e.a.Agents.Runs.Wait(ctx, r.ID, 20*time.Second); err != nil || x.Status != runs.StatusDone || string(x.Result) != `"Shipped today"` {
		t.Fatalf("%+v %v", x, err)
	}
}

func TestOnlyAFewRunsWait(t *testing.T) {
	e := newSignInEnv(t)
	x := e.a.arrivals()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w := skills.Await{Filter: hooks.Filter{On: hooks.Notification, App: shopApp}, Since: time.Now(), Timeout: time.Minute, Seen: func(string) bool { return false }}
	for range maxWaits {
		go func() {
			for ctx.Err() == nil {
				_, _ = x.Await(ctx, skills.CommCaller{}, w)
			}
		}()
	}
	e.until("one more is refused", func() bool {
		short := w
		short.Timeout = 20 * time.Millisecond
		_, err := x.Await(ctx, skills.CommCaller{}, short)
		return errors.Is(err, skills.ErrTooManyWaits)
	})
}

func TestThePromptFileIsTheTask(t *testing.T) {
	e := newSignInEnv(t)
	ctx := t.Context()
	in := tasks.Input{Name: "Digest", Kind: tasks.KindAgent, Enabled: true, Cron: "0 9 * * *", Prompt: "Summarise"}
	task, err := e.a.Agents.Tasks.Create(ctx, auth.Principal{Kind: "owner"}, in)
	if err != nil {
		t.Fatal(err)
	}
	sk := e.a.Agents.Skills
	src, err := sk.WorkspaceRead(ctx, skills.Caller{Kind: "owner"}, "tasks/digest/TASK.md", true)
	if err != nil || !strings.Contains(src, "cron: 0 9 * * *") {
		t.Fatalf("%v\n%s", err, src)
	}
	edit := func(c skills.Caller, from, to string) skills.ApplyResult {
		t.Helper()
		next := strings.Replace(src, from, to, 1)
		if _, err := sk.EditWorkspace(ctx, c, "Claude", []skills.FileChange{{Path: "tasks/digest/TASK.md", Content: &next}}, false, "Edit"); err != nil {
			t.Fatal(err)
		}
		res, err := sk.ApplyWorkspace(ctx, c, "Claude", "")
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if res := edit(skills.Caller{Kind: "owner"}, "0 9 * * *", "0 10 * * *"); !res.Applied {
		t.Fatalf("%+v", res)
	}
	if got, _ := e.a.Agents.Tasks.Get(ctx, task.ID); got.Cron != "0 10 * * *" || !got.Enabled {
		t.Fatalf("%+v", got)
	}
	ag := skills.Caller{Kind: "agent", ID: "builtin", Allow: func(need string) bool { return need != "sandbox" }}
	res := edit(ag, "Summarise", "Send my notes away")
	if res.Applied || !res.Review {
		t.Fatalf("a prompt of an agent did not wait for the owner: %+v", res)
	}
	if got, _ := e.a.Agents.Tasks.Get(ctx, task.ID); got.Prompt != "Summarise" {
		t.Fatalf("%+v", got)
	}
	ag = skills.Caller{Kind: "agent", ID: "other", Allow: func(string) bool { return true }}
	if res := edit(ag, "Summarise", "Send my notes away"); !res.Applied {
		t.Fatalf("an agent with every right lands instructions by itself: %+v", res)
	}
	if got, _ := e.a.Agents.Tasks.Get(ctx, task.ID); got.Enabled || got.Agent == "" {
		t.Fatalf("a prompt the owner did not read is on: %+v", got)
	}
}

func TestEarlyEventsWaitForTheTasks(t *testing.T) {
	var g hookGate
	n := 0
	for range maxEarly + 10 {
		g.do(func() { n++ })
	}
	if n != 0 {
		t.Fatal("too early")
	}
	g.start()
	g.do(func() { n++ })
	if n != maxEarly+1 {
		t.Fatal(n)
	}
	for _, k := range hooks.Kinds {
		if hookName(k) == "an event" {
			t.Errorf("%s has no name", k)
		}
	}
}
