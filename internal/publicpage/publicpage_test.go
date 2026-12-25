package publicpage_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/publicpage"
	"github.com/popcan-app/popcan/internal/scripthost/typecheck"
	"github.com/popcan-app/popcan/internal/skills"
)

func checker(t *testing.T) typecheck.Checker {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	c := typecheck.Checker{Bin: typecheck.Find("", wd), Decls: skills.Declarations, React: typecheck.FindReact("", wd)}
	if c.Bin == "" || c.React == "" {
		t.Skip("no TypeScript compiler or no types of React in node_modules")
	}
	return c
}

func check(t *testing.T, page string) string {
	t.Helper()
	ps, err := checker(t).CheckPage(t.Context(), page, publicpage.Declarations)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, p := range ps {
		_, _ = fmt.Fprintf(&b, "%s(%d,%d): %s\n", p.File, p.Line, p.Column, p.Message)
	}
	return b.String()
}

func TestTheExamplesHaveNoTypeErrors(t *testing.T) {
	t.Parallel()
	for name, page := range map[string]string{"booking": publicpage.Booking, "poll": publicpage.Poll, "contact": publicpage.Contact, "questions": publicpage.Questions} {
		if out := check(t, page); out != "" {
			t.Errorf("%s: %s", name, out)
		}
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
		"a model's answer": `import { ai, type CallError } from "popcan/public"
export const n = server({ input: s.object({}), output: s.integer(), needs: ["ai"] }, () => ai.extract({ input: "x", schema: s.object({ n: s.integer() }) }).n)
export const why = async () => { try { await n({}) } catch (e) { return (e as CallError).code === "often" } }`,
		"no input": `export const n = server({ input: s.object({}), output: s.integer() }, () => 1); void n({})`,
	} {
		if out := check(t, head+body); out != "" {
			t.Errorf("%s: %s", name, out)
		}
	}
	for name, line := range map[string]string{
		"a missing field":           `void ask({ more: 1 })`,
		"a wrong field":             `void ask({ id: 1 })`,
		"an unknown field":          `void ask({ id: "x", other: 1 })`,
		"a wrong answer":            `void server({ input: s.object({}), output: s.array(s.integer()) }, () => ["x"])`,
		"no form of answers":        `void server({ input: s.object({}) }, () => 1)`,
		"a wrong answer of a model": `import { ai } from "popcan/public"; ai.extract({ input: "x", schema: s.object({ n: s.integer() }) }).n.trim()`,
		"reading mail":              `import { mail } from "popcan/public"; mail.search()`,
		"drawing":                   `import { ai } from "popcan/public"; ai.image({ prompt: "x" })`,
		"an unknown code":           `void ask({ id: "x" }).catch((e: import("popcan/public").CallError) => e.code === "SECRET")`,
		"a wrong use":               `void ask({ id: "x" }).then((r) => r.kind === "c")`,
	} {
		if out := check(t, head+line); !strings.Contains(out, "index.tsx(7,") {
			t.Errorf("%s is no error on its line: %q", name, out)
		}
	}
}
