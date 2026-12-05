import { expect, test } from "bun:test"
import { toCron } from "@popcan/ui"
import type { SkillRun } from "../api/api.gen"
import { fromCron, parseParams, runOfSkill, taskStatus, took } from "./tasks-model"

test("fromCron recognises the shapes the editor writes", () => {
  const cases: [string, ReturnType<typeof fromCron>][] = [
    ["*/15 * * * *", { kind: "interval", every: 15, unit: "minutes" }],
    ["0 * * * *", { kind: "interval", every: 1, unit: "hours" }],
    ["0 */2 * * *", { kind: "interval", every: 2, unit: "hours" }],
    ["30 8 * * *", { kind: "daily", at: 8 * 60 + 30 }],
    ["0 9 * * 7,1,1", { kind: "weekly", days: [0, 1], at: 9 * 60 }],
    ["0 9 1 * *", { kind: "cron", expression: "0 9 1 * *" }],
    ["61 9 * * *", { kind: "cron", expression: "61 9 * * *" }],
    ["0 9 * * 1-5", { kind: "cron", expression: "0 9 * * 1-5" }],
    ["", { kind: "cron", expression: "" }],
  ]
  for (const [expr, want] of cases) expect(fromCron(expr)).toEqual(want)
})

test("fromCron round-trips through toCron", () => {
  for (const expr of ["*/5 * * * *", "0 */3 * * *", "15 7 * * *", "0 18 * * 0,6"]) {
    expect(toCron(fromCron(expr))).toBe(expr)
  }
})

test("unknown statuses are dropped", () => {
  expect(taskStatus("done")).toBe("done")
  expect(taskStatus("<b>")).toBeUndefined()
  expect(taskStatus(undefined)).toBeUndefined()
})

test("skill runs map to timeline steps", () => {
  const run: SkillRun = {
    id: "run_1",
    caller: "owner",
    callerKind: "owner",
    display: 0,
    function: "check",
    logs: [],
    queuedAt: 100,
    startedAt: 110,
    ref: "weather#check",
    skill: "weather",
    status: "failed",
    steps: [
      { at: 111, label: "a" },
      { at: 112, label: "b" },
    ],
  }
  const v = runOfSkill(run)
  expect(v.steps.map((s) => s.status)).toEqual(["done", "failed"])
  expect(took(v, 120_000)).toBe(10_000)
  expect(took({ ...v, startedAt: 200, finishedAt: 100 }, 0)).toBe(0)
})

test("params must be a JSON object", () => {
  expect(parseParams("")).toEqual({ ok: true, value: undefined })
  expect(parseParams('{"a":1}')).toEqual({ ok: true, value: { a: 1 } })
  for (const bad of ["[1]", "null", "3", "{", "x".repeat(9000)]) expect(parseParams(bad).ok).toBe(false)
})
