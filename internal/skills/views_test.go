package skills_test

import (
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

const viewDB = `import { defineDatabase } from "popcan"
export const data = defineDatabase({
  migrations: ["CREATE TABLE orders (id TEXT PRIMARY KEY, shop TEXT NOT NULL, sum REAL NOT NULL)"],
  tables: { orders: { columns: { id: "text", shop: "text", sum: "real" } } },
})
`

const viewWidget = `import { defineWidget } from "popcan"
import { Widget, Face, Row } from "popcan/widgets"
import { data } from "./db"

export const orders = defineWidget({
  sizes: ["s", "m"],
  config: { title: "Orders" },
  render({ size, config }) {
    const rows = data.tables.orders.find({}, { orderBy: "id", limit: 3 })
    return (
      <Widget title={config.title}>
        <Face label={config.title} big={String(data.tables.orders.count())} title={size === "s" ? "open" : "open orders"}>
          {size !== "s" && rows.map((o) => <Row title={o.shop} value={String(o.sum)} />)}
        </Face>
      </Widget>
    )
  },
})
`

func viewSkill(more scripthost.Files) scripthost.Files {
	out := scripthost.Files{
		"index.ts": `import { fn } from "popcan"
import { data } from "./db"
export const meta = { name: "Shop", description: "d" }
export const sync = fn({ why: "Sync", needs: ["db"] }, () => data.tables.orders.upsert([{ id: "1", shop: "Corner", sum: 4.5 }]))
`,
		"db.ts":       viewDB,
		"widgets.tsx": viewWidget,
	}
	maps.Copy(out, more)
	return out
}

func saveAndApprove(t *testing.T, e env, slug string, files scripthost.Files) skills.Skill {
	t.Helper()
	sk, err := e.svc.Save(t.Context(), slug, files, "x", "Agent")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range sk.Functions {
		names = append(names, f.Name)
	}
	rv, err := e.svc.Review(t.Context(), slug)
	if err != nil {
		t.Fatal(err)
	}
	if sk, err = e.svc.ApproveAnyway(t.Context(), slug, names, rv.Shown); err != nil {
		t.Fatal(err)
	}
	return sk
}

func TestAViewIsRenderedFromItsDatabase(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	sk := saveAndApprove(t, e, "shop", viewSkill(nil))
	if len(sk.Functions) != 2 || sk.Functions[0].View == nil || strings.Join(sk.Functions[0].Needs, " ") != "db widgets" {
		t.Fatalf("%+v", sk.Functions)
	}
	if len(sk.Meta.Databases) != 1 || len(sk.Meta.Databases[0].Migrations) != 1 {
		t.Fatalf("%+v", sk.Meta.Databases)
	}
	out, err := e.svc.Render(ctx, "shop", "orders", nil, nil)
	if err != nil || !strings.Contains(string(out), `"big":"0"`) {
		t.Fatalf("over no database: %s %v", out, err)
	}
	if f, _ := e.data.Files(agentdata.Owner{Kind: "skill", ID: "shop"}); len(f) != 0 {
		t.Fatalf("a render made %v", f)
	}
	if _, err := e.svc.Call(ctx, owner, "shop#sync", nil, skills.Hooks{}); err != nil {
		t.Fatal(err)
	}
	if out, err = e.svc.Render(ctx, "shop", "orders", nil, nil); err != nil {
		t.Fatal(err)
	}
	var shown []struct {
		Size       string
		Definition struct{ Face json.RawMessage }
	}
	if err := json.Unmarshal(out, &shown); err != nil || len(shown) != 2 || shown[0].Size != "s" || !strings.Contains(string(shown[1].Definition.Face), "Corner") || strings.Contains(string(shown[0].Definition.Face), "Corner") {
		t.Fatalf("%s", out)
	}
	if err := e.data.KVSet(ctx, agentdata.Owner{Kind: "skill", ID: "shop"}, skills.ViewConfig, json.RawMessage(`{"title":"Open"}`), "x"); err != nil {
		t.Fatal(err)
	}
	if out, err = e.svc.Render(ctx, "shop", "orders", nil, nil); err != nil || !strings.Contains(string(out), `"title":"Open"`) {
		t.Fatalf("%s %v", out, err)
	}
	if _, err := e.svc.Call(ctx, owner, "shop#orders", nil, skills.Hooks{}); !errors.Is(err, skills.ErrInvalid) {
		t.Fatalf("a view ran like a function: %v", err)
	}
	if out, err := e.svc.Call(ctx, owner, "shop#orders", nil, skills.Hooks{DryRun: true}); err != nil || !strings.Contains(string(out), "Corner") {
		t.Fatalf("dry run: %s %v", out, err)
	}
}

func TestAViewCannotWriteOrReach(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"exec":       `db.exec("main", "DELETE FROM orders")`,
		"returning":  `db.query("main", "INSERT INTO orders VALUES ('9','x',1) RETURNING id")`,
		"table":      `data.tables.orders.delete({})`,
		"notify":     `notify.send("a", "b")`,
		"kv":         `kv.set("a", 1)`,
		"net":        `http.fetch("https://example.com/")`,
		"other data": `db.from("other").query("main", "SELECT 1")`,
		"attach":     `db.query("main", "ATTACH 'x' AS y")`,
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			src := strings.Replace(viewWidget, "defineWidget }", "defineWidget, db, kv, notify, http }", 1)
			src = strings.Replace(src, "const rows =", body+"\n    const rows =", 1)
			saveAndApprove(t, e, "shop", viewSkill(scripthost.Files{"widgets.tsx": src}))
			if _, err := e.svc.Call(t.Context(), owner, "shop#sync", nil, skills.Hooks{}); err != nil {
				t.Fatal(err)
			}
			if out, err := e.svc.Render(t.Context(), "shop", "orders", nil, nil); err == nil {
				t.Fatalf("it ran: %s", out)
			}
			r, err := e.data.Query(t.Context(), agentdata.Owner{Kind: "skill", ID: "shop"}, "main", "SELECT count(*) FROM orders", nil, agentdata.ModeRead)
			if err != nil || r.Rows[0][0] != int64(1) {
				t.Fatalf("%v %v", r, err)
			}
		})
	}
}

