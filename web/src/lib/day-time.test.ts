import { expect, test } from "bun:test"
import { dayTime } from "./day-time"

test("a moment says its day, also one that is still to come", () => {
  const now = new Date(2026, 11, 5, 14, 0).getTime()
  const at = (day: number, hour: number) => dayTime(new Date(2026, 11, day, hour, 30).getTime() / 1000, now)
  expect(at(5, 9)).toMatch(/^today, /)
  expect(at(5, 23)).toMatch(/^today, /)
  expect(at(4, 9)).toMatch(/^yesterday, /)
  for (const other of [at(3, 9), at(6, 9)]) expect(other).not.toMatch(/today|yesterday/)
})
