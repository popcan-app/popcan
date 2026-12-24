package skills_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
)

const hooksCode = `import { fn, hooks, task, agent, db, kv, s, defineWidget } from "popcan"
export const meta = { name: "Shop", app: "com.example.shop", needs: ["mail", "notifications", "sms", "db", "kv", "widgets", "apps:com.example.shop"] }
export const invoice = fn({ why: "Read an invoice", needs: ["mail", "db"], params: s.object({ event: s.object({ id: s.string(), kind: s.string() }) }) }, (p: { event: { id: string } }) => p.event.id)
export const blind = fn({ why: "Read nothing" }, () => 1)
export const code = fn({ why: "Wait for a mail", needs: ["mail"] }, () => {
  const one = hooks.waitMail({ from: "@shop.example" }, { timeoutMs: 5000 })
  const two = hooks.waitMail({ from: "@shop.example" })
  return [one.id, two.id, one.text].join()
})
export const other = fn({ why: "Wait for another app", needs: ["notifications"] }, () => hooks.waitNotification({ app: "com.example.bank" }))
export const wide = fn({ why: "Wait for any mail", needs: ["mail"] }, () => hooks.waitMail({}))
export const long = fn({ why: "Wait too long", needs: ["mail"] }, () => hooks.waitMail({ from: "@shop.example" }, { timeoutMs: 600000, keepPhone: true }))
export const unasked = fn({ why: "Wait without the right" }, () => hooks.waitSms({ from: "DHL" }))
export const changes = fn({ why: "Compare prices", needs: ["db"], params: s.object({ price: s.number() }) }, (p: { price: number }) => {
  const last = task.lastSnapshots(1)[0]
  task.saveSnapshot({ price: p.price, note: "hunter2" })
  return last ? p.price - last.data.price : null
})
export const stuck = fn({ why: "Give up", mutates: true, needs: ["kv"] }, () => {
  try { agent.handoff({ reason: "The button is gone, hunter2" }) } catch (e) {}
  try { kv.set("after", 1) } catch (e) {}
  return "went on"
})
export const list = defineWidget({ sizes: ["m"], render: () => null })
export const left = fn({ why: "Look", needs: ["kv"] }, () => kv.get("after") || 0)
`

const hooksTasks = `import { hooks } from "popcan"
export const invoices = hooks.onMail({ run: "invoice", title: "Invoices", from: "@shop.example", words: ["invoice"] })
`

type fakeArrivals struct {
	mail []hooks.Event
	got  []skills.Await
	by   []skills.CommCaller
	err  error
}

func (f *fakeArrivals) Await(_ context.Context, c skills.CommCaller, a skills.Await) (hooks.Event, error) {
	f.got, f.by = append(f.got, a), append(f.by, c)
	if f.err != nil {
		return hooks.Event{}, f.err
	}
	for _, e := range f.mail {
		if a.Filter.Match(e) && !a.Seen(e.ID) {
			return e, nil
		}
	}
	return hooks.Event{}, hooks.ErrTimeout
}

