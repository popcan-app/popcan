import { expect, test } from "bun:test"
import type { Setting } from "../../api/api.gen"
import { parseDayLimit, presetChanges, presetOf, QUESTIONS, stepsLabel } from "./agent-policy-model"

const set = (values: Record<string, string>) =>
  new Map(Object.entries(values).map(([key, value]) => [key, { key, value } as Setting]))

const answers = (values: Record<string, string>) => (key: string) => values[key] ?? ""

test("a set of ready answers sets only answers that exist, and nothing twice", () => {
  for (const preset of ["ask", "alone"] as const) {
    const changes = presetChanges(answers({}), preset)
    for (const q of QUESTIONS) {
      const value = changes.find(([key]) => key === q.key)?.[1]
      expect(q.answers.map((a) => a.value)).toContain(value as string)
    }
    expect(presetChanges(answers(Object.fromEntries(changes)), preset)).toEqual([])
    expect(presetOf(answers(Object.fromEntries(changes)))).toBe(preset)
    expect(presetOf(answers({ ...Object.fromEntries(changes), "agents.spend": "limit" }))).toBeUndefined()
  }
  expect(presetChanges(answers({}), "alone")).toContainEqual(["agents.spend", "ask"])
  expect(presetChanges(answers({ "agents.work": "false" }), "alone").some(([key]) => key === "agents.work")).toBe(false)
})

test("a day limit is never empty", () => {
  for (const [text, want] of [
    ["5", "5"],
    ["0", "0"],
    ["007", "7"],
    ["", undefined],
    ["100001", undefined],
    ["-1", undefined],
  ] as const)
    expect(parseDayLimit(text)).toBe(want)
})

test("steps wait unless agents both send and delete on their own", () => {
  expect(stepsLabel(set({ "agents.send": "limit", "agents.delete": "yes" }))).toBe("approvals.preset.alone")
  expect(stepsLabel(set({ "agents.send": "limit", "agents.delete": "ask" }))).toBe("approvals.preset.ask")
  expect(stepsLabel(new Map())).toBe("approvals.preset.ask")
})
