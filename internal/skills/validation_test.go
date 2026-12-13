package skills_test

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/trace"
	"github.com/popcan-app/popcan/internal/work"
)

const navSkill = `import { fn, devices } from "popcan"
export const meta = { name: "Nav", app: "com.greenleaf.example", needs: ["devices", "devices.control", "apps:com.greenleaf.example"] }
export const open = fn({ why: "Open promos", needs: ["devices", "devices.control", "apps:com.greenleaf.example"], mutates: true }, () => {
  step("launch", () => {
    devices.launch("pixel-1", 0, "com.greenleaf.example")
    checkpoint("home", { app: "com.greenleaf.example", timeoutMs: 100 })
  })
  step("promos", () => {
    devices.act("pixel-1", 0, { text: "Promos" }, { kind: "click" })
    devices.text("pixel-1", 0, "a secret note")
    checkpoint("list", { ui: { text: "TARGET" }, timeoutMs: 60 })
  })
  return Date.now() > 0
})
`

func (e cpEnv) run(t *testing.T, ref, run string, h skills.Hooks) (*work.Work, string, error) {
	t.Helper()
	w, err := e.works.Begin(work.KindRun, "owner:", "run", 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.works.End(w) })
	h.RunID, h.Device = run, "pixel-1"
	out, err := e.svc.Call(work.With(t.Context(), w), owner, ref, nil, h)
	return w, string(out), err
}

func navEnv(t *testing.T, target string) (cpEnv, scripthost.Files) {
	t.Helper()
	e := newCPEnv(t)
	files := scripthost.Files{"index.ts": strings.Replace(navSkill, "TARGET", target, 1)}
	if _, err := e.svc.Save(t.Context(), "com-greenleaf-example", files, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	approveAll(t, e.svc, "com-greenleaf-example")
	return e, files
}

func TestTapesRecordAndReplay(t *testing.T) {
	e, files := navEnv(t, "Promos")
	ctx := t.Context()
	w, out, err := e.run(t, "com-greenleaf-example#open", "run_nav", skills.Hooks{})
	if err != nil || out != "true" {
		t.Fatal(out, err)
	}
	ref, tape, err := e.svc.RunTape(ctx, w.ID, "run_nav")
	if err != nil {
		t.Fatal(err)
	}
	kinds := []string{}
	for _, c := range tape.Calls {
		kinds = append(kinds, c.Kind+" "+c.Name)
	}
	want := []string{"call devices.launch", "check home", "call devices.act", "call devices.text", "check list"}
	if !slices.Equal(kinds, want) || tape.Failed || len(tape.Now) == 0 || ref.SHA256 == "" {
		t.Fatalf("tape %q %+v", kinds, tape)
	}
	blob, _ := json.Marshal(tape)
	if strings.Contains(string(blob), "a secret note") {
		t.Fatal("typed text reached the tape")
	}

	cases := map[string]struct {
		from, to string
		diverged string
		ok       bool
	}{
		"same code":     {ok: true},
		"other element": {from: `{ text: "Promos" }, { kind`, to: `{ text: "Offers" }, { kind`, diverged: `diverged at call 3: recorded devices.act("pixel-1", 0, {"text":"Promos"}, {"kind":"click"}), got devices.act("pixel-1", 0, {"text":"Offers"}, {"kind":"click"})`},
		"other text":    {from: "a secret note", to: "another note", diverged: `diverged at call 4: recorded devices.text("pixel-1", 0, {"sha256":`},
		"new checkpoint": {from: `    devices.text(`, to: `    checkpoint("extra", { app: "x" })
    devices.text(`, diverged: `diverged at call 4: recorded devices.text(`},
		"no clock":   {from: `  return Date.now() > 0`, to: `  return true`, ok: true},
		"ends early": {from: `    checkpoint("list", { ui: { text: "Promos" }, timeoutMs: 60 })`, to: ``, diverged: `diverged at call 5: recorded checkpoint("list"), got the end of the function`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			changed := maps.Clone(files)
			changed["index.ts"] = strings.Replace(changed["index.ts"], c.from, c.to, 1)
			r := e.svc.Replay(ctx, changed, tape)
			if r.OK != c.ok || !strings.HasPrefix(r.Diverged, c.diverged) || c.diverged == "" && r.Diverged != "" {
				t.Fatalf("%+v", r)
			}
		})
	}

	d, _, err := e.svc.PinTape(ctx, owner, "Owner", "com-greenleaf-example", "open promos", ref)
	if err != nil {
		t.Fatal(err)
	}
	_, draft, err := e.svc.Draft(owner, "com-greenleaf-example")
	if err != nil || d.Tree == "" {
		t.Fatal(err)
	}
	if got := slices.Sorted(maps.Keys(draft)); !slices.Equal(got, []string{"fixtures/tapes.json", "index.ts"}) {
		t.Fatalf("draft files %v", got)
	}
	var pinned []map[string]any
	if err := json.Unmarshal([]byte(draft["fixtures/tapes.json"]), &pinned); err != nil || len(pinned) != 1 || len(pinned[0]) != 5 || pinned[0]["sha256"] != ref.SHA256 {
		t.Fatalf("only names, ids and hashes go into the skill (and so to the mirror): %s", draft["fixtures/tapes.json"])
	}
	if strings.Contains(draft["fixtures/tapes.json"], "Promos") {
		t.Fatal("recorded values went into the skill")
	}
	run := e.svc.TestFiles(ctx, "com-greenleaf-example", draft)
	if len(run.Results) != 1 || !run.Results[0].OK || run.Results[0].Name != "fixtures/tapes.json › open promos" {
		t.Fatalf("%+v", run)
	}
	draft["index.ts"] = strings.Replace(draft["index.ts"], `text: "Promos" }, { kind`, `text: "Offers" }, { kind`, 1)
	if run := e.svc.TestFiles(ctx, "com-greenleaf-example", draft); len(run.Results) != 1 || run.Results[0].OK || !strings.HasPrefix(run.Results[0].Error, "diverged at call 3") {
		t.Fatalf("%+v", run)
	}
	draft["fixtures/tapes.json"] = strings.Replace(draft["fixtures/tapes.json"], ref.SHA256, strings.Repeat("0", 64), 1)
	if run := e.svc.TestFiles(ctx, "com-greenleaf-example", draft); len(run.Results) != 1 || run.Results[0].OK || run.Results[0].Error != "the tape changed since it was pinned" {
		t.Fatalf("%+v", run)
	}
}