func TestAViewWaitsForTheOwner(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if _, err := e.svc.Save(t.Context(), "shop", viewSkill(nil), "x", "Agent"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Render(t.Context(), "shop", "orders", nil, nil); !errors.Is(err, skills.ErrNotApproved) {
		t.Fatalf("err = %v", err)
	}
}

const readsOther = `import { defineWidget, db } from "popcan"
import { Widget, Face } from "popcan/widgets"
export const sum = defineWidget({ sizes: ["s"], reads: ["shop"], render: () => {
  const orders = db.from("shop").table<{ id: string; sum: number; gone: string }>("main", "orders", { columns: { id: "text", sum: "real", gone: "text" } })
  return <Widget title="Sum"><Face title="Sum" big={String(orders.find({})[0]?.sum) + orders.find({})[0]?.gone} /></Widget>
} })
`

func TestReadingAnotherSkillNeedsTheOwner(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	saveAndApprove(t, e, "shop", viewSkill(nil))
	if _, err := e.svc.Call(ctx, owner, "shop#sync", nil, skills.Hooks{}); err != nil {
		t.Fatal(err)
	}
	files := scripthost.Files{"index.ts": `import { fn, db } from "popcan"
export const meta = { name: "Sum", description: "d" }
export const bad = fn({ why: "x", needs: ["db"] }, () => db.from("shop").query("main", "SELECT 1"))
export const good = fn({ why: "x", needs: ["db:read:shop"] }, () => db.from("shop").query("main", "SELECT sum FROM orders").rows)
export const write = fn({ why: "x", needs: ["db:read:shop"] }, () => db.from("shop").query("main", "DELETE FROM orders RETURNING id"))
`, "widgets.tsx": readsOther}
	saveAndApprove(t, e, "sums", files)
	if _, err := e.svc.Call(ctx, owner, "sums#bad", nil, skills.Hooks{}); !errors.Is(err, scripthost.ErrCapability) {
		t.Fatalf("err = %v", err)
	}
	if out, err := e.svc.Call(ctx, owner, "sums#good", nil, skills.Hooks{}); err != nil || string(out) != "[[4.5]]" {
		t.Fatalf("%s %v", out, err)
	}
	if _, err := e.svc.Call(ctx, owner, "sums#write", nil, skills.Hooks{}); err == nil {
		t.Fatal("a skill wrote into another one's data")
	}
	out, err := e.svc.Render(ctx, "sums", "sum", nil, nil)
	if err != nil || !strings.Contains(string(out), `"big":"4.5null"`) {
		t.Fatalf("%s %v", out, err)
	}
}

func TestOnlyTheOwnerOpensAnotherSkillsData(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	saveAndApprove(t, e, "shop", viewSkill(nil))
	index := `import { fn, db } from "popcan"
export const meta = { name: "Sum", description: "d" }
export const total = fn({ why: "x", needs: ["db"] }, () => db.query("main", "SELECT 1").rows)
`
	saveAndApprove(t, e, "sums", scripthost.Files{"index.ts": index})
	all := skills.CallerFor(auth.Principal{Kind: "token", TokenID: "t", Scopes: []string{"*"}})
	draft := func(src string) skills.ApplyResult {
		t.Helper()
		if _, _, err := e.svc.SaveDraft(ctx, all, "Agent", "sums", []skills.FileChange{{Path: "index.ts", Content: &src}}, false, "x"); err != nil {
			t.Fatal(err)
		}
		res, err := e.svc.ApplyDraft(ctx, all, "Agent", "sums", "")
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if res := draft(index + "\n"); !res.Applied {
		t.Fatalf("a change within the token's rights waited: %+v", res)
	}
	opens := strings.Replace(strings.Replace(index, `needs: ["db"]`, `needs: ["db:read:shop"]`, 1), "db.query(", `db.from("shop").query(`, 1)
	if res := draft(opens); !res.Review || res.Applied {
		t.Fatalf("a token with every right opened another skill's data without the owner: %+v", res)
	}
}

func TestADraftMigratesACopy(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	saveAndApprove(t, e, "shop", viewSkill(nil))
	if _, err := e.svc.Call(ctx, owner, "shop#sync", nil, skills.Hooks{}); err != nil {
		t.Fatal(err)
	}
	next := strings.Replace(strings.Replace(viewDB, `NOT NULL)"]`, `NOT NULL)", "ALTER TABLE orders ADD COLUMN paid INTEGER; UPDATE orders SET shop = 'Moved'"]`, 1), `sum: "real"`, `sum: "real", paid: "bool"`, 1)
	if _, ps, err := e.svc.SaveDraft(ctx, owner, "Owner", "shop", []skills.FileChange{{Path: "db.ts", Content: &next}}, false, "x"); err != nil {
		t.Log(ps)
		t.Fatal(err)
	}
	for _, ref := range []string{"shop#orders", "shop#sync"} {
		if out, err := e.svc.Call(ctx, owner, ref, nil, skills.Hooks{DryRun: true, Draft: true}); err != nil || ref == "shop#orders" && !strings.Contains(string(out), "Moved") {
			t.Fatalf("%s: %s %v", ref, out, err)
		}
	}
	files, err := e.data.Files(agentdata.Owner{Kind: "skill", ID: "shop"})
	if err != nil || len(files) != 1 || files[0].SchemaVersion != 1 {
		t.Fatalf("the live file moved: %+v %v", files, err)
	}
}

func TestTestWidget(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	files := viewSkill(scripthost.Files{"widgets.test.ts": `import { test, testWidget } from "popcan/test"
import { orders } from "./widgets"
test("fits", async () => { await testWidget(orders) })
test("cut", async () => { await testWidget(orders, { config: { title: "Orders of every shop in the old town" } }) })
`})
	if _, err := e.svc.Save(t.Context(), "shop", files, "x", "Agent"); err != nil {
		t.Fatal(err)
	}
	run, err := e.svc.Test(t.Context(), "shop")
	if err != nil || run.Error != "" || len(run.Results) != 2 {
		t.Fatalf("%+v %v", run, err)
	}
	if !run.Results[0].OK {
		t.Errorf("fits: %s", run.Results[0].Error)
	}
	if run.Results[1].OK || !strings.Contains(run.Results[1].Error, "cut") {
		t.Errorf("cut: %+v", run.Results[1])
	}
}

func TestBadViewsAndDatabasesAreRefused(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for name, files := range map[string]scripthost.Files{
		"attach":    {"db.ts": `import { defineDatabase } from "popcan"; export const data = defineDatabase({ migrations: ["ATTACH 'a' AS b; VACUUM"] })`},
		"file name": {"db.ts": `import { defineDatabase } from "popcan"; export const data = defineDatabase({ file: "../x", migrations: ["CREATE TABLE a(b)"] })`},
		"kv":        {"db.ts": `import { defineDatabase } from "popcan"; export const data = defineDatabase({ file: "kv", migrations: ["CREATE TABLE a(b)"] })`},
		"id":        {"widgets.tsx": strings.Replace(viewWidget, "sizes:", `id: "A B", sizes:`, 1)},
		"module":    {"widgets.tsx": strings.Replace(viewWidget, "sizes:", `reads: ["com.example.shop"], sizes:`, 1)},
	} {
		if _, err := e.svc.Save(t.Context(), "shop", viewSkill(files), "x", "Agent"); err == nil {
			t.Errorf("%s passed", name)
		}
	}
}
