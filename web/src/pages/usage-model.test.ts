import { expect, test } from "bun:test"
import type { UsageRow } from "../api/api.gen"
import { dailySeries, dayRange, hitRate, modelTotals, tokens } from "./usage-model"

const row = (kind: UsageRow["kind"], subject: string, model: string, input: number, output: number): UsageRow => ({
  kind,
  subject,
  model,
  input,
  output,
  cached: 0,
  requests: 1,
  failed: 0,
  seconds: 0,
})

test("tokens", () => {
  for (const [v, want] of [
    [0, "0"],
    [-5, "0"],
    [999, "999"],
    [1500, "1.5K"],
    [25_000, "25K"],
    [2_400_000, "2.4M"],
  ] as const)
    expect(tokens(v)).toBe(want)
})

test("hit rate never divides by zero", () => {
  expect(hitRate(0, 0)).toBe(0)
  expect(hitRate(25, 75)).toBe(75)
})

test("model totals keep only model rows, biggest first, stable on ties", () => {
  const m = modelTotals([
    row("task", "t1", "a", 100, 100),
    row("model", "anthropic", "small", 10, 0),
    row("model", "anthropic", "big", 50, 50),
    row("model", "anthropic", "also", 10, 0),
  ])
  expect(m.map((x) => x.model)).toEqual(["big", "also", "small"])
  expect(m[0]?.tone).toBe("primary")
})

test("day range covers from..today and is capped", () => {
  expect(dayRange("2026-02-27", "2026-03-02")).toEqual(["2026-02-27", "2026-02-28", "2026-03-01", "2026-03-02"])
  expect(dayRange("2026-03-02", "2026-03-01")).toEqual([])
  expect(dayRange("1900-01-01", "2026-01-01").length).toBe(400)
  expect(dayRange("garbage", "2026-01-01")).toEqual([])
})

test("daily series ignores unknown days and models", () => {
  const models = modelTotals([row("model", "p", "a", 1, 0), row("model", "p", "b", 2, 0)])
  const s = dailySeries(
    [
      { day: "2026-01-01", model: "a", input: 3, output: 1, cached: 0, requests: 1 },
      { day: "2026-01-02", model: "b", input: 5, output: 0, cached: 0, requests: 1 },
      { day: "2025-12-31", model: "a", input: 9, output: 0, cached: 0, requests: 1 },
      { day: "2026-01-02", model: "zzz", input: 9, output: 0, cached: 0, requests: 1 },
    ],
    models,
    ["2026-01-01", "2026-01-02"],
  )
  expect(s).toEqual([
    [0, 4],
    [5, 0],
  ])
})
