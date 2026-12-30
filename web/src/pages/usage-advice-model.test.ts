import { expect, test } from "bun:test"
import type { UsageAdvice, UsageModel, UsageRow } from "../api/api.gen"
import { adviceFor, checkedText, costText, dearChat, hintDue, readHint, worthOf } from "./usage-advice-model"

const line = (over: Partial<UsageAdvice>): UsageAdvice => ({
  checkedOn: "2026-12-01",
  connection: "anthropic",
  for: "quick",
  model: "small",
  old: false,
  plan: false,
  why: "It is fast.",
  ...over,
})
const model = (name: string, input: number, output: number, over: Partial<UsageModel> = {}): UsageModel => ({
  model: name,
  aliases: [],
  can: [],
  levels: [],
  origin: "published",
  rates: { input, output },
  retired: false,
  tiers: [],
  ...over,
})
const row = (over: Partial<UsageRow>): UsageRow => ({
  kind: "chat",
  subject: "c1",
  model: "large",
  requests: 3,
  input: 1_000_000,
  output: 100_000,
  cached: 0,
  written: 0,
  cost: 6_000_000,
  saved: 0,
  plan: 0,
  failed: 0,
  seconds: 0,
  ...over,
})

const models = [model("large", 4e6, 2e7, { aliases: ["large-1"] }), model("small", 4e5, 2e6)]
const rows = [row({}), row({ kind: "model", subject: "anthropic" })]

test("each kind of work gets the advice that fits it, and only of its connection", () => {
  const all = [line({ for: "hard", model: "h" }), line({}), line({ connection: "openai" }), line({ for: "everyday" })]
  expect(adviceFor(all, "anthropic").map((a) => a.for)).toEqual(["quick", "everyday", "hard"])
  expect(adviceFor(all, "anthropic", "agent").map((a) => a.for)).toEqual(["everyday", "hard"])
  expect(adviceFor(all, "anthropic", "embedding")).toEqual([])
  expect(adviceFor(all, "compatible")).toEqual([])
})

test("old advice says so, and a plan is worth something instead of costing it", () => {
  expect(checkedText(line({}))).toBe("Checked on December 1, 2026")
  expect(checkedText(line({ old: true }))).toContain("may be out of date")
  expect(costText(line({}))).toBeUndefined()
  expect(costText(line({ cost: 20_000 }))).toContain("costs about $0.02")
  expect(costText(line({ cost: 20_000, plan: true }))).toContain("Your plan covers it.")
})

test("a cache price nobody knows is the price of input", () => {
  const used = { input: 0, output: 0, cached: 1_000_000, written: 1_000_000 }
  expect(worthOf(used, { input: 3e6, output: 9e6 })).toBe(6e6)
  expect(worthOf(used, { input: 3e6, output: 9e6, cacheRead: 0, cacheWrite: 1e6 })).toBe(1e6)
})

test("a dear chat gets a hint only when a quick model is clearly cheaper", () => {
  expect(dearChat("c1", rows, models, [line({})])).toEqual({ plan: false, spent: 6e6, model: "small", percent: 10 })
  expect(dearChat("c2", rows, models, [line({})])).toBeUndefined()
  expect(dearChat("c1", rows, models, [])).toBeUndefined()
  expect(dearChat("c1", rows, models, [line({ connection: "openai" })])).toBeUndefined()
  expect(dearChat("c1", rows, models, [line({ model: "large-1" })])).toBeUndefined()
  expect(dearChat("c1", [row({ cost: 900_000 }), rows[1]!], models, [line({})])).toBeUndefined()
  expect(dearChat("c1", rows, [models[0]!, model("small", 3e6, 1e7)], [line({})])).toBeUndefined()
})

test("a chat within a plan is measured by what it is worth", () => {
  const plan = [row({ cost: 0, plan: 1_100_000 }), rows[1]!]
  expect(dearChat("c1", plan, models, [line({})])).toMatchObject({ plan: true, spent: 6e6 })
})

test("the hint comes once a week, and never once it is turned off", () => {
  const week = 7 * 86_400_000
  expect(hintDue(readHint(null), week)).toBe(true)
  expect(hintDue(readHint("1000"), week)).toBe(false)
  expect(hintDue(readHint("1000"), week + 1000)).toBe(true)
  expect(hintDue(readHint("off"), week * 9)).toBe(false)
})
