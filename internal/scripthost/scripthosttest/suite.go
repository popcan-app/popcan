package scripthosttest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
)

func Run(t *testing.T, factory func(t *testing.T) scripthost.Engine) {
	t.Helper()
	for name, test := range map[string]func(*testing.T, scripthost.Engine){
		"Describe":                 testDescribe,
		"DescribeRefusesHostCalls": testDescribeRefusesHostCalls,
		"Call":                     testCall,
		"Timeout":                  testTimeout,
		"Tests":                    testTests,
		"BadInput":                 testBadInput,
		"Lint":                     testLint,
		"LintCaps":                 testLintCaps,
		"HostErrors":               testHostErrors,
		"JSFunctions":              testJSFunctions,
		"Checks":                   testChecks,
	} {
		t.Run(name, func(t *testing.T) { test(t, factory(t)) })
	}
}

const skill = `
import { fn, s, http, log, step } from "popcan"
import { double } from "./lib/math"

export const meta = { name: "Demo", version: "1.0.0", hosts: ["api.example.com"] }

export const add = fn({ why: "Add two numbers", params: s.object({ a: s.number(), b: s.number() }), returns: s.number() },
  async ({ a, b }: { a: number; b: number }) => double(a) / 2 + b)

export const fetchIt = fn({ why: "Fetch", needs: ["net"] }, async () => {
  step("fetching")
  const r = http.fetch("https://api.example.com/x")
  log("got", r.status)
  return r.body
})

export const write = fn({ why: "Write", needs: ["devices"] }, () => http.post("x"))
export const writer = fn({ why: "Write", needs: ["devices"], mutates: true }, () => http.post("x"))

export const now = fn({ why: "Clock" }, () => Date.now())
export const spin = fn({ why: "Loop" }, () => { for (;;) {} })
export const boom = fn({ why: "Throws" }, () => { throw new Error("bad thing") })
export const rec = fn({ why: "Recurse" }, () => { const f = (): number => f() + 1; return f() })
export const never = fn({ why: "Pending" }, () => new Promise(() => {}))
export const big = fn({ why: "Big" }, () => "x".repeat(2000))
export const catcher = fn({ why: "Catches", needs: [] }, () => { try { http.fetch("https://api.example.com") } catch (e) { return "caught" } })
export function plain() { return 1 }
`

func files() scripthost.Files {
	return scripthost.Files{
		"index.ts":    skill,
		"lib/math.ts": "export const double = (n: number): number => n * 2\n",
		"index.test.ts": `import { test, expect } from "popcan/test"
import { add, fetchIt } from "./index"
test("adds", async () => { expect(await add({ a: 1, b: 2 })).toBe(3) })
test("fetches", async () => { expect(await fetchIt({})).toBe("hello") })
test("fails", () => { expect(1).toEqual(2) })
`,
	}
}

func modules(calls *int) map[string]scripthost.Module {
	return map[string]scripthost.Module{
		"http": {
			"fetch": {Need: "net", Call: func(_ context.Context, args []any) (any, error) {
				*calls++
				return map[string]any{"status": 200, "body": "hello"}, nil
			}},
			"post": {Need: "devices", Mutates: true, Call: func(context.Context, []any) (any, error) { return "posted", nil }},
		},
	}
}

func testDescribe(t *testing.T, h scripthost.Engine) {
	calls := 0
	d, err := h.Describe(t.Context(), files(), "index.ts", scripthost.Env{Modules: modules(&calls)})
	if err != nil {
		t.Fatal(err)
	}
	var meta map[string]any
	_ = json.Unmarshal(d.Meta, &meta)
	if meta["name"] != "Demo" {
		t.Fatalf("meta %s", d.Meta)
	}
	names := []string{}
	for _, f := range d.Functions {
		names = append(names, f.Name)
	}
	if strings.Join(names, ",") != "add,big,boom,catcher,fetchIt,never,now,rec,spin,write,writer" {
		t.Fatalf("functions %v", names)
	}
	if string(d.Functions[0].Params) != `{"type":"object","properties":{"a":{"type":"number"},"b":{"type":"number"}},"required":["a","b"],"additionalProperties":false}` {
		t.Fatalf("params %s", d.Functions[0].Params)
	}
	if calls != 0 {
		t.Fatal("describe called the host")
	}
}

