import { expect, mock, test } from "bun:test"
import type { LinkAchievement, UsageDay } from "../api/api.gen"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { earnedNote, spentNote } = await import("./sidebar")

const day = (at: string, cost: number) => ({ day: at, cost }) as UsageDay

test("the account menu says what today has cost, or its tokens while nothing had a price", () => {
  const daily = [day("2026-12-24", 9_000_000), day("2026-12-25", 400_000), day("2026-12-25", 20_000)]
  expect(spentNote({ today: "2026-12-25", daily, tokensToday: 9 })).toBe("$0.42 today")
  expect(spentNote({ today: "2026-12-25", daily: [], tokensToday: 12_000 })).toBe("12K tokens today")
  expect(spentNote({ today: "2026-12-25", daily: [], tokensToday: 0 })).toBeUndefined()
  expect(spentNote(undefined)).toBeUndefined()
})

test("the account menu says how many achievements are earned, and nothing while they are off", () => {
  const items = [{}, {}, {}] as LinkAchievement[]
  expect(earnedNote({ off: false, unlocked: 2, items })).toBe("2 of 3")
  expect(earnedNote({ off: true, unlocked: 2, items })).toBeUndefined()
  expect(earnedNote({ off: false, unlocked: 0, items: [] })).toBeUndefined()
})
