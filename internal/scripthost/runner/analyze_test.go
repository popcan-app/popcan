package runner_test

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
)

func lintSpec() scripthost.LintSpec {
	return scripthost.LintSpec{
		Functions: []scripthost.LintFn{
			{Name: "read", Needs: []string{"net"}},
			{Name: "tap", Needs: []string{"devices", "devices.control", "apps:com.example.app"}, Mutates: true},
			{Name: "otp", Needs: []string{"codes", "devices", "devices.control"}, Mutates: true},
			{Name: "task", Needs: []string{"devices", "devices.control"}, Mutates: true},
		},
		Modules: map[string]map[string]scripthost.LintHost{
			"devices": {"tap": {Need: "devices.control", Mutates: true}, "launch": {Need: "devices.control", Mutates: true}, "text": {Need: "devices.control", Mutates: true}, "tree": {Need: "devices"}},
			"http":    {"fetch": {Need: "net"}},
			"codes":   {"wait": {Need: "codes"}},
			"widgets": {"define": {}},
		},
		Hosts:    []string{"api.example.com", "*.cdn.example.com"},
		HostArgs: map[string]int{"http.fetch": 0},
		Packages: map[string]scripthost.LintPackage{"devices.launch": {Arg: 1, Need: "apps:"}},
		Sources:  []string{"codes"},
		Sinks:    []string{"log", "warn", "step", "widgets.*"},
		Actions:  []string{"devices"},
		Strict:   []string{"task"},
	}
}

func TestAnalyze(t *testing.T) {
	t.Parallel()
	head := `import { fn, http, devices, codes, log, step, widgets } from "popcan"
export const meta = { name: "L" }
`
	cases := map[string]struct {
		body string
		want []string
		none bool
	}{
		"clean": {body: `export const read = fn({ needs: ["net"] }, () => http.fetch("https://api.example.com/x").body)
export const tap = fn({ mutates: true }, () => { devices.launch(0, "com.example.app"); checkpoint("open", { app: "com.example.app" }); return 1 })`, none: true},
		"mutating call without mutates": {body: `export const read = fn({}, () => { helper() })
function helper() { devices.tap(0, 1, 2) }`, want: []string{"error 4: read calls devices.tap, which changes things", `error 4: read calls devices.tap, which needs "devices.control"`}},
		"missing need":           {body: `export const read = fn({}, () => codes.wait())`, want: []string{`error 3: read calls codes.wait, which needs "codes"`}},
		"host outside meta":      {body: "export const read = fn({}, () => [http.fetch(\"https://evil.example.net/\"), http.fetch(`https://a.cdn.example.com/${1}`), http.fetch(`https://other.example.org/${1}`)])", want: []string{"error 3: read calls http.fetch on evil.example.net", "error 3: read calls http.fetch on other.example.org"}},
		"path built at run time": {body: `export const read = fn({ needs: ["net"] }, (p: { id: string }) => http.fetch("https://api.example.com/v1/" + p.id).body)`, none: true},
		"host built at run time": {body: `export const read = fn({}, (p: { u: string }) => http.fetch(p.u))`, want: []string{"warning 3: read calls http.fetch on an address built at run time"}},
		"package outside needs":  {body: `export const tap = fn({}, () => { devices.launch(0, "com.other.app"); checkpoint("x", { app: "y" }) })`, want: []string{`error 3: tap calls devices.launch, which needs "apps:com.other.app"; add it to needs`}},
		"action without checkpoint": {body: `export const tap = fn({}, () => {
  devices.launch(0, "com.example.app")
  devices.tap(0, 1, 1)
  checkpoint("a", { app: "x" })
  step("s", () => { devices.tap(0, 2, 2) })
  return 1
})
export const task = fn({}, () => { devices.tap(0, 1, 1) })`, want: []string{
			"warning 4: tap: devices.launch is not followed by a checkpoint",
			"warning 7: tap: devices.tap is not followed by a checkpoint",
			"error 10: task: devices.tap is not followed by a checkpoint",
		}},
		"code into log": {body: `export const otp = fn({}, async () => {
  const c = codes.wait()
  const { code } = c
  let v = ""
  v = "x" + code
  log("got", v)
  step("typed " + c.code, () => 1)
  widgets.define("w", { title: c.code })
  log("ok", c.from.length > 0 ? 1 : 0)
  log(c)
  const { from, link } = c
  log(from, (await codes.wait()).excerpt)
  log(link)
})`, want: []string{"error 8: a sign-in code, password or token reaches log", "error 9: a sign-in code, password or token reaches step", "error 10: a sign-in code, password or token reaches widgets.define", "error 12: a sign-in code, password or token reaches log", "error 15: a sign-in code, password or token reaches log"}},
		"credentials into log": {body: `export const read = fn({}, () => { const r = http.fetch("https://api.example.com/t"); const b = JSON.parse(r.body); warn(b.access_token); log(r.headers["set-cookie"]) })
import { warn } from "popcan"`, want: []string{"error 3: a sign-in code, password or token reaches warn", "error 3: a sign-in code, password or token reaches log"}},
		"eval and friends": {body: "export const read = fn({}, (p: { s: string }) => { eval(p.s); new Function(p.s); require(p.s) })", want: []string{"error 3: eval runs code", "error 3: Function runs code", "error 3: require with a computed name"}},
	}
	h := runnertest.New(t)
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			ps, err := h.Analyze(context.Background(), scripthost.Files{"index.ts": head + c.body, "index.test.ts": `codes.wait(); eval("1")`}, lintSpec())
			if err != nil {
				t.Fatal(err)
			}
			got := make([]string, 0, len(ps))
			for _, p := range ps {
				got = append(got, p.Severity+" "+strconv.Itoa(p.Line)+": "+p.Message)
			}
			if c.none && len(got) > 0 {
				t.Fatalf("want none, got %q", got)
			}
			for _, w := range c.want {
				found := false
				for _, g := range got {
					found = found || strings.HasPrefix(g, w)
				}
				if !found {
					t.Errorf("missing %q in %q", w, got)
				}
			}
			if len(got) != len(c.want) && !c.none {
				t.Errorf("got %d problems, want %d: %q", len(got), len(c.want), got)
			}
		})
	}
}

