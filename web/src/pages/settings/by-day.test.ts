import { expect, test } from "bun:test"
import { groupDays } from "./by-day"

const now = new Date(2026, 11, 5, 15).getTime()
const at = (day: number, hour: number) => new Date(2026, 11, day, hour).getTime() / 1000

test("entries of one day stand together in the order they came", () => {
  const days = groupDays([at(5, 14), at(5, 9), at(4, 23), at(1, 8)], (x) => x, now)
  expect(days.map(([, items]) => items.length)).toEqual([2, 1, 1])
  expect(days[0]![1]).toEqual([at(5, 14), at(5, 9)])
  expect(days[1]![0]).toBe("Yesterday")
})
