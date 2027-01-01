package toolbox_test

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
)

const remarkWallet = `import { defineWallet } from "popcan"
import { data } from "./db"
export const card = defineWallet({
  render: () => {
    const offers = data.tables.offers.find().map((o) => ({ key: o.id, title: o.id, data: { category: o.category } }))
    return offers.length === 0 ? [] : [{
      key: "card", kind: "card" as const, title: "Greenleaf", offers,
      table: { title: "Purchases", table: "bought", columns: [{ name: "ts", kind: "date" as const }, { name: "total", kind: "number" as const }] /*row*/ },
    }]
  },
})
`

const remarkDB = `import { defineDatabase } from "popcan"
export const data = defineDatabase({
  migrations: [["CREATE TABLE offers (id TEXT PRIMARY KEY, category TEXT)", "CREATE TABLE bought (ts INTEGER, total REAL)"]],
  tables: { offers: { columns: { id: "text", category: "text" } } },
})
`

func TestTheAgentHearsWhatTheCardOfAShopLacks(t *testing.T) {
	t.Parallel()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	clock := func() time.Time { return time.Unix(1000, 0) }
	data := agentdata.New(t.TempDir(), clock)
	t.Cleanup(func() { _ = data.Close() })
	sk := skills.New(skills.MemoryRepo(clock), st.Q, runnertest.New(t), skills.Deps{Data: data}, clock)
	rs := runs.New(st.Q, sk, clock, runs.Config{})
	t.Cleanup(func() { _ = rs.Close() })
	box, err := toolbox.Default(toolbox.Deps{Skills: sk, Runs: rs, Data: data})
	if err != nil {
		t.Fatal(err)
	}
	e := env{box: box, sk: sk}
	save := func(c toolbox.Caller, offers int, category, row string) {
		t.Helper()
		files := []map[string]string{
			{"path": "index.ts", "content": "import type { Meta } from \"popcan\"\nexport const meta: Meta = { name: \"Shop\" }\n"},
			{"path": "db.ts", "content": remarkDB},
			{"path": "wallet.ts", "content": strings.Replace(remarkWallet, " /*row*/", row, 1)},
			{"path": "wallet.test.ts", "content": fmt.Sprintf("import { expect, test } from \"popcan/test\"\nimport { data } from \"./db\"\ntest(\"rows\", () => {\n  expect(data.tables.offers.upsert(Array.from({ length: %d }, (_, i) => ({ id: `o${i}`, category: %q })))).toBe(%d)\n})\n", offers, category, offers)},
		}
		b, _ := json.Marshal(map[string]any{"slug": "shop", "files": files})
		if got := callJSON(t, e, c, "skills_save", string(b)); len(got["problems"].([]any)) != 0 {
			t.Fatal(got["problems"])
		}
	}
	remarks := func(c toolbox.Caller, tool string) string {
		t.Helper()
		got := callJSON(t, e, c, tool, `{"slug":"shop"}`)
		if got["error"] != nil {
			t.Fatal(got)
		}
		b, _ := json.Marshal(got["remarks"])
		return string(b)
	}
	const row = `, row: { date: "ts", title: "ts", amount: "total" }`

	save(owner, 13, "", "")
	if got := remarks(owner, "skills_test"); !strings.Contains(got, "has 13 offers and none has a category") || !strings.Contains(got, "a date and a number but no row") {
		t.Fatal(got)
	}
	if got := remarks(owner, "skills_check"); got != "null" {
		t.Fatalf("remarks on a card that is not drawn yet: %s", got)
	}
	shop := agentdata.Owner{Kind: "skill", ID: "shop"}
	if _, err := data.Migrate(t.Context(), shop, "main", []string{"CREATE TABLE offers (id TEXT PRIMARY KEY, category TEXT);\nCREATE TABLE bought (ts INTEGER, total REAL)"}); err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		if _, err := data.Exec(t.Context(), shop, "main", "INSERT INTO offers VALUES (?, '')", []any{strconv.Itoa(i)}, agentdata.ModeWrite); err != nil {
			t.Fatal(err)
		}
	}
	if got := remarks(owner, "skills_check"); !strings.Contains(got, "has 20 offers") {
		t.Fatal(got)
	}
	discard := func(c toolbox.Caller) {
		t.Helper()
		if err := sk.DiscardDraft(c.Skills(), "shop"); err != nil {
			t.Fatal(err)
		}
	}
	discard(owner)
	save(author, 13, "", "")
	if got := remarks(author, "skills_check"); got != "null" {
		t.Fatalf("an agent without the rights of the view hears of the data: %s", got)
	}
	discard(author)

	for _, tc := range []struct {
		offers   int
		category string
	}{{12, ""}, {13, "dairy"}} {
		save(owner, tc.offers, tc.category, row)
		if got := remarks(owner, "skills_test"); got != "null" {
			t.Errorf("%+v: %s", tc, got)
		}
	}
}