func TestDryRunStopsBeforeTheRiskyStep(t *testing.T) {
	e := newCPEnv(t)
	ctx := t.Context()
	w, out, err := e.run(t, "com-greenleaf-example#pay", "run_dry", skills.Hooks{DryRun: true})
	if err != nil || out != `{"dryRun":true,"stoppedBefore":"devices.tap in step 1 open"}` {
		t.Fatal(out, err)
	}
	for _, l := range e.devices.Log() {
		if strings.HasPrefix(l, "tap") {
			t.Fatalf("a dry run tapped: %v", e.devices.Log())
		}
	}
	_, tape, err := e.svc.RunTape(ctx, w.ID, "run_dry")
	if err != nil || tape.Stopped != "devices.tap in step 1 open" || len(tape.Calls) != 0 {
		t.Fatalf("%+v %v", tape, err)
	}
	if r := e.svc.Replay(ctx, scripthost.Files{"index.ts": promoSkill}, tape); !r.OK || !r.Ended {
		t.Fatalf("a stopped tape covers the run up to the stop: %+v", r)
	}
	if _, out, err := e.run(t, "com-greenleaf-example#visible", "run_dry2", skills.Hooks{DryRun: true}); err != nil || out != `"Promos"` {
		t.Fatalf("a function that pays nothing runs whole: %s %v", out, err)
	}
}

