package skills_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

func styleOf(t *testing.T, ps []skills.CodeProblem) []string {
	t.Helper()
	out := []string{}
	for _, p := range ps {
		if strings.HasSuffix(p.Message, "(skills_guide)") {
			if p.Severity != scripthost.SeverityWarning {
				t.Errorf("a style problem blocks: %+v", p)
			}
			out = append(out, p.File+": "+p.Message)
		}
	}
	return out
}

func TestStyleWarnings(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	const head = `import { fn, traffic, db } from "popcan"` + "\n"
	const meta = `export const meta = { name: "S", needs: ["db"] }` + "\n"
	cases := []struct {
		name  string
		files scripthost.Files
		want  []string
	}{
		{"the guide's layout", scripthost.Files{
			"index.ts":      meta + `export { sync } from "./sync"` + "\n",
			"types.ts":      "export interface Order { id: string }\n",
			"sync.ts":       head + `import { toOrder } from "./parse"` + "\n" + `export const sync = fn({ why: "Sync", needs: ["db"] }, () => toOrder({ id: "1" }))` + "\n",
			"parse.ts":      `import type { Order } from "./types"` + "\n" + "export function toOrder(o: Order) { return o }\n",
			"parse.test.ts": `import { test, expect } from "popcan/test"` + "\n" + `import { toOrder } from "./parse"` + "\n" + `test("x", () => expect(toOrder({ id: "1" }).id).toBe("1"))` + "\n",
		}, nil},
		{"a widget no test measures", scripthost.Files{
			"index.ts":    head + strings.Replace(meta, `"db"`, `"db", "widgets"`, 1) + `export const go = fn({ why: "Go" }, () => 1)` + "\n",
			"widgets.tsx": `import { defineWidget } from "popcan"` + "\n" + `import { Face, Widget } from "popcan/widgets"` + "\n" + `export const a = defineWidget({ sizes: ["s"], render: () => <Widget title="A"><Face big="1" /></Widget> })` + "\n",
		}, []string{"widgets.tsx: No test measures the widgets of widgets.tsx"}},
		{"a widget module its test.ts measures", scripthost.Files{
			"index.tsx": `import { defineWidget, Face } from "popcan/widgets"` + "\n" + `export default defineWidget({ sizes: ["s"], render: () => <Face big="1" /> })` + "\n",
			"test.ts":   `import { test, testWidget } from "popcan/test"` + "\n" + `import widget from "./index.tsx"` + "\n" + `test("fits", () => testWidget(widget))` + "\n",
		}, nil},
		{"types in index.ts", scripthost.Files{
			"index.ts": "interface Row { id: string }\n" + head + meta + `export const go = fn({ why: "Go" }, () => 1)` + "\n",
		}, []string{"index.ts: Types belong in types.ts"}},
		{"a generic type alias in index.ts", scripthost.Files{
			"index.ts": head + meta + "export type Page<T> = { items: T[] }\n" + `export const go = fn({ why: "Go" }, () => 1)` + "\n",
		}, []string{"index.ts: Types belong in types.ts"}},
		{"a long index.ts", scripthost.Files{
			"index.ts": head + meta + `export const go = fn({ why: "Go" }, () => 1)` + "\n" + strings.Repeat("// x\n", 90),
		}, []string{"index.ts: index.ts has 93 lines"}},
		{"helpers no test imports", scripthost.Files{
			"index.ts":      meta + `export { go } from "./main"` + "\n",
			"main.ts":       head + `export const go = fn({ why: "Go" }, () => num("1"))` + "\n" + "export const num = (s: string): number => Number(s)\n",
			"other.test.ts": `import { test } from "popcan/test"` + "\n" + `test("x", () => {})` + "\n",
		}, []string{"main.ts: No test imports main.ts; add main.test.ts"}},
		{"a test that imports the file without an extension", scripthost.Files{
			"index.ts":         meta + `export { go } from "./lib/main"` + "\n",
			"lib/main.ts":      head + `export const go = fn({ why: "Go" }, () => num("1"))` + "\n" + "export function num(s: string) { return Number(s) }\n",
			"lib/main.test.ts": `import { test } from "popcan/test"` + "\n" + `import { num } from "./main"` + "\n" + `test("x", () => { num("1") })` + "\n",
		}, nil},
		{"parsing with no tests", scripthost.Files{
			"index.ts": `import { fn, traffic } from "popcan"` + "\n" + `export const meta = { name: "S", needs: ["traffic"] }` + "\n" + `export const go = fn({ why: "Go", needs: ["traffic"] }, () => traffic.json(1))` + "\n",
		}, []string{"index.ts: This reads a response but the skill has no tests"}},
		{"hand-written tables", scripthost.Files{
			"index.ts": head + meta + `export const go = fn({ why: "Go", needs: ["db"] }, () => db.exec("s", "CREATE TABLE IF NOT EXISTS t (id TEXT)"))` + "\n",
		}, []string{"index.ts: db.table creates, migrates and upserts"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, ps, err := e.svc.CheckProblems(t.Context(), c.files)
			if err != nil {
				t.Fatal(err, ps)
			}
			got := styleOf(t, ps)
			if len(got) != len(c.want) {
				t.Fatalf("got %q, want %q", got, c.want)
			}
			for i, w := range c.want {
				if !strings.HasPrefix(got[i], w) {
					t.Fatalf("got %q, want %q", got, c.want)
				}
			}
		})
	}
}

func TestSeedsFollowTheGuide(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if err := e.svc.Seed(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"com-greenleaf-example", "weather"} {
		files, _, err := e.svc.Repo().Files(slug, "")
		if err != nil {
			t.Fatal(err)
		}
		_, _, ps, err := e.svc.CheckProblems(t.Context(), files)
		if got := styleOf(t, ps); err != nil || len(got) > 0 {
			t.Fatalf("%s: %q %v", slug, got, err)
		}
		if run := e.svc.TestFiles(t.Context(), slug, files); run.Error != "" || slices.ContainsFunc(run.Results, func(r scripthost.TestOutcome) bool { return !r.OK }) {
			t.Fatalf("%s: %+v", slug, run)
		}
	}
}

func TestGuideStaysShort(t *testing.T) {
	t.Parallel()
	if n := len(strings.Fields(skills.Guide)); n > 450 {
		t.Fatalf("the guide has %d words", n)
	}
	guide := skills.Guide
	for _, want := range []string{"types.ts", "parse.ts", "*.test.ts", "skills_fixture", "db.table", "fixtures/traffic.json"} {
		if !strings.Contains(guide, want) {
			t.Errorf("the guide lost %s", want)
		}
	}
}
