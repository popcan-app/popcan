package skills_test

import (
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/typecheck"
	"github.com/popcan-app/popcan/internal/skills"
)

const tableSkill = `import { fn, db } from "popcan"
import type { Order, Line } from "./types"
export const meta = { name: "Shop", needs: ["db"] }
export const orders = db.table<Order>("shop", "orders", { columns: { id: "text", ts: "int", sum: "real", paid: "bool", raw: "json" }, indexes: ["ts"] })
export const lines = db.table<Line>("shop", "lines", { columns: { order_id: "text", no: "int", item: "text" }, key: ["order_id", "no"], indexes: [["item"]] })
export const total = fn({ why: "Total", needs: ["db"] }, () => orders.find({}).reduce((a, o) => a + (o.sum ?? 0), 0))
`

const tableTypes = `export interface Order { id: string; ts: number; sum: number | null; paid: boolean; raw: { tags: string[] } | null }
export interface Line { order_id: string; no: number; item: string }
`

const tableTest = `import { test, expect } from "popcan/test"
import { db } from "popcan"
import { orders, lines, total } from "./index"

test("upsert, get and find", () => {
  expect(orders.upsert([
    { id: "a", ts: 3, sum: 1.5, paid: true, raw: { tags: ["x"] } },
    { id: "b", ts: 1, sum: 2, paid: false, raw: null },
    { id: "c", ts: 2, sum: null, paid: false, raw: null },
  ])).toBe(3)
  expect(orders.get("a")).toEqual({ id: "a", ts: 3, sum: 1.5, paid: true, raw: { tags: ["x"] } })
  expect(orders.get("zzz")).toBe(null)
  expect(orders.find({}, { orderBy: "ts desc" }).map(o => o.id)).toEqual(["a", "c", "b"])
  expect(orders.find({ ts: { gte: 2 } }, { orderBy: ["ts"] }).map(o => o.id)).toEqual(["c", "a"])
  expect(orders.find({ id: ["a", "b"], paid: false }).map(o => o.id)).toEqual(["b"])
  expect(orders.find({ sum: null }).map(o => o.id)).toEqual(["c"])
  expect(orders.find({ sum: { ne: null } }, { orderBy: "id", limit: 1, offset: 1 }).map(o => o.id)).toEqual(["b"])
  expect(orders.find({ id: [] })).toHaveLength(0)
  expect(orders.count()).toBe(3)
  expect(orders.count({ paid: true })).toBe(1)
})

test("a partial upsert keeps the other columns", () => {
  orders.upsert({ id: "a", sum: 9 })
  expect(orders.get("a")).toEqual({ id: "a", ts: 3, sum: 9, paid: true, raw: { tags: ["x"] } })
  expect(total({})).toBe(11)
})

test("update and delete", () => {
  expect(orders.update({ id: "b" }, { paid: true })).toBe(1)
  expect(orders.get("b")?.paid).toBe(true)
  expect(orders.delete({ ts: { lt: 2 } })).toBe(1)
  expect(orders.count()).toBe(2)
  expect(() => orders.delete(undefined as any)).toThrow()
})

test("composite keys and many rows in one transaction", () => {
  const many = []
  for (let i = 0; i < 250; i++) many.push({ order_id: "a", no: i, item: "item " + i })
  expect(lines.upsert(many)).toBe(250)
  expect(lines.count({ order_id: "a" })).toBe(250)
  expect(lines.get({ order_id: "a", no: 7 })).toEqual({ order_id: "a", no: 7, item: "item 7" })
  expect(() => lines.upsert([{ order_id: "b", no: 1, item: "ok" }, { order_id: "b", no: 2, item: { not: "text" } as any }])).toThrow()
  expect(() => lines.insert([{ order_id: "c", no: 1, item: "x" }, { order_id: "c", no: 1, item: "dup" }])).toThrow()
  expect(lines.count({ order_id: ["b", "c"] })).toBe(0)
})

test("upserts on one key keep their order when the columns change", () => {
  orders.upsert([{ id: "k", ts: 1, sum: 1 }, { id: "k", ts: 1, sum: 2, paid: true }, { id: "k", ts: 1, sum: 3 }])
  expect(orders.get("k")?.sum).toBe(3)
  expect(orders.get("k")?.paid).toBe(true)
  orders.delete({ id: "k" })
})

test("json columns match whole values only", () => {
  orders.upsert({ id: "j", ts: 0, sum: 0, paid: false, raw: { tags: ["a", "b"] } })
  expect(orders.find({ raw: { tags: ["a", "b"] } }).map(o => o.id)).toEqual(["j"])
  expect(() => orders.find({ raw: { like: "%a%" } } as any)).toThrow()
  // @ts-expect-error
  orders.find({ raw: [{ tags: ["a"] }] })
  orders.delete({ id: "j" })
})

test("unknown columns, operators and orders are refused with the column list", () => {
  let msg = ""
  try { orders.find({ nope: 1 } as any) } catch (e) { msg = String(e) }
  expect(msg).toContain("the columns are id, ts, sum, paid, raw")
  expect(() => orders.find({ ts: { between: 1 } } as any)).toThrow()
  expect(() => orders.find({}, { orderBy: "ts; DROP TABLE orders" as any })).toThrow()
  msg = ""
  try { orders.find({}, { limit: 5000 }) } catch (e) { msg = String(e) }
  expect(msg).toContain("limit must be an integer from 1 to 1000, got 5000; read more with offset or count()")
  expect(() => db.table("shop", "bad name", { columns: { id: "text" } })).toThrow()
  expect(() => db.table("shop", "x", { columns: { id: "varchar" as any } })).toThrow()
  expect(() => db.table("shop", "x", { columns: { a: "text" } })).toThrow()
})

test("a new column is added to an existing table", () => {
  db.exec("shop", "CREATE TABLE old (id TEXT PRIMARY KEY, name TEXT)")
  db.exec("shop", "INSERT INTO old (id, name) VALUES ('1', 'kept')")
  const t = db.table<{ id: string; name: string; seen: number }>("shop", "old", { columns: { id: "text", name: "text", seen: "int" } })
  t.upsert({ id: "1", seen: 5 })
  expect(t.get("1")).toEqual({ id: "1", name: "kept", seen: 5 })
  expect(db.query("shop", "SELECT name FROM pragma_index_list('lines')").rows.map(r => r[0])).toContain("lines_item")
  expect(db.query("shop", "SELECT name FROM pragma_index_list('orders')").rows.map(r => r[0])).toContain("orders_ts")
})

test("raw batches are one transaction", () => {
  db.exec("shop", "CREATE TABLE IF NOT EXISTS k (id TEXT PRIMARY KEY)")
  expect(() => db.batch("shop", [{ sql: "INSERT INTO k (id) VALUES (?)", params: ["1"] }, { sql: "INSERT INTO k (id) VALUES (?)", params: ["1"] }])).toThrow()
  expect(db.query("shop", "SELECT count(*) FROM k").rows[0][0]).toBe(0)
  expect(db.batch("shop", [{ sql: "INSERT INTO k (id) VALUES (?)", params: ["1"] }])[0].rowsAffected).toBe(1)
})
`

