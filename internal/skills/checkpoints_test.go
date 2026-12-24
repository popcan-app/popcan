package skills_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/trace"
	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/work"
)

const promoSkill = `import { fn, s, devices } from "popcan"
export const meta = { name: "Promo", app: "com.greenleaf.example", needs: ["devices", "devices.control", "traffic"] }
export const visible = fn({ why: "UI", needs: ["devices"] }, () => checkpoint("promos", { ui: { text: "promos" }, timeoutMs: 100 }).node.text)
export const missing = fn({ why: "UI missing", needs: ["devices"] }, () => checkpoint("offers", { ui: { text: "Promoz" }, timeoutMs: 60, hint: "renamed in 4.x" }))
export const gone = fn({ why: "Gone", needs: ["devices"] }, () => checkpoint("gone", { ui: { id: "title", gone: true }, timeoutMs: 60 }))
export const top = fn({ why: "App", needs: ["devices"] }, () => checkpoint("top", { app: "com.other.example", timeoutMs: 60 }))
export const flow = fn({ why: "Flow", needs: ["traffic"] }, () => checkpoint("list", { flow: { path: "/v2/promos", status: 200 }, shape: s.object({ items: s.array(s.any()), total: s.number() }) }).flow.status)
export const status = fn({ why: "Status", needs: ["traffic"] }, () => checkpoint("created", { flow: { path: "/v2/promos", status: 201 }, timeoutMs: 60 }))
export const shape = fn({ why: "Shape", needs: ["traffic"] }, () => checkpoint("shape", { flow: { path: "/v2/promos" }, shape: s.object({ offers: s.array(s.any()) }) }))
export const soft = fn({ why: "Soft", needs: ["devices"] }, () => { checkpoint.soft("maybe", { ui: { text: "nope" }, timeoutMs: 30 }); return 1 })
export const bad = fn({ why: "Bad", returns: s.number() }, () => "text")
export const noNeed = fn({ why: "No need" }, () => checkpoint("x", { ui: { text: "a" } }))
export const pay = fn({ why: "Pay", needs: ["devices", "devices.control"], mutates: true, risk: ["pays"] }, () => {
  const a = step("open", () => { devices.tap(0, 1, 1); return 7 })
  const b = step("read", () => a + 1)
  step("confirm", () => checkpoint("paid", { ui: { text: "Paid" }, timeoutMs: 30 }))
  return b
})
`

type cpEnv struct {
	env
	traces *trace.Store
	works  *work.Service
	ring   *traffic.Ring
}

func newCPEnv(t *testing.T) cpEnv { return newCPEnvOn(t, runnertest.New(t)) }

func newCPEnvOn(t *testing.T, e scripthost.Engine) cpEnv {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	d := fake.New()
	d.SetTree(agenttools.UINode{Package: "com.greenleaf.example", Children: []agenttools.UINode{
		{Class: "android.widget.TextView", Text: "Promos", Resource: "com.greenleaf.example:id/title", Package: "com.greenleaf.example"},
		{Class: "android.widget.TextView", Text: "Offers", Package: "com.greenleaf.example"},
	}})
	ring := traffic.NewRing(50)
	tr := trace.New(st.Q, t.TempDir(), clock)
	svc := skills.New(skills.MemoryRepo(clock), st.Q, e, skills.Deps{Devices: d, WebContent: fake.WebContent{}, Traffic: ring, Traces: tr}, clock)
	if _, err := svc.Save(t.Context(), "com-greenleaf-example", scripthost.Files{"index.ts": promoSkill}, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	return cpEnv{svc: svc, devices: d, traces: tr, works: work.New(work.Options{Slots: slots.NewManager(nil, time.Now)}), ring: ring}
}

func (e cpEnv) call(t *testing.T, fn string, resume *skills.Resume) (string, *skills.Failure, string, error) {
	t.Helper()
	w, err := e.works.Begin(work.KindRun, "owner:", "run", 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.works.End(w) })
	if fn == "flow" || fn == "status" || fn == "shape" {
		e.ring.Add(traffic.Flow{
			Work: w.ID, Method: "GET", URL: "https://api.greenleaf.example/v2/promos", Host: "api.greenleaf.example", Status: 200, Decrypted: true,
			RespHead: map[string]string{"content-type": "application/json"}, RespBody: []byte(`{"items":[{"id":"a"}],"total":1}`),
		})
	}
	var got *skills.Failure
	out, err := e.svc.Call(work.With(t.Context(), w), owner, "com-greenleaf-example#"+fn, nil, skills.Hooks{
		RunID: "run_" + fn, Resume: resume, Failed: func(f skills.Failure) { got = &f },
	})
	return string(out), got, w.ID, err
}

