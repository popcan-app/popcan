package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/numbers"
	"github.com/popcan-app/popcan/internal/pagedef"
	"github.com/popcan-app/popcan/internal/pages"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/tasks"
	"github.com/popcan-app/popcan/internal/widgets"
)

const answeringSkill = `import { fn, mail, sms } from "popcan"
export const meta = { name: "Answers", needs: ["sms", "sms.send", "mail", "mail.send"] }
export const reply = fn({ why: "Answer an SMS", mutates: true, risk: ["sends"], needs: ["sms", "sms.send"] }, (p) => {
  sms.send({ to: p.event.from, text: "Got " + p.event.text })
  return p.event.id
})
export const write = fn({ why: "Answer a mail", mutates: true, risk: ["sends"], needs: ["mail", "mail.send"] }, (p) => {
  mail.send({ to: [p.event.from], subject: "Re: " + p.event.title, text: "Got it" })
  return p.event.title
})
`

const answeringTasks = `import { hooks } from "popcan"
export const a = hooks.onSms({ run: "reply", title: "Answer SMS", words: ["order"] })
export const b = hooks.onMail({ run: "write", title: "Answer mail", words: ["order"] })
`

func (e *sendEnv) answering() map[string]tasks.Task {
	e.t.Helper()
	ctx := e.t.Context()
	e.set("agents.read", "all")
	if _, err := e.a.Agents.Skills.Save(ctx, "answers", scripthost.Files{"index.ts": answeringSkill, "tasks.ts": answeringTasks}, "x", "Agent"); err != nil {
		e.t.Fatal(err)
	}
	e.approve("answers")
	out := map[string]tasks.Task{}
	l, err := e.a.Agents.Tasks.List(ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, x := range l {
		out[x.Name] = x
	}
	if len(out) != 2 {
		e.t.Fatalf("%+v", l)
	}
	return out
}

func TestAHookSendsWithinTheLimits(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	task := e.answering()["Answer SMS"]
	e.limit(sendlimits.SMS, "1")
	if _, err := e.a.Store.Q.TelThreadUpsert(ctx, db.TelThreadUpsertParams{ID: "tt_1", LineID: e.line, Peer: "+15550142", LastDir: "in", LastAt: 1}); err != nil {
		t.Fatal(err)
	}
	come := func(id, from string) {
		if _, err := e.a.Store.Q.TelMessageInsert(ctx, db.TelMessageInsertParams{ID: id, ThreadID: "tt_1", Direction: "in", Text: "order " + id, Source: "poll", At: 1, CreatedAt: 1}); err != nil {
			t.Fatal(err)
		}
		e.a.signalSMS(ctx, numbers.NewSMS{ID: id, Line: e.line, Number: "+15550100", From: from, Text: "order " + id, At: time.Now()})
	}
	come("m1", "+15550142")
	e.until("the first answer is sent", func() bool { x, _ := e.a.Agents.Tasks.Get(ctx, task.ID); return x.LastStatus == runs.StatusDone })
	come("m2", "+15550142")
	e.until("the second one waits", func() bool {
		x, _ := e.a.Agents.Tasks.Get(ctx, task.ID)
		return x.LastStatus == tasks.StatusWaiting && len(e.waiting()) == 1
	})
	if it := e.waiting()[0]; it.TaskID != task.ID || it.Limit == nil || len(e.sms.all()) != 1 {
		t.Fatalf("%+v %v", it, e.sms.all())
	}
	e.answer(inbox.AllowOnce)
	e.until("the answer lets it go", func() bool {
		x, _ := e.a.Agents.Tasks.Get(ctx, task.ID)
		return x.LastStatus == runs.StatusDone && len(e.sms.all()) == 2
	})
	l, err := e.a.Agents.Runs.List(ctx, "", task.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(l, func(r runs.SkillRun) bool { return r.Status == runs.StatusContinued })
	if i < 0 {
		t.Fatalf("%+v", l)
	}
	if r := e.ended(l[i].ID); r.Event != hooks.SMS || r.ForTask != task.ID || string(r.Result) != `"m2"` {
		t.Fatalf("the run that went on forgot what started it: %+v", r)
	}

	for _, own := range []string{"+15550100", "15550100", "+1 555 0100"} {
		come("own "+own, own)
	}
	if got := e.taken(task.ID); len(got) != 2 {
		t.Fatalf("a message from the owner's own number started a hook: %v", got)
	}
}

func TestAMailHookSendsWithinTheLimits(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	task := e.answering()["Answer mail"]
	_, box := e.mailbox()
	e.limit(sendlimits.Mail, "1")
	e.letter("o1", "Ann <ann@example.org>", "Order 1", "order")
	e.until("the first answer is sent", func() bool { return len(box.Received()) == 1 })
	e.letter("o2", "Ann <ann@example.org>", "Order 2", "order")
	e.until("the second one waits", func() bool { return len(e.waiting()) == 1 })
	if len(box.Received()) != 1 {
		t.Fatal("sent past the limit")
	}
	e.answer(inbox.Deny)
	e.until("the task ends", func() bool { x, _ := e.a.Agents.Tasks.Get(ctx, task.ID); return x.LastStatus == runs.StatusFailed })
	if len(box.Received()) != 1 {
		t.Fatal("sent after a no")
	}
	e.letter("o3", "Me <me@example.com>", "Re: Order 1", "order")
	if got := e.taken(task.ID); len(got) != 2 {
		t.Fatalf("the hook took its own mail: %v", got)
	}
}

const orderingSkill = `import { fn, task } from "popcan"
import { data } from "./db"
export const meta = { name: "Shop", app: "com.example.shop", needs: ["db", "widgets", "notifications", "apps:com.example.shop"] }
export const note = fn({ why: "Note an order", mutates: true, needs: ["db", "notifications"] }, (p) => {
  task.saveSnapshot({ title: p.event.title })
  data.tables.orders.insert({ id: p.event.title, said: p.event.text })
  return task.lastSnapshots(5).length
})
export const add = fn({ why: "Add an order", mutates: true, needs: ["db"] }, () => {
  task.saveSnapshot({ title: "by hand" })
  data.tables.orders.insert({ id: "By hand", said: "Sold here" })
  return task.lastSnapshots(5).length
})
`

const readingSkill = `import { db, fn } from "popcan"
export const meta = { name: "Reader", needs: ["db:read:com-example-shop"] }
export const look = fn({ why: "Read the orders of the shop", needs: ["db:read:com-example-shop"] }, () => db.from("com-example-shop").query("main", "SELECT count(*) AS n FROM orders").rows[0][0])
export const harm = fn({ why: "Change them", mutates: true, needs: ["db:read:com-example-shop"] }, () => db.from("com-example-shop").query("main", "DELETE FROM orders RETURNING id"))
`

func TestAHookWritesAndTheViewsFollow(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	e.set("agents.read", "all")
	ctx := t.Context()
	canary := canaryFiles(canarySkill)
	files := scripthost.Files{
		"index.ts":       orderingSkill,
		"tasks.ts":       "import { hooks } from \"popcan\"\nexport const a = hooks.onNotification({ run: \"note\", title: \"Orders\", words: [\"order\"] })\n",
		"db.ts":          strings.ReplaceAll(canary["db.ts"], "seen", "orders"),
		"widgets.tsx":    strings.ReplaceAll(canary["widgets.tsx"], "seen", "orders"),
		"pages/seen.mdx": strings.ReplaceAll(canary["pages/seen.mdx"], "seen", "orders") + "\n<Button action=\"com-example-shop#add\">Add</Button>\n",
	}
	if _, err := e.a.Agents.Skills.Save(ctx, "com-example-shop", files, "x", "Agent"); err != nil {
		t.Fatal(err)
	}
	e.approve("com-example-shop")
	if _, err := e.a.Agents.Skills.Save(ctx, "reader", scripthost.Files{"index.ts": readingSkill}, "x", "Agent"); err != nil {
		t.Fatal(err)
	}
	e.approve("reader")
	e.a.Agents.Views.Flush(ctx)
	shows := func(what string) bool {
		e.a.Agents.Views.Flush(ctx)
		rows, err := e.a.Store.Q.ListSkillViews(ctx, "com-example-shop")
		if err != nil || len(rows) != 2 {
			t.Fatalf("%+v %v", rows, err)
		}
		for _, r := range rows {
			if r.Error != "" {
				t.Fatalf("%+v", r)
			}
		}
		return strings.Contains(rows[0].Tree, what) && strings.Contains(rows[1].Tree, what)
	}
	(&bridge{a: e.a, now: time.Now}).post(ctx, shopNotice("k1", "Order 7", "Private words"), true)
	l, _ := e.a.Agents.Tasks.List(ctx)
	if len(l) != 1 {
		t.Fatalf("%+v", l)
	}
	if r := e.ran(l[0].ID); r.Status != runs.StatusDone || string(r.Result) != "1" {
		t.Fatalf("%+v %s", r, r.Result)
	}
	e.until("the widget and the page show what the hook wrote", func() bool { return shows("Private words") })

	page, err := e.a.Agents.Pages.Get(ctx, "com-example-shop", "page_seen", "")
	if err != nil || page.Page == nil {
		t.Fatalf("%+v %v", page, err)
	}
	press := pages.PagePress{Key: strings.Repeat("k", 20)}
	page.Page.Walk(func(b *pagedef.PageBlock) {
		if b.Label == "Add" {
			press.Action = b.Tap
		}
	})
	if a, err := e.a.Agents.Pages.Press(ctx, "com-example-shop", "page_seen", press); err != nil || a.Outcome == widgets.OutcomeRefused || a.Outcome == widgets.OutcomeStale {
		t.Fatalf("%+v %v", a, err)
	}
	e.until("the button ran as the page", func() bool {
		rs, _ := e.a.Agents.Runs.List(ctx, "com-example-shop", "", 10)
		for _, r := range rs {
			if r.Function == "add" && r.Status == runs.StatusDone {
				if r.CallerKind != "page" || r.Event != "" || string(r.Result) != "1" {
					t.Fatalf("the snapshots of a button and of the hook are one list, or the caller is wrong: %+v %s", r, r.Result)
				}
				return true
			}
		}
		return false
	})
	e.until("both show the new order", func() bool { return shows("Sold here") })

	if got, err := e.a.Agents.Skills.Call(ctx, skills.Caller{Kind: "owner"}, "reader#look", nil, skills.Hooks{RunID: "run_look"}); err != nil || string(got) != "2" {
		t.Fatalf("%s %v", got, err)
	}
	if got, err := e.a.Agents.Skills.Call(ctx, skills.Caller{Kind: "owner"}, "reader#harm", nil, skills.Hooks{RunID: "run_harm"}); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("a skill that may only read changed the data: %s %v", got, err)
	}
}
