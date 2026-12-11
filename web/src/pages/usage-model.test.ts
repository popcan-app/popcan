import { expect, test } from "bun:test"
import type { Price, UsageRow } from "../api/api.gen"
import {
  budgetPercent,
  cachedPerRequest,
  cacheWarning,
  dailySeries,
  dayRange,
  hitRate,
  metricOf,
  modelTotals,
  money,
  perRun,
  priceState,
  tokens,
} from "./usage-model"

const row = (kind: UsageRow["kind"], subject: string, model: string, input: number, output: number): UsageRow => ({
  kind,
  subject,
  model,
  input,
  output,
  cached: 0,
  written: 0,
  cost: 0,
  saved: 0,
  requests: 1,
  failed: 0,
  seconds: 0,
  plan: 0,
})

const price = (model: string, input: number, name = ""): Price => ({
  model,
  name,
  input,
  output: input,
  cacheRead: 0,
  cacheWrite5m: 0,
  cacheWrite1h: 0,
  custom: false,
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
      { day: "2026-01-01", model: "a", input: 3, output: 1, cached: 0, requests: 1, cost: 7, plan: 0 },
      { day: "2026-01-02", model: "b", input: 5, output: 0, cached: 0, requests: 1, cost: 0, plan: 0 },
      { day: "2025-12-31", model: "a", input: 9, output: 0, cached: 0, requests: 1, cost: 0, plan: 0 },
      { day: "2026-01-02", model: "zzz", input: 9, output: 0, cached: 0, requests: 1, cost: 0, plan: 0 },
    ],
    models,
    ["2026-01-01", "2026-01-02"],
  )
  expect(s).toEqual([
    [0, 4],
    [5, 0],
  ])
})

test("money formats micro-dollars", () => {
  expect(money(0)).toBe("$0.00")
  expect(money(14_820_000)).toBe("$14.82")
  expect(money(Number.NaN)).toBe("$0.00")
})

test("price state tells free from unpriced", () => {
  const prices = [price("opus", 4), price("local", 0)]
  expect(priceState(prices, "opus")).toBe("priced")
  expect(priceState(prices, "local")).toBe("free")
  expect(priceState(prices, "mystery")).toBe("unpriced")
})

test("models sort by cost and take names from the price table", () => {
  const rows = [
    { ...row("model", "anthropic", "opus", 10, 10), cost: 100 },
    { ...row("model", "anthropic", "sonnet", 500, 500), cost: 50 },
    row("model", "lab", "local", 9000, 9000),
  ]
  const m = modelTotals(rows, [price("opus", 4, "Claude Opus 5.5"), price("sonnet", 2), price("local", 0)])
  expect(m.map((x) => x.model)).toEqual(["opus", "sonnet", "local"])
  expect(m[0]?.name).toBe("Claude Opus 5.5")
  expect(m[1]?.name).toBe("sonnet")
  expect(m[2]?.tone).toBe("muted")
  expect(metricOf(m)).toBe("cost")
  expect(metricOf(modelTotals([row("model", "p", "x", 1, 1)]))).toBe("tokens")
})

test("daily series can chart cost", () => {
  const models = modelTotals([{ ...row("model", "p", "a", 1, 0), cost: 7 }])
  expect(
    dailySeries(
      [{ day: "d", model: "a", input: 3, output: 1, cached: 0, requests: 1, cost: 7, plan: 0 }],
      models,
      ["d"],
      "cost",
    ),
  ).toEqual([[7]])
})

test("per run, cache size, warnings and budgets never divide by zero", () => {
  expect(perRun(0, 3)).toBeUndefined()
  expect(perRun(30, 0)).toBeUndefined()
  expect(perRun(30, 3)).toBe(10)
  expect(cachedPerRequest([])).toBe(0)
  expect(
    cachedPerRequest(modelTotals([{ ...row("model", "p", "a", 0, 0), cached: 300, written: 100, requests: 2 }])),
  ).toBe(200)
  expect(cacheWarning("never", 10, 100, 10)).toBeUndefined()
  expect(cacheWarning("40", 10, 0, 0)).toBeUndefined()
  expect(cacheWarning("40", 10, 90, 10)).toBe(40)
  expect(cacheWarning("40", 50, 50, 50)).toBeUndefined()
  expect(cacheWarning("", 10, 90, 10)).toBeUndefined()
  expect(budgetPercent(5, 0)).toBe(0)
  expect(budgetPercent(30, 20)).toBe(100)
  expect(budgetPercent(-1, 20)).toBe(0)
  expect(budgetPercent(14.82, 25)).toBe(59)
})

test("a plan's tokens are no money and stay apart from a key's on the same model", () => {
  const models = modelTotals(
    [{ ...row("model", "agent", "a", 9, 0), plan: 9 }, row("model", "anthropic", "a", 1, 0)],
    [price("a", 5)],
  )
  expect(models.map((m) => m.price)).toEqual(["plan", "priced"])
  const day = { day: "d", model: "a", input: 10, output: 0, cached: 0, requests: 2, cost: 7, plan: 9 }
  expect(dailySeries([day], models, ["d"])).toEqual([[9, 1]])
  expect(dailySeries([day], models, ["d"], "cost")).toEqual([[0, 7]])
})
