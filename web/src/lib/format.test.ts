import { expect, test } from "bun:test"
import { bytes, dayOf, preciseClock } from "./format"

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

test("setHourCycle switches clock formatting", async () => {
  const { clock, setHourCycle, currentHourCycle } = await import("./format")
  const at = new Date(2026, 11, 5, 15, 7).getTime() / 1000
  setHourCycle("h23")
  expect(clock(at)).toContain("15")
  setHourCycle("h12")
  expect(currentHourCycle()).toBe("h12")
  expect(clock(at)).toContain("03")
  setHourCycle("h23")
})

test("preciseClock shows seconds and milliseconds of local time", () => {
  const at = new Date(2026, 11, 5, 15, 7, 9, 42).getTime()
  expect(preciseClock(at)).toContain("07:09.042")
  expect(preciseClock(Number.NaN)).toBe("—")
})