func testDescribeRefusesHostCalls(t *testing.T, h scripthost.Engine) {
	calls := 0
	f := scripthost.Files{"index.ts": `import { http } from "popcan"; http.fetch("https://example.com"); export const x = 1`}
	_, err := h.Describe(t.Context(), f, "index.ts", scripthost.Env{Modules: modules(&calls)})
	if !errors.Is(err, scripthost.ErrDescribe) || calls != 0 {
		t.Fatalf("err %v calls %d", err, calls)
	}
}

func testCall(t *testing.T, h scripthost.Engine) {
	at := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name    string
		fn      string
		params  string
		granted []string
		mutates bool
		want    string
		err     error
	}{
		{"add", "add", `{"a":1,"b":2}`, nil, false, "3", nil},
		{"granted", "fetchIt", "", []string{"net"}, false, `"hello"`, nil},
		{"wildcard", "fetchIt", "", []string{"*"}, false, `"hello"`, nil},
		{"not granted", "fetchIt", "", []string{"devices"}, false, "", scripthost.ErrCapability},
		{"caught still denied", "catcher", "", nil, false, `"caught"`, nil},
		{"mutating from read fn", "write", "", []string{"devices"}, false, "", scripthost.ErrMutates},
		{"mutating allowed", "writer", "", []string{"devices"}, true, `"posted"`, nil},
		{"clock", "now", "", nil, false, "1796464800000", nil},
		{"script error", "boom", "", nil, false, "", scripthost.ErrScript},
		{"stack", "rec", "", nil, false, "", scripthost.ErrTooLarge},
		{"pending", "never", "", nil, false, "", scripthost.ErrPending},
		{"too big", "big", "", nil, false, "", scripthost.ErrTooLarge},
		{"unknown", "nope", "", nil, false, "", scripthost.ErrNotFound},
		{"not fn wrapped", "plain", "", nil, false, "", scripthost.ErrNotFound},
		{"proto", "__proto__", "", nil, false, "", scripthost.ErrNotFound},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			calls := 0
			var steps []string
			var lines []scripthost.Line
			env := scripthost.Env{
				Modules: modules(&calls), Granted: c.granted, Now: func() time.Time { return at },
				Limits: scripthost.Limits{MaxValueBytes: 1000}, Step: func(l string) { steps = append(steps, l) },
				Log: func(l scripthost.Line) { lines = append(lines, l) },
			}
			out, err := h.Call(t.Context(), files(), "index.ts", c.fn, json.RawMessage(c.params), c.mutates, env)
			if c.err != nil {
				if !errors.Is(err, c.err) {
					t.Fatalf("err %v, want %v", err, c.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if string(out) != c.want {
				t.Fatalf("out %s, want %s", out, c.want)
			}
			if c.fn == "fetchIt" && (len(steps) != 1 || len(lines) != 1 || lines[0].Text != "got 200") {
				t.Fatalf("steps %v lines %v", steps, lines)
			}
		})
	}
}

func testTimeout(t *testing.T, h scripthost.Engine) {
	_, err := h.Call(t.Context(), files(), "index.ts", "spin", nil, false, scripthost.Env{Limits: scripthost.Limits{Timeout: 50 * time.Millisecond}})
	if !errors.Is(err, scripthost.ErrTimeout) {
		t.Fatalf("err %v", err)
	}
}