const otherFileTest = `import { test, expect } from "popcan/test"
import { orders } from "./index"
test("each test file starts with an empty database", () => { expect(orders.count()).toBe(0) })
`

func TestDBTableInSkillTests(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	files := scripthost.Files{"index.ts": tableSkill, "types.ts": tableTypes, "index.test.ts": tableTest, "other.test.ts": otherFileTest}
	run := e.svc.TestFiles(t.Context(), "shop", files)
	if run.Error != "" || len(run.Results) != 10 {
		t.Fatalf("%+v", run)
	}
	var failed []string
	for _, r := range run.Results {
		if !r.OK {
			failed = append(failed, r.Name+": "+r.Error)
		}
	}
	if len(failed) > 0 {
		t.Fatal(strings.Join(failed, "\n"))
	}
	wd, _ := os.Getwd()
	tsc := typecheck.Find("", wd)
	if tsc == "" {
		t.Skip("no TypeScript compiler in node_modules")
	}
	e.svc.SetTypeScript(tsc)
	_, _, problems, err := e.svc.CheckProblems(t.Context(), files)
	if err != nil || slices.ContainsFunc(problems, func(p skills.CodeProblem) bool { return strings.HasPrefix(p.Message, "TS") }) {
		t.Fatalf("%+v %v", problems, err)
	}
	bad := maps.Clone(files)
	bad["index.ts"] = strings.Replace(tableSkill, `raw: "json" }`, `}`, 1)
	if _, _, problems, _ = e.svc.CheckProblems(t.Context(), bad); !slices.ContainsFunc(problems, func(p skills.CodeProblem) bool { return strings.HasPrefix(p.Message, "TS") && p.File == "index.ts" }) {
		t.Fatalf("a row field without a column passes the type check: %+v", problems)
	}
}
