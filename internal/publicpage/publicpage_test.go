package publicpage

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost/typecheck"
	"github.com/popcan-app/popcan/internal/skills"
)

const tsconfig = `{"compilerOptions":{"strict":true,"noEmit":true,"target":"es2022","module":"esnext","moduleResolution":"bundler",
"lib":["es2022","dom","dom.iterable"],"types":[],"skipLibCheck":true,"jsx":"react-jsx","pretty":false},"include":["*.tsx","*.ts"]}`

func check(t *testing.T, page string) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	tsc := typecheck.Find("", wd)
	modules := filepath.Join(wd, "..", "..", "node_modules")
	if _, err := os.Stat(filepath.Join(modules, "@types", "react")); err != nil || tsc == "" {
		t.Skip("no TypeScript compiler or no types of React in node_modules")
	}
	dir := t.TempDir()
	if err := os.Symlink(modules, filepath.Join(dir, "node_modules")); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"tsconfig.json": tsconfig, "popcan.d.ts": skills.Declarations, "public.ts": Declarations, "index.tsx": page} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(t.Context(), tsc, "-p", "tsconfig.json")
	cmd.Dir = dir
	out, _ := cmd.CombinedOutput()
	return string(out)
}

func TestTheExampleHasNoTypeErrors(t *testing.T) {
	t.Parallel()
	if out := check(t, Booking); out != "" {
		t.Fatal(out)
	}
}

func TestInputAndOutputOfAServerFunctionAreTyped(t *testing.T) {
	t.Parallel()
	const head = `import { defineDatabase, s, server } from "popcan/public"
export const db = defineDatabase({ migrations: ["CREATE TABLE votes (id TEXT PRIMARY KEY)"], tables: { votes: { columns: { id: "text" } } } })
export const ask = server(
  { input: s.object({ id: s.string(), more: s.optional(s.integer()) }), output: s.object({ kind: s.enum(["a", "b"]), at: s.nullable(s.number()) }) },
  (input) => ({ kind: input.more === 1 ? "a" : "b", at: input.id.length }),
)
`
	good := head + `export const run = async (): Promise<["a" | "b", number | null]> => { const r = await ask({ id: "x" }); return [r.kind, r.at] }`
	if out := check(t, good); out != "" {
		t.Fatal(out)
	}
	for name, body := range map[string]string{
		"a row of an interface": `interface Row { id: string; tags: string[] }
const rows: Row[] = []
export const list = server({ input: s.object({}), output: s.array(s.object({ id: s.string(), tags: s.array(s.string()) })) }, async () => rows)`,
		"rows of a database": `export const list = server({ input: s.object({}), output: s.array(s.object({ id: s.nullable(s.string()) })) }, () => db.tables.votes.find().map((v) => ({ id: v.id ?? null })))`,
		"words in a list":    `export const list = server({ input: s.object({}), output: s.array(s.enum(["a", "b"])) }, async () => ["a", "b", "a"])`,
		"anything":           `export const list = server({ input: s.any(), output: s.any() }, (x) => ({ x }))`,
		"no input":           `export const n = server({ input: s.object({}), output: s.integer() }, () => 1); void n({})`,
	} {
		if out := check(t, head+body); out != "" {
			t.Errorf("%s: %s", name, out)
		}
	}
	for name, line := range map[string]string{
		"a missing field":    `void ask({ more: 1 })`,
		"a wrong field":      `void ask({ id: 1 })`,
		"an unknown field":   `void ask({ id: "x", other: 1 })`,
		"a wrong answer":     `void server({ input: s.object({}), output: s.array(s.integer()) }, () => ["x"])`,
		"no form of answers": `void server({ input: s.object({}) }, () => 1)`,
		"a wrong use":        `void ask({ id: "x" }).then((r) => r.kind === "c")`,
	} {
		if out := check(t, head+line); !strings.Contains(out, "index.tsx(7,") {
			t.Errorf("%s is no error on its line: %q", name, out)
		}
	}
}
