import { expect, test } from "bun:test"
import { bytes, dayOf } from "./format"

test("dayOf groups by local calendar day", () => {
  const now = new Date(2026, 11, 5, 14, 0).getTime()
  expect(dayOf(new Date(2026, 11, 5, 0, 1).getTime() / 1000, now)).toBe("today")
  expect(dayOf(new Date(2026, 11, 4, 23, 59).getTime() / 1000, now)).toBe("yesterday")
  expect(dayOf(new Date(2026, 11, 3, 12, 0).getTime() / 1000, now)).toBe("earlier")
})

test("bytes scales units", () => {
  expect(bytes(10)).toBe("10 B")
  expect(bytes(2048)).toBe("2.0 KB")
  expect(bytes(5 * 1024 ** 3)).toBe("5.0 GB")
})
