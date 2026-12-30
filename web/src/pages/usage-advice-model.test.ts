import { expect, test } from "bun:test"
import type { UsageAdvice } from "../api/api.gen"
import { adviceFor, checkedText, costText } from "./usage-advice-model"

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
