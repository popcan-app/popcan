package scripthost

import (
	"context"
	"strconv"
	"strings"
	"testing"
)

func lintSpec() LintSpec {
	return LintSpec{
		Functions: []LintFn{
			{Name: "read", Needs: []string{"net"}},
			{Name: "tap", Needs: []string{"devices", "devices.control", "apps:com.example.app"}, Mutates: true},
			{Name: "otp", Needs: []string{"codes", "devices", "devices.control"}, Mutates: true},
			{Name: "task", Needs: []string{"devices", "devices.control"}, Mutates: true},
		},
		Modules: map[string]map[string]LintHost{
			"devices": {"tap": {Need: "devices.control", Mutates: true}, "launch": {Need: "devices.control", Mutates: true}, "text": {Need: "devices.control", Mutates: true}, "tree": {Need: "devices"}},
			"http":    {"fetch": {Need: "net"}},
			"codes":   {"wait": {Need: "codes"}},
			"widgets": {"define": {}},
		},
		Hosts:    []string{"api.example.com", "*.cdn.example.com"},
		HostArgs: map[string]int{"http.fetch": 0},
		Packages: map[string]LintPackage{"devices.launch": {Arg: 2, Need: "apps:"}},
		Sources:  []string{"codes"},
		Sinks:    []string{"log", "warn", "step", "widgets.*"},
		Actions:  []string{"devices"},
		Strict:   []string{"task"},
	}
}

func TestAnalyze(t *testing.T) {
	head := `import { fn, http, devices, codes, log, step, widgets } from "popcan"
export const meta = { name: "L" }
`
	cases := map[string]struct {
		body string
		want []string
		none bool
	}{
		"clean": {body: `export const read = fn({ needs: ["net"] }, () => http.fetch("https://api.example.com/x").body)
export const tap = fn({ mutates: true }, () => { devices.launch("d", 0, "com.example.app"); checkpoint("open", { app: "com.example.app" }); return 1 })`, none: true},
		"mutating call without mutates": {body: `export const read = fn({}, () => { helper() })
function helper() { devices.tap("d", 0, 1, 2) }`, want: []string{"error 4: read calls devices.tap, which changes things", `error 4: read calls devices.tap, which needs "devices.control"`}},
		"missing need":           {body: `export const read = fn({}, () => codes.wait())`, want: []string{`error 3: read calls codes.wait, which needs "codes"`}},
		"host outside meta":      {body: "export const read = fn({}, () => [http.fetch(\"https://evil.example.net/\"), http.fetch(`https://a.cdn.example.com/${1}`), http.fetch(`https://other.example.org/${1}`)])", want: []string{"error 3: read calls http.fetch on evil.example.net", "error 3: read calls http.fetch on other.example.org"}},
		"host built at run time": {body: `export const read = fn({}, (p: { u: string }) => http.fetch(p.u))`, want: []string{"warning 3: read calls http.fetch on an address built at run time"}},
		"package outside needs":  {body: `export const tap = fn({}, () => { devices.launch("d", 0, "com.other.app"); checkpoint("x", { app: "y" }) })`, want: []string{`error 3: tap opens com.other.app, which is not in its needs; add "apps:com.other.app"`}},
		"action without checkpoint": {body: `export const tap = fn({}, () => {
  devices.launch("d", 0, "com.example.app")
  devices.tap("d", 0, 1, 1)
  checkpoint("a", { app: "x" })
  step("s", () => { devices.tap("d", 0, 2, 2) })
  return 1
})
export const task = fn({}, () => { devices.tap("d", 0, 1, 1) })`, want: []string{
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
	h := New(nil, nil)
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			ps, err := h.Analyze(context.Background(), Files{"index.ts": head + c.body, "index.test.ts": `codes.wait(); eval("1")`}, lintSpec())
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
