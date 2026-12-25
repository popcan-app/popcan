package publicpage_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/publicpage"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

func TestTheExamplesPassTheAnalysis(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for name, src := range map[string]string{"booking": publicpage.Booking, "contact": publicpage.Contact, "poll": publicpage.Poll, "questions": publicpage.Questions} {
		if ed := e.edit(t, "public/"+name+"/index.tsx", src); len(ed.Problems) != 0 {
			t.Errorf("%s: %+v", name, ed.Problems)
		}
	}
}

func TestAForgottenMarkShowsInTheDraft(t *testing.T) {
	t.Parallel()
	const page = `import { useState } from "react"
import { defineDatabase, kv, s, server as onServer } from "popcan/public"

export const meta = { title: "A page" }

export default function Page() {
  const [n, setN] = useState(0)
  return (
    <button type="button" onClick={() => void work({}).then(setN)}>
      {n}
    </button>
  )
}

export const store = defineDatabase({
  migrations: ["CREATE TABLE rows (id INTEGER PRIMARY KEY, day TEXT NOT NULL)"],
  tables: { rows: { columns: { id: "int", day: "text" } } },
})

export const work = onServer({ input: s.object({}), output: s.integer(), SPEC }, () => {
  CALL
  return 1
})
`
	for name, c := range map[string]struct{ spec, call, says string }{
		"a row":              {`needs: ["db"]`, `store.tables.rows.insert({ id: 1, day: "x" })`, "add mutates: true"},
		"a row, marked":      {`needs: ["db"], mutates: true`, `store.tables.rows.insert({ id: 1, day: "x" })`, ""},
		"a count":            {`needs: ["db"]`, `store.tables.rows.count({})`, ""},
		"SQL":                {`needs: ["db"]`, `store.run("DELETE FROM rows")`, "add mutates: true"},
		"a kept value":       {`needs: ["kv"]`, `kv.set("a", 1)`, "add mutates: true"},
		"a value with need":  {`needs: ["db"]`, `kv.get("a")`, `needs "kv"`},
		"a site not in meta": {`needs: ["net"]`, `void fetch("https://other.example/")`, "not in meta.hosts"},
	} {
		src := strings.NewReplacer("SPEC", c.spec, "CALL", c.call).Replace(page)
		before, _, _ := strings.Cut(src, c.call)
		line := strings.Count(before, "\n") + 1
		ps := newEnv(t).edit(t, "public/page/index.tsx", src).Problems
		if c.says == "" && len(ps) != 0 || c.says != "" && !slices.ContainsFunc(ps, func(p skills.CodeProblem) bool {
			return p.Line == line && p.Severity == scripthost.SeverityError && strings.Contains(p.Message, c.says)
		}) {
			t.Errorf("%s, line %d: %+v", name, line, ps)
		}
	}
}