func TestDraftRunsWithTheApprovedNeedsOnly(t *testing.T) {
	e, files := navEnv(t, "Promos")
	ctx := t.Context()
	save := func(src string) {
		t.Helper()
		if _, _, err := e.svc.SaveDraft(ctx, agent, "Agent", "com-greenleaf-example", []skills.FileChange{{Path: "index.ts", Content: &src}}, true, "x"); err != nil {
			t.Fatal(err)
		}
	}
	w, err := e.works.Begin(work.KindRun, "mcp:tok_1", "run", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer e.works.End(w)
	call := func() (string, error) {
		out, err := e.svc.Call(work.With(ctx, w), agent, "com-greenleaf-example#open", nil, skills.Hooks{RunID: "run_draft", Device: "pixel-1", Draft: true, DryRun: true})
		return string(out), err
	}
	save(strings.Replace(files["index.ts"], "return Date.now() > 0", "return false", 1))
	if out, err := call(); err != nil || out != "false" {
		t.Fatalf("the draft did not run: %s %v", out, err)
	}
	save(strings.ReplaceAll(files["index.ts"], `"apps:com.greenleaf.example"]`, `"apps:com.greenleaf.example", "devices.shell"]`))
	if _, err := call(); !errors.Is(err, skills.ErrDenied) {
		t.Fatalf("a draft that needs more ran: %v", err)
	}
}

func TestRegressionOnTheRunThatBroke(t *testing.T) {
	e, files := navEnv(t, "Promoz")
	n := &notices{}
	e.svc.SetNotices(n)
	ctx := t.Context()
	w, _, err := e.run(t, "com-greenleaf-example#open", "run_broke", skills.Hooks{})
	if err == nil {
		t.Fatal("the run did not break")
	}
	cases := []struct {
		name     string
		from, to string
		applied  bool
	}{
		{"the fix changes the step that broke", `devices.text("pixel-1", 0, "a secret note")`, `devices.text("pixel-1", 0, "another note")`, true},
		{"the fix changes a step that worked", `devices.launch("pixel-1", 0, "com.greenleaf.example")`, `devices.key("pixel-1", 0, "home")
    devices.launch("pixel-1", 0, "com.greenleaf.example")`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := strings.Replace(files["index.ts"], c.from, c.to, 1)
			if _, _, err := e.svc.SaveDraft(ctx, agent, "Agent", "com-greenleaf-example", []skills.FileChange{{Path: "index.ts", Content: &src}}, true, "fix"); err != nil {
				t.Fatal(err)
			}
			res, err := e.svc.ApplyDraft(work.With(ctx, w), agent, "Agent", "com-greenleaf-example", "fix")
			if err != nil {
				t.Fatal(err)
			}
			if res.Applied != c.applied {
				t.Fatalf("%+v", res)
			}
			if !c.applied && (!strings.HasPrefix(res.Regression, "diverged at call 1: recorded devices.launch") || res.Review) {
				t.Fatalf("%+v", res)
			}
			if c.applied && res.Regression != "passed" {
				t.Fatalf("%+v", res)
			}
		})
	}
	if res, err := e.svc.ApplyDraft(ctx, agent, "Agent", "com-greenleaf-example", "fix"); err != nil || res.Regression != "" {
		t.Fatalf("outside the run's work there is no tape to replay: %+v %v", res, err)
	}
}

