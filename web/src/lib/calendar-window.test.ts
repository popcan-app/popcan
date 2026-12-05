import { expect, test } from "bun:test"
import { daysFromCivil } from "@popcan/ui"
import { shiftAnchor, windowOf } from "./calendar-window"

const day = daysFromCivil(2026, 11, 9)

test("windows stay within the server's 400-day limit", () => {
  for (const mode of ["week", "month", "year"] as const) {
    const w = windowOf(mode, day, 0)
    expect(w.to).toBeGreaterThan(w.from)
    expect(w.to - w.from).toBeLessThanOrEqual(400 * 86400)
  }
  const week = windowOf("week", day, 0)
  expect(week.to - week.from).toBe(7 * 86400)
  expect(new Date(week.from * 1000).getUTCDay()).toBe(1)
})

test("shiftAnchor moves by the view", () => {
  expect(shiftAnchor("week", day, 1)).toBe(day + 7)
  expect(shiftAnchor("month", day, 1)).toBe(daysFromCivil(2027, 0, 1))
  expect(shiftAnchor("year", day, -1)).toBe(daysFromCivil(2025, 0, 1))
})