func testTests(t *testing.T, h scripthost.Engine) {
	calls := 0
	res, err := h.Test(t.Context(), files(), "index.test.ts", scripthost.Env{Modules: modules(&calls), Granted: []string{"*"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 3 || !res[0].OK || !res[1].OK || res[2].OK || !strings.Contains(res[2].Error, "to equal") {
		t.Fatalf("results %+v", res)
	}
}

func testBadInput(t *testing.T, h scripthost.Engine) {
	cases := []struct {
		name  string
		files scripthost.Files
		entry string
		err   error
	}{
		{"syntax", scripthost.Files{"index.ts": "export const = ;"}, "index.ts", scripthost.ErrCompile},
		{"escape", scripthost.Files{"index.ts": `import x from "../../etc/passwd"; export const y = x`}, "index.ts", scripthost.ErrBadPath},
		{"bare import", scripthost.Files{"index.ts": `import x from "fs"; export const y = x`}, "index.ts", scripthost.ErrNotFound},
		{"absolute", scripthost.Files{"/abs.ts": "1"}, "/abs.ts", scripthost.ErrBadPath},
		{"dotfile", scripthost.Files{".git/config": "1"}, "index.ts", scripthost.ErrBadPath},
		{"too big", scripthost.Files{"index.ts": strings.Repeat("a", 600<<10)}, "index.ts", scripthost.ErrTooLarge},
		{"missing entry", scripthost.Files{"a.ts": "1"}, "index.ts", scripthost.ErrNotFound},
		{"top-level throw", scripthost.Files{"index.ts": `throw new Error("x")`}, "index.ts", scripthost.ErrScript},
		{"cycle ok", scripthost.Files{"index.ts": `import { b } from "./b"; export const a = 1; export const c = b`, "b.ts": `import { a } from "./index"; export const b = 2`}, "index.ts", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := h.Describe(t.Context(), c.files, c.entry, scripthost.Env{})
			if c.err == nil && err != nil {
				t.Fatal(err)
			}
			if c.err != nil && !errors.Is(err, c.err) {
				t.Fatalf("err %v, want %v", err, c.err)
			}
		})
	}
}

func testLint(t *testing.T, h scripthost.Engine) {
	cases := []struct {
		name  string
		files scripthost.Files
		want  []scripthost.Problem
	}{
		{"clean", scripthost.Files{"index.ts": "export const a = 1\n"}, nil},
		{"syntax", scripthost.Files{"index.ts": "export const a = 1\nexport const = 2\n"}, []scripthost.Problem{
			{File: "index.ts", Line: 2, Column: 14, Severity: "error", Message: `Expected identifier but found "="`},
		}},
		{"utf16 column", scripthost.Files{"index.ts": "const s = \"😀\"; const = 1\n"}, []scripthost.Problem{
			{File: "index.ts", Line: 1, Column: 23, Severity: "error", Message: `Expected identifier but found "="`},
		}},
		{"warning", scripthost.Files{"lib/a.ts": "export const o = { a: 1, a: 2 }\n"}, []scripthost.Problem{
			{File: "lib/a.ts", Line: 1, Column: 26, Severity: "warning", Message: `Duplicate key "a" in object literal`},
		}},
		{"errors before warnings, sorted by file", scripthost.Files{
			"b.ts":     "export const o = { a: 1, a: 2 }\n",
			"a.ts":     "export const o = { a: 1, a: 2 }\n",
			"index.ts": "export const = 1",
		}, []scripthost.Problem{
			{File: "index.ts", Line: 1, Column: 14, Severity: "error", Message: `Expected identifier but found "="`},
			{File: "a.ts", Line: 1, Column: 26, Severity: "warning", Message: `Duplicate key "a" in object literal`},
			{File: "b.ts", Line: 1, Column: 26, Severity: "warning", Message: `Duplicate key "a" in object literal`},
		}},
		{"skipped names", scripthost.Files{"../x.ts": "const =", "/abs.ts": "const =", "notes.md": "const =", ".hidden.ts": "const ="}, nil},
		{"bad json", scripthost.Files{"fixtures/http.json": "{"}, []scripthost.Problem{
			{File: "fixtures/http.json", Line: 1, Column: 2, Severity: "error", Message: `Expected string in JSON but found end of file`},
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := h.Lint(t.Context(), c.files)
			if len(got) != len(c.want) {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
			for i := range got {
				if got[i] != c.want[i] {
					t.Errorf("problem %d: got %+v, want %+v", i, got[i], c.want[i])
				}
			}
		})
	}
}

func testLintCaps(t *testing.T, h scripthost.Engine) {
	var b strings.Builder
	for i := range 300 {
		fmt.Fprintf(&b, "export const o%d = { a: 1, a: 2 }\n", i)
	}
	files := scripthost.Files{}
	for i := range 5 {
		files[fmt.Sprintf("f%d.ts", i)] = b.String()
	}
	if got := h.Lint(t.Context(), files); len(got) != scripthost.MaxProblems {
		t.Fatalf("got %d problems, want the cap %d", len(got), scripthost.MaxProblems)
	}
	huge := scripthost.Files{"index.ts": strings.Repeat("a", 600<<10)}
	if got := h.Lint(t.Context(), huge); len(got) != 0 {
		t.Fatalf("an oversized file was compiled: %+v", got)
	}
}

var errOwn = errors.New("not a scripthost error")

func testHostErrors(t *testing.T, h scripthost.Engine) {
	known := fmt.Errorf("%w: %w", scripthost.ErrCapability, errOwn)
	var got []any
	mods := map[string]scripthost.Module{"x": {
		"known":   {Call: func(context.Context, []any) (any, error) { return nil, known }},
		"unknown": {Call: func(context.Context, []any) (any, error) { return nil, errOwn }},
		"crash":   {Call: func(context.Context, []any) (any, error) { panic("boom") }}, //nolint:forbidigo // the panic is what the case is about
		"big":     {Call: func(context.Context, []any) (any, error) { return strings.Repeat("a", 2000), nil }},
		"echo": {Call: func(_ context.Context, a []any) (any, error) {
			got = a
			return a, nil
		}},
	}}
	src := scripthost.Files{"index.ts": `import { fn, x } from "popcan"
export const known = fn({}, () => x.known())
export const unknown = fn({}, () => x.unknown())
export const crash = fn({}, () => x.crash())
export const big = fn({}, () => x.big())
export const message = fn({}, () => { try { x.known() } catch (e) { return String(e.message) } })
export const echo = fn({}, () => x.echo("<b>\u2028\u0001é😀", { b: [1.5, null, true] }))
export const roll = fn({}, () => Math.random())
export const sink = fn({}, () => undefined)
`}
	call := func(fn string) (string, error) {
		env := scripthost.Env{Modules: mods, Limits: scripthost.Limits{MaxValueBytes: 1000}, Rand: func() float64 { return 0.25 }}
		out, err := h.Call(t.Context(), src, "index.ts", fn, nil, false, env)
		return string(out), err
	}
	if _, err := call("known"); !errors.Is(err, scripthost.ErrCapability) || !errors.Is(err, errOwn) {
		t.Errorf("a host error lost its identity: %v", err)
	}
	if _, err := call("unknown"); !errors.Is(err, scripthost.ErrScript) || errors.Is(err, errOwn) {
		t.Errorf("an unknown host error leaked: %v", err)
	}
	if _, err := call("crash"); !errors.Is(err, scripthost.ErrPanic) {
		t.Errorf("a host panic: %v", err)
	}
	if _, err := call("big"); !errors.Is(err, scripthost.ErrTooLarge) {
		t.Errorf("a large host result: %v", err)
	}
	if out, err := call("message"); err != nil || !strings.Contains(out, "capability not granted") {
		t.Errorf("message %s %v", out, err)
	}
	want := []any{"<b>\u2028\u0001é😀", map[string]any{"b": []any{1.5, nil, true}}}
	if out, err := call("echo"); err != nil || !reflect.DeepEqual(got, want) || !strings.Contains(out, "é😀") {
		t.Errorf("echo %s %v %v", out, got, err)
	}
	if out, err := call("roll"); err != nil || out != "0.25" {
		t.Errorf("random %s %v", out, err)
	}
	if out, err := call("sink"); err != nil || out != "null" {
		t.Errorf("undefined result %s %v", out, err)
	}
}

func testJSFunctions(t *testing.T, h scripthost.Engine) {
	n := 0
	mods := map[string]scripthost.Module{"counter": {
		"next":   {Need: "net", Call: func(context.Context, []any) (any, error) { n++; return n, nil }},
		"around": {JS: `function (f, x) { var a = this.next(); var r = f(x); return { before: a, result: r, after: this.next() } }`},
	}}
	src := scripthost.Files{"index.ts": `import { fn, counter } from "popcan"
export const run = fn({ why: "Wrap", needs: ["net"] }, () => (counter as any).around((v: number) => v * 2, 21))
export const bare = fn({ why: "No grant" }, () => (counter as any).around((v: number) => v, 1))
`}
	out, err := h.Call(t.Context(), src, "index.ts", "run", nil, false, scripthost.Env{Modules: mods, Granted: []string{"net"}})
	if err != nil || string(out) != `{"after":2,"before":1,"result":42}` && string(out) != `{"before":1,"result":42,"after":2}` {
		t.Fatalf("%s %v", out, err)
	}
	if _, err := h.Call(t.Context(), src, "index.ts", "bare", nil, false, scripthost.Env{Modules: mods}); !errors.Is(err, scripthost.ErrCapability) {
		t.Fatalf("a JS function skipped the host's grant check: %v", err)
	}
}

func testChecks(t *testing.T, h scripthost.Engine) {
	files := scripthost.Files{
		"index.ts": `import { fn } from "popcan"
import { open } from "./lib/nav"
export const meta = { name: "C" }
export const go = fn({ why: "Go" }, (p: { n: number }) => {
  open()
  checkpoint("promos", { ui: { text: "Promos" }, flow: { path: "/v2/promos", status: 200 }, timeoutMs: 8000 })
  checkpoint.soft("banner", { ui: { id: "b", gone: true } })
  assert("sane", p.n > 0 && p.n < 10, { n: p.n })
  return 1
})`,
		"lib/nav.ts":      "export function open() { checkpoint(`dyn`, cfg) }\ndeclare const cfg: any",
		"index.test.ts":   `test("t", () => { assert("ignored", true) })`,
		"fixtures/a.json": `{"checkpoint": 1}`,
	}
	got, err := h.Checks(context.Background(), files)
	if err != nil {
		t.Fatal(err)
	}
	want := []scripthost.Check{
		{File: "index.ts", Kind: scripthost.CheckHard, Name: "promos", Args: map[string]string{"ui": `{ text: "Promos" }`, "flow": `{ path: "/v2/promos", status: 200 }`, "timeoutMs": "8e3"}},
		{File: "index.ts", Kind: scripthost.CheckSoft, Name: "banner", Args: map[string]string{"ui": `{ id: "b", gone: true }`}},
		{File: "index.ts", Kind: scripthost.CheckAssert, Name: "sane", Args: map[string]string{"cond": "p.n > 0 && p.n < 10"}},
		{File: "lib/nav.ts", Kind: scripthost.CheckHard, Name: "`dyn`", Args: map[string]string{"*": "cfg"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("checks\n got %#v\nwant %#v", got, want)
	}
	if _, err := h.Checks(context.Background(), scripthost.Files{"index.ts": "export const x = ("}); err == nil {
		t.Fatal("a file that does not compile has no checks")
	}
}
