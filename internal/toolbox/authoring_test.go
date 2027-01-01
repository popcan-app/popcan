package toolbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/toolbox"
)

var author = toolbox.Caller{Kind: "agent", ID: "builtin", Label: "Built-in agent", Can: scopes("skills.read", "skills.run", "skills.draft", "inbox.write")}

const calcIndex = `import { fn, s } from "popcan"
export const meta = { name: "Calc" }
export function guard(n: number) { assert("even", n % 2 === 0, { n }) }
export const half = fn({ why: "Half", params: s.object({ n: s.number() }), returns: s.number() }, ({ n }: { n: number }) => {
  if (n < 0) throw new Error("negative")
  return n / 2
})
export const pay = fn({ why: "Pay", risk: ["pays"], mutates: true }, () => { throw new Error("no") })
`

func callJSON(t *testing.T, e env, c toolbox.Caller, tool, args string) map[string]any {
	t.Helper()
	res, err := e.box.Call(t.Context(), c, tool, json.RawMessage(args))
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(res.Text), &out); err != nil {
		t.Fatalf("%s: %s", tool, res.Text)
	}
	return out
}

func approveAll(t *testing.T, sk *skills.Service, slug string) {
	t.Helper()
	rv, err := sk.Review(t.Context(), slug)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, f := range rv.Functions {
		names = append(names, f.Name)
	}
	if _, err := sk.Approve(t.Context(), slug, names, rv.Shown); err != nil {
		t.Fatal(err)
	}
}

func TestAuthoringGroups(t *testing.T) {
	t.Parallel()
	e := setup(t, false)
	names := func(groups ...string) []string {
		out := []string{}
		for _, tl := range e.box.List(author, groups...) {
			out = append(out, tl.Name)
		}
		return out
	}
	base := names()
	for _, n := range []string{"skills_save", "skills_check", "skills_apply", "skills_dryrun", "runs_resume"} {
		if !slices.Contains(base, n) {
			t.Fatalf("%s is in the base set: %v", n, base)
		}
	}
	for _, n := range []string{"skills_get", "skills_test", "skills_diff", "skills_types", "runs_list", "runs_get", "artifacts_get"} {
		if slices.Contains(base, n) || !slices.Contains(names(toolbox.GroupSkill), n) {
			t.Fatalf("%s is in the skill group only", n)
		}
	}
	reader := toolbox.Caller{Kind: "token", ID: "r", Can: scopes("skills.read", "skills.run")}
	if _, err := e.box.Call(t.Context(), reader, "skills_save", json.RawMessage(`{"slug":"x","files":[{"path":"index.ts","content":"x"}]}`)); !errors.Is(err, toolbox.ErrDenied) {
		t.Fatal("skills_save needs skills.draft", err)
	}
}