func newHooksEnv(t *testing.T, a skills.Arrivals) *skills.Service {
	t.Helper()
	st := newStore(t)
	t.Cleanup(func() { _ = st.Close() })
	data := agentdata.New(t.TempDir(), clock)
	t.Cleanup(func() { _ = data.Close() })
	svc := skills.New(skills.MemoryRepo(clock), st.Q, runnertest.New(t), skills.Deps{
		Devices: fake.New(), Data: data, Arrivals: a,
		Hide: func(b []byte) []byte { return []byte(strings.ReplaceAll(string(b), "hunter2", "***")) },
	}, clock)
	if _, err := svc.Save(t.Context(), shopSlug, scripthost.Files{"index.ts": hooksCode, "tasks.ts": hooksTasks}, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestHooksAreInForceOnlyAfterTheOwner(t *testing.T) {
	t.Parallel()
	svc := newHooksEnv(t, nil)
	ctx := t.Context()
	rv, err := svc.Review(ctx, shopSlug)
	if err != nil || !strings.Contains(strings.Join(rv.Declared.Added, "\n"), `Starts invoice on a mail from @shop.example with "invoice" and gives it the text`) {
		t.Fatalf("%v %v", rv.Declared, err)
	}
	if f, err := svc.InForce(ctx); err != nil || len(f[shopSlug].Hooks) != 0 {
		t.Fatalf("a hook starts before the owner agreed: %+v %v", f, err)
	}
	approveAll(t, svc, shopSlug)
	f, err := svc.InForce(ctx)
	if err != nil || len(f[shopSlug].Hooks) != 1 || f[shopSlug].Hooks[0].Run != "invoice" {
		t.Fatalf("%+v %v", f, err)
	}
	for name, src := range map[string]string{
		"a function it does not have": strings.Replace(hooksTasks, `"invoice", title`, `"nope", title`, 1),
		"a function that reads none":  strings.Replace(hooksTasks, `"invoice", title`, `"blind", title`, 1),
		"a view":                      strings.Replace(hooksTasks, `"invoice", title`, `"list", title`, 1),
		"all mail":                    strings.Replace(hooksTasks, `, from: "@shop.example", words: ["invoice"]`, "", 1),
	} {
		if _, err := svc.Save(ctx, shopSlug, scripthost.Files{"index.ts": hooksCode, "tasks.ts": src}, "Edit", "Owner"); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := svc.Save(ctx, shopSlug, scripthost.Files{"index.ts": hooksCode, "tasks.ts": strings.Replace(hooksTasks, "@shop.example", "@bank.example", 1)}, "Edit", "Agent"); err != nil {
		t.Fatal(err)
	}
	if f, err := svc.InForce(ctx); err != nil || !slices.Contains(f[shopSlug].Hooks[0].From, "@shop.example") {
		t.Fatalf("another sender is in force before the owner agreed: %+v %v", f, err)
	}
}

func TestARunWaits(t *testing.T) {
	t.Parallel()
	f := &fakeArrivals{mail: []hooks.Event{{Kind: hooks.Mail, ID: "m1", From: "a@shop.example", Text: "One"}, {Kind: hooks.Mail, ID: "m2", From: "b@shop.example", Text: "Two"}}}
	svc := newHooksEnv(t, f)
	approveAll(t, svc, shopSlug)
	ctx := t.Context()
	run := func(fn string) (string, error) {
		out, err := svc.Call(ctx, owner, shopSlug+"#"+fn, nil, skills.Hooks{RunID: "run_1"})
		return string(out), err
	}
	if out, err := run("code"); err != nil || out != `"m1,m2,One"` {
		t.Fatalf("%s %v", out, err)
	}
	if f.got[0].Timeout != 5*time.Second || f.got[1].Timeout != 2*time.Minute || f.got[0].KeepPhone || f.got[0].Since.IsZero() {
		t.Fatalf("%+v", f.got)
	}
	f.got = nil
	for fn, want := range map[string]error{"other": scripthost.ErrCapability, "wide": scripthost.ErrScript, "long": scripthost.ErrScript, "unasked": scripthost.ErrCapability} {
		if out, err := run(fn); !errors.Is(err, want) {
			t.Errorf("%s: %s %v", fn, out, err)
		}
	}
	if len(f.got) != 0 {
		t.Fatalf("a refused wait began: %+v", f.got)
	}
	f.err = skills.ErrTooManyWaits
	if _, err := run("code"); !errors.Is(err, scripthost.ErrScript) || !strings.Contains(err.Error(), "use a hook") {
		t.Error(err)
	}
	f.err, f.mail = nil, nil
	if _, err := run("code"); !errors.Is(err, scripthost.ErrScript) || !strings.Contains(err.Error(), "in time") {
		t.Error(err)
	}
}

func TestSnapshotsAreKeptPerTask(t *testing.T) {
	t.Parallel()
	svc := newHooksEnv(t, nil)
	approveAll(t, svc, shopSlug)
	ctx := t.Context()
	run := func(task string, price int) string {
		p, _ := json.Marshal(map[string]int{"price": price})
		out, err := svc.Call(ctx, owner, shopSlug+"#changes", p, skills.Hooks{RunID: "run_1", TaskID: task})
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	if a, b, c, d := run("task_a", 10), run("task_a", 15), run("task_b", 100), run("", 7); a != "null" || b != "5" || c != "null" || d != "null" {
		t.Fatal(a, b, c, d)
	}
	kept, err := svc.Snapshots().Last(ctx, "task_a", 5)
	if err != nil || len(kept) != 2 || kept[0].Run != "run_1" || strings.Contains(string(kept[0].Data), "hunter2") {
		t.Fatalf("%+v %v", kept, err)
	}
	for range skills.MaxSnapshots + 5 {
		if err := svc.Snapshots().Save(ctx, "task_c", "", []byte("1")); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := svc.Snapshots().Last(ctx, "task_c", 21); err == nil {
		t.Fatal("more than 20 at once", len(n))
	}
	if err := svc.Snapshots().Save(ctx, "task_c", "", []byte(`"`+strings.Repeat("a", skills.MaxSnapshot)+`"`)); !errors.Is(err, scripthost.ErrScript) {
		t.Fatal(err)
	}
}

func TestAHandoffEndsTheRun(t *testing.T) {
	t.Parallel()
	svc := newHooksEnv(t, nil)
	approveAll(t, svc, shopSlug)
	var b *skills.Failure
	out, err := svc.Call(t.Context(), owner, shopSlug+"#stuck", nil, skills.Hooks{RunID: "run_1", Failed: func(x skills.Failure) { b = &x }})
	if !errors.Is(err, skills.ErrHandoff) || len(out) != 0 {
		t.Fatalf("a run that caught the error went on: %s %v", out, err)
	}
	if b == nil || b.Kind != skills.FailedHandoff || b.Message != "The button is gone, ***" {
		t.Fatalf("%+v", b)
	}
	if out, err := svc.Call(t.Context(), owner, shopSlug+"#left", nil, skills.Hooks{}); err != nil || string(out) != "0" {
		t.Fatalf("%s %v", out, err)
	}
}

func TestHooksInTests(t *testing.T) {
	t.Parallel()
	svc := newHooksEnv(t, nil)
	files := scripthost.Files{
		"index.ts": hooksCode, "tasks.ts": hooksTasks,
		"fixtures/hooks.json":     `[{"kind":"mail","from":"a@shop.example","text":"Your code is 482913"},{"kind":"mail","from":"b@shop.example","text":"Two"}]`,
		"fixtures/snapshots.json": `[{"at":1,"data":{"price":4}}]`,
		"index.test.ts": `import { test, expect } from "popcan"
import { changes, code, stuck } from "./index"
test("waits for a mail", () => {
  const out = code()
  expect(out.includes("482913")).toBe(false)
  expect(out.startsWith("fixture-1,fixture-2")).toBe(true)
})
test("compares", () => { expect(changes({ price: 10 })).toBe(6); expect(changes({ price: 11 })).toBe(1) })
test("gives up", () => { expect(stuck()).toBe("went on") })
`,
	}
	if _, err := svc.Save(t.Context(), shopSlug, files, "Edit", "Owner"); err != nil {
		t.Fatal(err)
	}
	run, err := svc.Test(t.Context(), shopSlug)
	if err != nil || run.Error != "" || len(run.Results) != 3 {
		t.Fatalf("%+v %v", run, err)
	}
	for _, r := range run.Results {
		if !r.OK {
			t.Errorf("%+v", r)
		}
	}
}

func landedFiles(t *testing.T, e env) *[]skills.Landed {
	t.Helper()
	var got []skills.Landed
	e.svc.OnTasksLanded(func(_ context.Context, l skills.Landed) { got = append(got, l) })
	return &got
}

func TestPromptTaskFilesOfAnAgent(t *testing.T) {
	t.Parallel()
	e, n := squad(t)
	ctx := t.Context()
	got := landedFiles(t, e)
	n.proposed = nil
	e.review.Store(false)
	draftFiles(t, e, builtin, map[string]string{"tasks/mail/TASK.md": "---\ntitle: Mail\nhook: mail\nfrom: \"@shop.example\"\n---\n\nRead it\n"})
	res, err := e.svc.ApplyWorkspace(ctx, builtin, "Claude", "")
	if err != nil || res.Applied || !res.Review || !strings.Contains(strings.Join(res.Reasons, "\n"), "starts an agent on a mail from @shop.example and gives it the text") {
		t.Fatalf("%+v %v", res, err)
	}
	if len(*got) != 0 {
		t.Fatalf("%+v", *got)
	}
	if _, err := e.svc.TakeDraft(ctx, res.Apply); err != nil {
		t.Fatal(err)
	}
	if len(*got) != 1 || !(*got)[0].Accepted || (*got)[0].By.Kind != "agent" || (*got)[0].By.Label != "Claude" || !slices.Equal((*got)[0].Tasks, []string{"mail"}) {
		t.Fatalf("%+v", *got)
	}
	files, err := e.svc.TaskFiles()
	if err != nil || !slices.Equal(slices.Collect(maps.Keys(files)), []string{"mail"}) {
		t.Fatalf("%v %v", files, err)
	}

	draftFiles(t, e, builtin, map[string]string{"tasks/often/TASK.md": "---\ntitle: Often\ncron: \"*/5 * * * *\"\n---\n\nLook\n"})
	if res, err := e.svc.ApplyWorkspace(ctx, builtin, "Claude", ""); err != nil || res.Applied || res.Review || len(res.Problems) != 1 {
		t.Fatalf("a schedule every five minutes: %+v %v", res, err)
	}

	*got = nil
	put(t, e, map[string]string{"tasks/mine/TASK.md": "---\ntitle: Mine\ncron: \"*/5 * * * *\"\n---\n\nLook\n"})
	if len(*got) != 1 || (*got)[0].By.Kind != "owner" {
		t.Fatalf("%+v", *got)
	}
}

func TestPutTaskFile(t *testing.T) {
	t.Parallel()
	e, _ := squad(t)
	const text = "---\ntitle: Daily\ncron: 0 9 * * *\nenabled: true\n---\n\nLook\n"
	if err := e.svc.PutTaskFile("daily", "", text, "Owner"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.PutTaskFile("daily", "", "other", "Owner"); !errors.Is(err, skills.ErrChanged) {
		t.Fatalf("a newer file was replaced: %v", err)
	}
	if err := e.svc.PutTaskFile("../up", "", text, "Owner"); !errors.Is(err, skills.ErrInvalid) {
		t.Fatal(err)
	}
	if files, err := e.svc.TaskFiles(); err != nil || files["daily"] != text {
		t.Fatalf("%v %v", files, err)
	}
	if err := e.svc.PutTaskFile("daily", text, "", "Owner"); err != nil {
		t.Fatal(err)
	}
	if files, err := e.svc.TaskFiles(); err != nil || len(files) != 0 {
		t.Fatalf("%v %v", files, err)
	}
	if got := call(t, e, "one#total"); got != "6" {
		t.Fatal("the skills lost their approval", got)
	}
}

func TestAQueuedRunNeedsTheRightToItsEvent(t *testing.T) {
	t.Parallel()
	svc := newHooksEnv(t, nil)
	approveAll(t, svc, shopSlug)
	ctx := t.Context()
	p := json.RawMessage(`{"event":{"id":"m1","kind":"mail"}}`)
	if out, err := svc.Call(ctx, owner, shopSlug+"#invoice", p, skills.Hooks{Event: "mail:m1"}); err != nil || string(out) != `"m1"` {
		t.Fatalf("%s %v", out, err)
	}
	if _, err := svc.Call(ctx, owner, shopSlug+"#blind", p, skills.Hooks{Event: "mail:m1"}); !errors.Is(err, skills.ErrDenied) {
		t.Fatalf("a function that no longer reads mail got one: %v", err)
	}
}
