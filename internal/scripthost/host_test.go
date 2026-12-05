package scripthost_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
)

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

func TestDescribe(t *testing.T) {
	h := scripthost.New(nil, nil)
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

func TestDescribeRefusesHostCalls(t *testing.T) {
	h := scripthost.New(nil, nil)
	calls := 0
	f := scripthost.Files{"index.ts": `import { http } from "popcan"; http.fetch("https://example.com"); export const x = 1`}
	_, err := h.Describe(t.Context(), f, "index.ts", scripthost.Env{Modules: modules(&calls)})
	if !errors.Is(err, scripthost.ErrDescribe) || calls != 0 {
		t.Fatalf("err %v calls %d", err, calls)
	}
}

func TestCall(t *testing.T) {
	h := scripthost.New(nil, nil)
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

func TestTimeout(t *testing.T) {
	h := scripthost.New(nil, nil)
	_, err := h.Call(t.Context(), files(), "index.ts", "spin", nil, false, scripthost.Env{Limits: scripthost.Limits{Timeout: 50 * time.Millisecond}})
	if !errors.Is(err, scripthost.ErrTimeout) {
		t.Fatalf("err %v", err)
	}
}

func TestHeapGuard(t *testing.T) {
	g := scripthost.NewHeapGuard(10, func() uint64 { return 100 })
	h := scripthost.New(nil, g)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			g.Check()
			time.Sleep(time.Millisecond)
		}
	}()
	_, err := h.Call(t.Context(), files(), "index.ts", "spin", nil, false, scripthost.Env{})
	if !errors.Is(err, scripthost.ErrTooLarge) {
		t.Fatalf("err %v", err)
	}
}

func TestTests(t *testing.T) {
	h := scripthost.New(nil, nil)
	calls := 0
	res, err := h.Test(t.Context(), files(), "index.test.ts", scripthost.Env{Modules: modules(&calls), Granted: []string{"*"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 3 || !res[0].OK || !res[1].OK || res[2].OK || !strings.Contains(res[2].Error, "to equal") {
		t.Fatalf("results %+v", res)
	}
}

func TestBadInput(t *testing.T) {
	h := scripthost.New(nil, nil)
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

func FuzzDescribe(f *testing.F) {
	f.Add(skill)
	f.Add("export const x = fn(")
	f.Add(`import {fn} from "popcan"; export const a = fn({needs: [1, {}]}, () => 1)`)
	h := scripthost.New(nil, nil)
	f.Fuzz(func(t *testing.T, src string) {
		_, _ = h.Describe(context.Background(), scripthost.Files{"index.ts": src}, "index.ts", scripthost.Env{Limits: scripthost.Limits{Timeout: time.Second}})
	})
}