func TestLintsAndTypesGateTheApply(t *testing.T) {
	e, n := shop(t)
	ctx := t.Context()
	edit(t, e, agent, "return COUNT", `log(codes.wait().code); return COUNT`)
	res, err := e.svc.ApplyDraft(ctx, agent, "Agent", "shop", "")
	if err != nil || res.Applied || res.Review || len(res.Problems) == 0 || len(n.self) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	wd, _ := os.Getwd()
	tsc := scripthost.FindTypeScript("", wd)
	if tsc == "" {
		t.Skip("no TypeScript compiler in node_modules")
	}
	e.svc.SetTypeScript(tsc)
	edit(t, e, agent, `log(codes.wait().code); return COUNT`, `const n: string = COUNT; return COUNT`)
	_, problems, err := e.svc.SaveDraft(ctx, agent, "Agent", "shop", []skills.FileChange{{Path: "notes.ts", Content: new("export const x = 1\n")}}, false, "x")
	if err != nil || !slices.ContainsFunc(problems, func(p skills.CodeProblem) bool { return strings.HasPrefix(p.Message, "TS2322") }) {
		t.Fatalf("a type error does not stop saving a draft but is listed: %+v %v", problems, err)
	}
	res, err = e.svc.ApplyDraft(ctx, agent, "Agent", "shop", "")
	if err != nil || res.Applied || res.TypeCheck != "on" || len(n.self) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestSeedsPassTheTypeCheckAndLints(t *testing.T) {
	e := newEnv(t)
	wd, _ := os.Getwd()
	if tsc := scripthost.FindTypeScript("", wd); tsc != "" {
		e.svc.SetTypeScript(tsc)
	}
	if err := e.svc.Seed(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"com-greenleaf-example", "weather"} {
		files, _, err := e.svc.Repo().Files(slug, "")
		if err != nil {
			t.Fatal(err)
		}
		_, _, problems, err := e.svc.CheckProblems(t.Context(), files)
		if err != nil || slices.ContainsFunc(problems, func(p skills.CodeProblem) bool { return p.Severity == scripthost.SeverityError }) {
			t.Fatalf("%s: %+v %v", slug, problems, err)
		}
	}
}

func TestApprovalNeedsGreenGates(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	files := scripthost.Files{"index.ts": shopIndex, "index.test.ts": strings.Replace(shopTest, "toBe(1)", "toBe(2)", 1)}
	if _, err := e.svc.Save(ctx, "shop", files, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	rv, err := e.svc.Review(ctx, "shop")
	if err != nil {
		t.Fatal(err)
	}
	var gates *skills.GatesError
	if _, err := e.svc.Approve(ctx, "shop", namesOf(rv), rv.Shown); !errors.As(err, &gates) || !strings.HasPrefix(gates.Reasons[0], "tests failed") {
		t.Fatalf("approved with a failing test: %v", err)
	}
	if sk, err := e.svc.ApproveAnyway(ctx, "shop", namesOf(rv), rv.Shown); err != nil || sk.Functions[0].Status != skills.StatusApproved {
		t.Fatalf("the override: %+v %v", sk, err)
	}
}

func TestDraftRunsWithTheAgentsOwnRights(t *testing.T) {
	e, files := navEnv(t, "Promos")
	ctx := t.Context()
	w, err := e.works.Begin(work.KindRun, "agent:builtin", "run", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer e.works.End(w)
	src := strings.Replace(files["index.ts"], "return Date.now() > 0", "return false", 1)
	src = strings.Replace(src, "export const open", "export const fresh = fn({ why: \"New\" }, () => 7)\nexport const open", 1)
	if _, _, err := e.svc.SaveDraft(ctx, builtin, "Agent", "com-greenleaf-example", []skills.FileChange{{Path: "index.ts", Content: &src}}, true, "x"); err != nil {
		t.Fatal(err)
	}
	out, err := e.svc.Call(work.With(ctx, w), builtin, "com-greenleaf-example#fresh", nil, skills.Hooks{RunID: "run_new", Device: "pixel-1", Draft: true})
	if err != nil || string(out) != "7" {
		t.Fatalf("a function the owner never approved did not run in the agent's draft: %s %v", out, err)
	}
	if _, err := e.svc.Call(work.With(ctx, w), agent, "com-greenleaf-example#fresh", nil, skills.Hooks{RunID: "run_tok", Device: "pixel-1", Draft: true}); err == nil {
		t.Fatal("a caller without the rights ran an unapproved draft")
	}
	shell := strings.ReplaceAll(src, `"apps:com.greenleaf.example"]`, `"apps:com.greenleaf.example", "devices.shell"]`)
	if _, _, err := e.svc.SaveDraft(ctx, builtin, "Agent", "com-greenleaf-example", []skills.FileChange{{Path: "index.ts", Content: &shell}}, false, "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Call(work.With(ctx, w), builtin, "com-greenleaf-example#open", nil, skills.Hooks{RunID: "run_shell", Device: "pixel-1", Draft: true, DryRun: true}); !errors.Is(err, skills.ErrDenied) {
		t.Fatalf("a draft that needs more than the agent holds ran: %v", err)
	}
}

func TestRunTapeSaysWhenTheTraceIsFull(t *testing.T) {
	e, _ := navEnv(t, "Promos")
	ctx := t.Context()
	w, err := e.works.Begin(work.KindRun, "owner:", "run", 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.works.End(w) })
	if err := e.traces.Add(ctx, w.ID, "filler", nil, make([]byte, trace.MaxTraceBytes)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Call(work.With(ctx, w), owner, "com-greenleaf-example#open", nil, skills.Hooks{RunID: "run_full", Device: "pixel-1"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.RunTape(ctx, w.ID, "run_full"); !errors.Is(err, skills.ErrTapeDropped) {
		t.Fatalf("got %v", err)
	}
	if _, _, err := e.svc.RunTape(ctx, w.ID, "run_other"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatalf("got %v", err)
	}
}

func TestRegressionForgetsAFailureALaterRunGotPast(t *testing.T) {
	e, files := navEnv(t, "Promoz")
	ctx := t.Context()
	w, _, err := e.run(t, "com-greenleaf-example#open", "run_broke", skills.Hooks{})
	if err == nil {
		t.Fatal("the run did not break")
	}
	fixed := strings.Replace(files["index.ts"], "Promoz", "Promos", 1)
	if _, err := e.svc.Save(ctx, "com-greenleaf-example", scripthost.Files{"index.ts": fixed}, "fix", "Owner"); err != nil {
		t.Fatal(err)
	}
	approveAll(t, e.svc, "com-greenleaf-example")
	if out, err := e.svc.Call(work.With(ctx, w), owner, "com-greenleaf-example#open", nil, skills.Hooks{RunID: "run_fixed", Device: "pixel-1"}); err != nil || string(out) != "true" {
		t.Fatal(string(out), err)
	}
	src := strings.Replace(fixed, `devices.launch("pixel-1", 0, "com.greenleaf.example")`, `devices.key("pixel-1", 0, "home")
    devices.launch("pixel-1", 0, "com.greenleaf.example")`, 1)
	if _, _, err := e.svc.SaveDraft(ctx, agent, "Agent", "com-greenleaf-example", []skills.FileChange{{Path: "index.ts", Content: &src}}, true, "more"); err != nil {
		t.Fatal(err)
	}
	res, err := e.svc.ApplyDraft(work.With(ctx, w), agent, "Agent", "com-greenleaf-example", "more")
	if err != nil || res.Regression != "" {
		t.Fatalf("compared against a failure a later run got past: %+v %v", res, err)
	}
}