func TestAnalyzeImports(t *testing.T) {
	t.Parallel()
	spec := lintSpec()
	spec.Modules["wallet"] = map[string]scripthost.LintHost{"upsert": {Need: "wallet", Mutates: true}}
	spec.Functions = append(spec.Functions, scripthost.LintFn{Name: "refresh", Needs: []string{"devices"}, Mutates: true})
	const lib = `import { devices, wallet } from "popcan"
export function stop() {
  devices.tap(0, 1, 1)
}
export const save = () => wallet.upsert({})
export function quiet() { return devices.tree("d") }
export function unused() { wallet.upsert({}) }
function inner() { save() }
export { inner as viaInner }
`
	cases := map[string]struct {
		files scripthost.Files
		want  []string
		meta  []string
	}{
		"named imports": {files: scripthost.Files{
			"index.ts": `import { fn } from "popcan"
import { stop, save, quiet } from "./lib"
export const refresh = fn({}, () => { quiet(); stop(); save() })`,
			"lib.ts": lib,
		}, want: []string{`index.ts:3 error refresh calls devices.tap (lib.ts:3) and wallet.upsert (lib.ts:5), which need "devices.control", "wallet"; add them to needs`}},
		"same file call first": {files: scripthost.Files{
			"index.ts": `import { fn, codes } from "popcan"
import * as L from "./lib"
export const refresh = fn({}, () => {
  L.viaInner()
  codes.wait()
})`,
			"lib.ts": lib,
		}, want: []string{`index.ts:5 error refresh calls codes.wait and wallet.upsert (lib.ts:5), which need "codes", "wallet"; add them to needs`}},
		"only what is used": {files: scripthost.Files{
			"index.ts": `import { fn } from "popcan"
import { quiet } from "./lib"
export const refresh = fn({}, () => quiet())`,
			"lib.ts": lib,
		}},
		"re-exports and folders": {files: scripthost.Files{
			"index.ts": `import { fn } from "popcan"
import { stop, launch } from "./lib"
export const refresh = fn({}, () => { stop(); launch() })`,
			"lib/index.ts": `export { stop } from "./a"
export * from "./b"`,
			"lib/a.ts": `import { devices } from "popcan"
export const stop = () => devices.text(0, "x")`,
			"lib/b.ts": `import { devices } from "popcan"
export function launch() { devices.launch(0, "com.other.app") }`,
		}, want: []string{`index.ts:3 error refresh calls devices.text (lib/a.ts:2) and devices.launch (lib/b.ts:2), which need "devices.control", "apps:com.other.app"; add them to needs`}},
		"cycle": {files: scripthost.Files{
			"index.ts": `import { fn } from "popcan"
import { ping } from "./a"
export const refresh = fn({}, () => ping(3))
export function back(n: number) { return n }`,
			"a.ts": `import { back } from "./index"
import { pong } from "./b"
export function ping(n: number): number { return n > 0 ? pong(n - 1) : back(n) }`,
			"b.ts": `import { codes } from "popcan"
import { ping } from "./a"
export function pong(n: number): number { codes.wait(); return ping(n) }`,
		}, want: []string{`index.ts:3 error refresh calls codes.wait (b.ts:3), which needs "codes"; add it to needs`}},
		"mutating call in a helper file": {files: scripthost.Files{
			"index.ts": `import { fn } from "popcan"
import { save } from "./lib"
export const read = fn({}, () => save())`,
			"lib.ts": lib,
		}, want: []string{
			`index.ts:3 error read calls wallet.upsert (lib.ts:5), which needs "wallet"; add it to needs`,
			`lib.ts:5 error read calls wallet.upsert, which changes things; add mutates: true to its spec`,
		}},
		"namespace re-export": {files: scripthost.Files{
			"index.ts": `import { fn } from "popcan"
import { ns } from "./lib"
export const refresh = fn({}, () => ns.go())`,
			"lib.ts": `export * as ns from "./b"`,
			"b.ts": `import { wallet } from "popcan"
export function go() { wallet.upsert({}) }`,
		}, want: []string{`index.ts:3 error refresh calls wallet.upsert (b.ts:2), which needs "wallet"; add it to needs`}},
		"exported and default objects": {files: scripthost.Files{
			"index.ts": `import { fn } from "popcan"
import keys, { api } from "./lib"
export const refresh = fn({}, () => { api.go(); keys.press(); api.nested.deep() })`,
			"lib.ts": `import { wallet, codes, devices } from "popcan"
function deep() { devices.text(0, "x") }
export const api = { go() { wallet.upsert({}) }, quiet: () => devices.tree("d"), nested: { deep } }
export default { press: () => codes.wait() }`,
		}, want: []string{`index.ts:3 error refresh calls wallet.upsert (lib.ts:3), codes.wait (lib.ts:4) and devices.text (lib.ts:2), which need "wallet", "codes", "devices.control"; add them to needs`}},
		"same file object": {files: scripthost.Files{
			"index.ts": `import { fn, wallet } from "popcan"
const api = { go() { wallet.upsert({}) }, other() { codes.wait() } }
export const refresh = fn({}, () => api.go())`,
		}, want: []string{`index.ts:2 error refresh calls wallet.upsert, which needs "wallet"; add it to needs`}},
		"meta needs": {files: scripthost.Files{
			"index.ts": `import { fn, wallet, codes } from "popcan"
export const refresh = fn({}, () => { codes.wait(); wallet.upsert({}) })`,
		}, meta: []string{"devices", "codes"}, want: []string{`index.ts:2 error refresh calls codes.wait and wallet.upsert, which need "codes", "wallet"; add them to needs and meta.needs`}},
	}
	h := runnertest.New(t)
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			spec := spec
			spec.MetaNeeds = c.meta
			ps, err := h.Analyze(context.Background(), c.files, spec)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, p := range ps {
				got = append(got, p.File+":"+strconv.Itoa(p.Line)+" "+p.Severity+" "+p.Message)
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("\n got %q\nwant %q", got, c.want)
			}
		})
	}
}

func TestAnalyzeStarExportsStayCheap(t *testing.T) {
	t.Parallel()
	spec := lintSpec()
	spec.Functions = append(spec.Functions, scripthost.LintFn{Name: "refresh"})
	files := scripthost.Files{"index.ts": `import { fn } from "popcan"
import * as L from "./m0"
export const refresh = fn({}, () => { L.nope1(); L.nope2(); L.nope3(); L.k9() })`}
	for i := range 12 {
		var b strings.Builder
		b.WriteString("export const k" + strconv.Itoa(i) + " = 1\n")
		for j := range 12 {
			b.WriteString(`export * from "./m` + strconv.Itoa(j) + "\"\n")
		}
		files["m"+strconv.Itoa(i)+".ts"] = b.String()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := runnertest.New(t).Analyze(ctx, files, spec); err != nil {
		t.Fatal(err)
	}
}