func line(needle string) int {
	before, _, _ := strings.Cut(promoSkill, needle)
	return strings.Count(before, "\n") + 1
}

func TestCheckpoints(t *testing.T) {
	t.Parallel()
	e := newCPEnv(t)
	cases := []struct {
		fn    string
		out   string
		kind  string
		err   error
		check func(t *testing.T, f *skills.Failure)
	}{
		{fn: "visible", out: `"Promos"`},
		{fn: "flow", out: "200"},
		{fn: "soft", out: "1"},
		{fn: "missing", kind: scripthost.FailUI, check: func(t *testing.T, f *skills.Failure) {
			if len(f.Near) == 0 || f.Near[0].Text != "Promos" || f.Hint != "renamed in 4.x" || f.Line != line(`checkpoint("offers"`) || f.File != "index.ts" {
				t.Fatalf("near matches %+v", f)
			}
		}},
		{fn: "gone", kind: scripthost.FailUI},
		{fn: "top", kind: scripthost.FailApp},
		{fn: "status", kind: scripthost.FailStatus},
		{fn: "shape", kind: scripthost.FailShape, check: func(t *testing.T, f *skills.Failure) {
			if len(f.Drift) != 1 || !slices.Equal(f.Drift[0].Removed, []string{"offers"}) || !slices.Equal(f.Drift[0].Added, []string{"items", "total"}) {
				t.Fatalf("drift %+v", f.Drift)
			}
		}},
		{fn: "bad", kind: scripthost.FailReturn},
		{fn: "noNeed", err: scripthost.ErrCapability},
	}
	for _, c := range cases {
		t.Run(c.fn, func(t *testing.T) {
			out, f, wk, err := e.call(t, c.fn, nil)
			switch {
			case c.err != nil:
				if !errors.Is(err, c.err) || f == nil || f.Kind != "error" {
					t.Fatalf("%v %+v", err, f)
				}
				return
			case c.kind == "":
				if err != nil || out != c.out || f != nil {
					t.Fatalf("%s %v %+v", out, err, f)
				}
				return
			}
			ce, ok := errors.AsType[*scripthost.CheckpointError](err)
			if !ok || ce.Kind != c.kind || f == nil || f.Kind != c.kind || f.Run != "run_"+c.fn || f.Ref != "com-greenleaf-example#"+c.fn {
				t.Fatalf("%v %+v", err, f)
			}
			if c.check != nil {
				c.check(t, f)
			}
			raw, err := e.svc.RunBundle(t.Context(), wk, f.Run)
			var b skills.Bundle
			if err != nil || json.Unmarshal(raw, &b) != nil || b.Kind != c.kind || (c.kind == scripthost.FailUI || c.kind == scripthost.FailApp) && (b.App != "com.greenleaf.example" || len(b.Screen) == 0) {
				t.Fatalf("bundle %s %v", raw, err)
			}
		})
	}
}

func TestResumeSkipsDoneSteps(t *testing.T) {
	t.Parallel()
	e := newCPEnv(t)
	_, f, wk, err := e.call(t, "pay", nil)
	if err == nil || f == nil || f.Step != 3 || f.StepName != "confirm" || f.Checkpoint != "paid" {
		t.Fatalf("first run %v %+v", err, f)
	}
	steps, outside, err := e.svc.RunSteps(t.Context(), wk, "run_pay")
	if err != nil || outside || len(steps) != 3 || !steps[0].Effect || !steps[0].Kept || string(steps[1].Result) != "8" || steps[2].OK {
		t.Fatalf("steps %+v %v %v", steps, outside, err)
	}
	if _, err := skills.ResumeFrom(steps, 1); !errors.Is(err, skills.ErrResumeEffect) {
		t.Fatalf("a step that paid would run again: %v", err)
	}
	from, err := skills.ResumeFrom(steps, 0)
	if err != nil || from != 3 {
		t.Fatalf("from %d %v", from, err)
	}
	taps := len(e.devices.Log())
	e.devices.SetTree(agenttools.UINode{Package: "com.greenleaf.example", Children: []agenttools.UINode{{Text: "Paid"}}})
	out, f, _, err := e.call(t, "pay", &skills.Resume{From: from, Steps: steps})
	if err != nil || out != "8" || f != nil {
		t.Fatalf("resumed %s %v %+v", out, err, f)
	}
	if len(e.devices.Log()) != taps {
		t.Fatalf("a replayed step tapped again: %v", e.devices.Log()[taps:])
	}
}