func TestAuthoringFlow(t *testing.T) {
	t.Parallel()
	e := setup(t, false)
	ctx := t.Context()
	if _, err := e.sk.Save(ctx, "calc", scripthost.Files{"index.ts": calcIndex}, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	approveAll(t, e.sk, "calc")

	run := callJSON(t, e, author, "skills_call", `{"ref":"calc#half","params":{"n":-4}}`)
	if run["status"] != "failed" {
		t.Fatal(run)
	}
	fixed := strings.Replace(calcIndex, `if (n < 0) throw new Error("negative")`, `if (n < 0) return -n / 2`, 1)
	body, _ := json.Marshal(map[string]any{"slug": "calc", "files": []map[string]string{{"path": "index.ts", "content": fixed}}, "message": "Negative numbers"})
	saved := callJSON(t, e, author, "skills_save", string(body))
	if saved["saved"] != true {
		t.Fatal(saved)
	}
	if ch, _ := saved["changed"].([]any); len(ch) != 1 || ch[0].(map[string]any)["added"] != 1.0 {
		t.Fatal("the answer names no changed file", saved)
	}
	if sk, _ := e.sk.Get(ctx, "calc"); sk.Functions[0].Status != skills.StatusApproved {
		t.Fatal("a draft leaves the approved version running")
	}
	if check := callJSON(t, e, author, "skills_check", `{"slug":"calc"}`); check["draft"] != true || len(check["problems"].([]any)) != 1 ||
		!strings.HasPrefix(check["problems"].([]any)[0].(map[string]any)["message"].(string), "No test imports index.ts") {
		t.Fatal("the check nudges towards a test of the exported helper", check)
	}
	if dry := callJSON(t, e, author, "skills_dryrun", `{"slug":"calc","function":"half","params":{"n":-4}}`); dry["status"] != "done" || dry["result"] != 2.0 || dry["pinned"] != false {
		t.Fatal("a dry run runs the draft", dry)
	}
	diff, err := e.box.Call(ctx, author, "skills_diff", json.RawMessage(`{"slug":"calc"}`))
	if err != nil || !strings.Contains(diff.Text, "+  if (n < 0) return -n / 2") {
		t.Fatal(diff.Text, err)
	}
	got := callJSON(t, e, author, "skills_get", `{"slug":"calc","ref":"main"}`)
	if got["draft"] != false || !strings.Contains(got["files"].([]any)[0].(map[string]any)["content"].(string), "throw new Error(\"negative\")") {
		t.Fatal(got)
	}
	applied := callJSON(t, e, author, "skills_apply", `{"slug":"calc","note":"handles negative numbers"}`)
	if applied["applied"] != true {
		t.Fatal(applied)
	}
	resumed := callJSON(t, e, author, "runs_resume", `{"run":"`+run["run"].(string)+`"}`)
	if resumed["status"] != "done" || resumed["result"] != 2.0 || resumed["resumedFrom"] != run["run"] {
		t.Fatal(resumed)
	}

	weaker := strings.Replace(fixed, `n % 2 === 0`, `true`, 1)
	body, _ = json.Marshal(map[string]any{"slug": "calc", "files": []map[string]string{{"path": "index.ts", "content": weaker}}})
	callJSON(t, e, author, "skills_save", string(body))
	within := callJSON(t, e, author, "skills_apply", `{"slug":"calc"}`)
	if within["applied"] != true || within["review"] != false {
		t.Fatal("a draft within the agent's own rights applies (DECISIONS 95)", within)
	}

	other := toolbox.Caller{Kind: "token", ID: "tok_9", Can: scopes("skills.read", "skills.run", "skills.draft")}
	if _, err := e.box.Call(ctx, other, "runs_get", json.RawMessage(`{"run":"`+run["run"].(string)+`"}`)); !errors.Is(err, skills.ErrNotFound) {
		t.Fatal("runs are the caller's own", err)
	}
	if _, err := e.box.Call(ctx, other, "runs_resume", json.RawMessage(`{"run":"`+run["run"].(string)+`"}`)); !errors.Is(err, skills.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := e.box.Call(ctx, other, "skills_diff", json.RawMessage(`{"slug":"calc"}`)); !errors.Is(err, skills.ErrNotFound) {
		t.Fatal("drafts are the caller's own", err)
	}
	listed, _ := e.box.Call(ctx, author, "runs_list", json.RawMessage(`{"skill":"calc"}`))
	if strings.Count(listed.Text, `"run":`) != 3 {
		t.Fatal(listed.Text)
	}

	paid := callJSON(t, e, author, "skills_call", `{"ref":"calc#pay"}`)
	if _, err := e.box.Call(ctx, author, "runs_resume", json.RawMessage(`{"run":"`+paid["run"].(string)+`"}`)); !errors.Is(err, toolbox.ErrResume) {
		t.Fatal("a function that pays is never re-run", err)
	}
	if _, err := e.box.Call(ctx, author, "runs_resume", json.RawMessage(`{"run":"`+resumed["run"].(string)+`"}`)); !errors.Is(err, toolbox.ErrResume) {
		t.Fatal("a finished run is not resumed", err)
	}
}

type fakeAsker struct {
	toolbox.Asker
	asked  []string
	forms  []toolbox.Question
	answer string
}

func (f *fakeAsker) Ask(_ context.Context, c toolbox.Caller, q toolbox.Question) (asks.Ask, error) {
	f.asked = append(f.asked, c.ID+": "+q.Title)
	f.forms = append(f.forms, q)
	return asks.Ask{ID: "q1", Kind: asks.KindQuestion, Status: asks.StatusPending}, nil
}

func (f *fakeAsker) Answer(_ context.Context, c toolbox.Caller, id string, _ time.Duration) (asks.Ask, error) {
	if id != "q1" || c.ID != "builtin" {
		return asks.Ask{}, toolbox.ErrQuestion
	}
	if f.answer == "" {
		return asks.Ask{ID: id, Kind: asks.KindQuestion, Status: asks.StatusPending}, nil
	}
	return asks.Ask{ID: id, Kind: asks.KindQuestion, Status: asks.StatusAnswered, Answer: f.answer}, nil
}

func TestAskOwner(t *testing.T) {
	t.Parallel()
	f := &fakeAsker{}
	box, err := toolbox.Default(toolbox.Deps{Owner: f})
	if err != nil {
		t.Fatal(err)
	}
	e := env{box: box}
	pending := callJSON(t, e, author, "ask_owner", `{"question":"Which account?","options":["A","B"],"waitMs":10}`)
	if pending["status"] != "pending" || pending["id"] != "q1" || len(f.asked) != 1 {
		t.Fatal(pending, f.asked)
	}
	f.answer = "B"
	start := time.Now()
	if got := callJSON(t, e, author, "ask_owner", `{"id":"q1"}`); got["answer"] != "B" || time.Since(start) > 10*time.Second {
		t.Fatal(got)
	}
	other := toolbox.Caller{Kind: "token", ID: "x", Can: scopes("inbox.write")}
	if _, err := box.Call(t.Context(), other, "ask_owner", json.RawMessage(`{"id":"q1"}`)); !errors.Is(err, toolbox.ErrQuestion) {
		t.Fatal("a question is read only by who asked it", err)
	}
	if _, err := box.Call(t.Context(), author, "ask_owner", json.RawMessage(`{}`)); !errors.Is(err, toolbox.ErrArgs) {
		t.Fatal(err)
	}
}

func TestFinishedRunsAnswerTheirLastLogs(t *testing.T) {
	t.Parallel()
	e := setup(t, false)
	src := `import { fn, log, warn } from "popcan"
export const meta = { name: "Logs" }
export const many = fn({ why: "Many" }, () => {
  for (let i = 0; i < 12; i++) log("line " + i)
  warn("Failed to save offer image 7")
  return 1
})
`
	if _, err := e.sk.Save(t.Context(), "logs", scripthost.Files{"index.ts": src}, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	approveAll(t, e.sk, "logs")
	check := func(out map[string]any) {
		t.Helper()
		logs, _ := out["logs"].([]any)
		if out["status"] != "done" || len(logs) != 10 || out["omitted"] != 3.0 || !strings.Contains(logs[9].(map[string]any)["text"].(string), "Failed to save offer image 7") {
			t.Fatal(out)
		}
	}
	check(callJSON(t, e, author, "skills_call", `{"ref":"logs#many"}`))
	check(callJSON(t, e, author, "skills_dryrun", `{"slug":"logs","function":"many"}`))
}

func TestSkillsTypesIndexAndNames(t *testing.T) {
	t.Parallel()
	e := setup(t, false)
	idx, err := e.box.Call(t.Context(), author, "skills_types", nil)
	if err != nil || idx.Text != skills.TypesIndex() {
		t.Fatal(err, idx.Text)
	}
	got, err := e.box.Call(t.Context(), author, "skills_types", json.RawMessage(`{"names":["traffic","clock"]}`))
	if err != nil || !strings.HasPrefix(got.Text, "not exported: clock") || !strings.Contains(got.Text, "export interface FlowFilter") || !strings.Contains(got.Text, "const db: {") {
		t.Fatal(err, got.Text)
	}
}

type skillCard struct {
	Card struct {
		Slug, State, Tests, Link string
		Files                    []struct{ Path, Status, Patch string }
		Problems                 []struct {
			Error   bool
			Message string
		}
		FailedTests, Reasons []string
	}
}

func TestSkillCards(t *testing.T) {
	t.Parallel()
	e := setup(t, false)
	call := func(tool string, args any) skillCard {
		t.Helper()
		b, _ := json.Marshal(args)
		res, err := e.box.Call(toolbox.WithOrigin(t.Context(), "https://phone.example"), author, tool, b)
		if err != nil {
			t.Fatal(tool, err)
		}
		var out skillCard
		if res.Card == nil || res.Card.Name != "skill-diff" || json.Unmarshal(res.Card.Data, &out) != nil {
			t.Fatalf("%s: %+v", tool, res.Card)
		}
		return out
	}
	save := func(files map[string]string) skillCard {
		list := []map[string]string{}
		for p, c := range files {
			list = append(list, map[string]string{"path": p, "content": c})
		}
		return call("skills_save", map[string]any{"slug": "calc", "files": list})
	}
	saved := save(map[string]string{"index.ts": calcIndex}).Card
	if saved.State != "saved" || saved.Tests != "not-run" || len(saved.Files) != 1 || saved.Files[0].Status != "added" || !strings.HasPrefix(saved.Files[0].Patch, "@@") || saved.Link != "" {
		t.Fatalf("%+v", saved)
	}
	if shown := call("skills_diff", map[string]string{"slug": "calc"}).Card; shown.State != "diff" || len(shown.Files) != 1 {
		t.Fatalf("%+v", shown)
	}
	bare := setup(t, false)
	if _, err := bare.box.Call(t.Context(), author, "skills_save", json.RawMessage(`{"slug":"calc","files":[{"path":"index.ts","content":`+strconv.Quote(calcIndex)+`}]}`)); err != nil {
		t.Fatal(err)
	}
	res, err := bare.box.Call(t.Context(), author, "skills_apply", json.RawMessage(`{"slug":"calc"}`))
	if err != nil || !strings.Contains(string(res.Card.Data), `"state":"applied"`) || !strings.Contains(string(res.Card.Data), `"tests":"not-run"`) {
		t.Fatal("a skill without tests passed them", err, string(res.Card.Data))
	}
	failing := `import { test, expect } from "popcan/test"
test("no", () => { expect(1).toBe(2) })
`
	save(map[string]string{"calc.test.ts": failing})
	if got := call("skills_apply", map[string]string{"slug": "calc"}).Card; got.State != "refused" || got.Tests != "failed" || len(got.FailedTests) != 1 || len(got.Files) != 2 {
		t.Fatalf("%+v", got)
	}
	save(map[string]string{"calc.test.ts": strings.Replace(failing, "toBe(2)", "toBe(1)", 1)})
	if got := call("skills_apply", map[string]string{"slug": "calc"}).Card; got.State != "applied" || got.Tests != "passed" || len(got.Files) != 2 {
		t.Fatalf("%+v", got)
	}
	if got := save(map[string]string{"index.ts": calcIndex + "\nexport const broken = fn({\n"}).Card; len(got.Problems) == 0 || !got.Problems[0].Error {
		t.Fatalf("%+v", got)
	}
}

func TestASaveAndATestAnswerOnlyWhatIsNew(t *testing.T) {
	t.Parallel()
	e := setup(t, false)
	save := func(files ...map[string]any) map[string]any {
		body, _ := json.Marshal(map[string]any{"slug": "calc", "files": files})
		return callJSON(t, e, author, "skills_save", string(body))
	}
	paths := func(v map[string]any) string {
		var out []string
		ch, _ := v["changed"].([]any)
		for _, c := range ch {
			out = append(out, c.(map[string]any)["path"].(string)+" "+c.(map[string]any)["status"].(string))
		}
		return fmt.Sprint(strings.Join(out, ", "), " of ", v["draftFiles"])
	}
	tests := `import { expect, test } from "popcan/test"
import { half } from "./index"
test("halves", async () => { expect(await half({ n: 4 })).toBe(2) })
test("breaks", async () => { expect(await half({ n: -4 })).toBe(2) })
`
	if got := paths(save(map[string]any{"path": "index.ts", "content": calcIndex}, map[string]any{"path": "index.test.ts", "content": tests}, map[string]any{"path": "types.ts", "content": "export type N = number\n"})); got != "index.test.ts added, index.ts added, types.ts added of 3" {
		t.Fatal(got)
	}
	if got := paths(save(map[string]any{"path": "types.ts", "edits": []map[string]any{{"old": "number", "new": "string"}}})); got != "types.ts modified of 3" {
		t.Fatal(got)
	}
	if got := paths(save(map[string]any{"path": "types.ts", "content": "export type N = string\n"})); got != " of 3" {
		t.Fatal(got)
	}
	run := callJSON(t, e, author, "skills_test", `{"slug":"calc"}`)
	failed, _ := run["failed"].([]any)
	if run["passed"] != 1.0 || len(failed) != 1 || run["results"] != nil {
		t.Fatal(run)
	}
	if f := failed[0].(map[string]any); f["name"] != "index.test.ts › breaks" || !strings.HasPrefix(f["error"].(string), "negative\nat index.ts:") || !strings.Contains(f["error"].(string), ", from index.test.ts:4") {
		t.Fatal(f)
	}
}
