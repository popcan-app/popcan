import { expect, test } from "bun:test"
import type { TableColumn } from "../api/api.gen"
import { filterOf, gridColumns, opsFor } from "./view-table"

const col = (kind: TableColumn["kind"], name = "x"): TableColumn => ({ name, label: "X", kind })

test("columns are headed by their labels, and two with one label stay apart", () => {
  expect(gridColumns([col("date"), col("number", "y")])).toEqual([
    { name: "X", type: "time" },
    { name: "X (y)", type: "real" },
  ])
})

test("a filter takes only values of its column", () => {
  expect(filterOf(col("number"), "from", "2,5")).toEqual({ column: "x", op: "from", value: 2.5 })
  expect(filterOf(col("number"), "from", "1e9")).toBeUndefined()
  expect(filterOf(col("text"), "contains", "  ")).toBeUndefined()
  expect(filterOf(col("text"), "contains", " a ")).toEqual({ column: "x", op: "contains", value: "a" })
  expect(filterOf(col("bool"), "is", "no")).toEqual({ column: "x", op: "is", value: false })
  expect(filterOf(col("text"), "empty", "")).toEqual({ column: "x", op: "empty" })
  expect(filterOf(col("date"), "from", "tomorrow")).toBeUndefined()
})

test("to a day takes in the whole day", () => {
  const from = filterOf(col("date"), "from", "2026-03-29")?.value as number
  const to = filterOf(col("date"), "to", "2026-03-29")?.value as number
  expect(new Date(from * 1000).getHours()).toBe(0)
  expect(new Date((to + 1) * 1000).getDate()).toBe(30)
})

test("every kind of column has a filter", () => {
  for (const kind of ["text", "number", "date", "time", "bool"] as const) expect(opsFor(kind).length).toBeGreaterThan(1)
})