// cutEngine loses its supervisor after the first step paid and before it ended.
type cutEngine struct{ scripthost.Engine }

func (cutEngine) Call(ctx context.Context, _ scripthost.Files, _, _ string, _ json.RawMessage, _ bool, env scripthost.Env) (json.RawMessage, error) {
	if _, _, err := env.Run.Begin(ctx, "open"); err != nil {
		return nil, err
	}
	if _, err := env.Modules["devices"]["tap"].Call(ctx, []any{0.0, 1.0, 1.0}); err != nil {
		return nil, err
	}
	return nil, scripthost.ErrUnavailable
}

func TestAStepCutShortAfterItPaidIsNotRunAgain(t *testing.T) {
	t.Parallel()
	e := newCPEnvOn(t, cutEngine{runnertest.New(t)})
	_, f, wk, err := e.call(t, "pay", nil)
	if !errors.Is(err, scripthost.ErrUnavailable) || f != nil || len(e.devices.Log()) != 1 {
		t.Fatalf("%v %+v %v", err, f, e.devices.Log())
	}
	steps, _, err := e.svc.RunSteps(t.Context(), wk, "run_pay")
	if err != nil || len(steps) != 1 || !steps[0].Effect || steps[0].OK {
		t.Fatalf("steps %+v %v", steps, err)
	}
	if from, err := skills.ResumeFrom(steps, 0); err != nil || from != 2 {
		t.Fatalf("from %d %v", from, err)
	}
	if _, err := skills.ResumeFrom(steps, 1); !errors.Is(err, skills.ErrResumeEffect) {
		t.Fatal(err)
	}
}

func TestResumeFrom(t *testing.T) {
	t.Parallel()
	ok := func(i int, effect bool) skills.RecordedStep {
		return skills.RecordedStep{Step: i, Name: "s", OK: true, Kept: true, Effect: effect}
	}
	failed := func(i int, effect bool) skills.RecordedStep {
		return skills.RecordedStep{Step: i, Name: "s", Effect: effect}
	}
	cases := []struct {
		name  string
		steps []skills.RecordedStep
		from  int
		want  int
		err   error
	}{
		{name: "after the done ones", steps: []skills.RecordedStep{ok(1, false), ok(2, false), failed(3, false)}, want: 3},
		{name: "a failed paying step is skipped", steps: []skills.RecordedStep{ok(1, false), failed(2, true)}, want: 3},
		{name: "nothing done", steps: []skills.RecordedStep{failed(1, false)}, want: 1},
		{name: "no steps", want: 1},
		{name: "explicit", steps: []skills.RecordedStep{ok(1, false), ok(2, false), failed(3, false)}, from: 2, want: 2},
		{name: "explicit before a paying step", steps: []skills.RecordedStep{ok(1, true), failed(2, false)}, from: 1, err: skills.ErrResumeEffect},
		{name: "explicit before a failed paying step", steps: []skills.RecordedStep{ok(1, false), failed(2, true)}, from: 2, err: skills.ErrResumeEffect},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := skills.ResumeFrom(c.steps, c.from)
			if !errors.Is(err, c.err) || err == nil && got != c.want {
				t.Fatalf("got %d %v", got, err)
			}
		})
	}
}

func TestCheckpointsInSkillTests(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ui, _ := json.Marshal(agenttools.UINode{Children: []agenttools.UINode{{Text: "Promos"}}})
	files := scripthost.Files{
		"index.ts":         `import { fn } from "popcan"` + "\n" + `export const meta = { name: "T" }` + "\n" + `export const go = fn({ why: "Go" }, () => checkpoint("p", { ui: { text: "Promos" } }).node.text)`,
		"index.test.ts":    `import { test, expect } from "popcan/test"` + "\n" + `import { go } from "./index"` + "\n" + `test("sees it", () => { expect(go({})).toBe("Promos") })` + "\n" + `test("misses", () => { expect(() => checkpoint("q", { ui: { text: "Nope" }, timeoutMs: 20 })).toThrow() })`,
		"fixtures/ui.json": string(ui),
	}
	run := e.svc.TestFiles(context.Background(), "t", files)
	if run.Error != "" || len(run.Results) != 2 || !run.Results[0].OK || !run.Results[1].OK {
		t.Fatalf("%+v", run)
	}
}
