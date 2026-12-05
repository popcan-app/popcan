import { expect, test } from "bun:test"
import { dailyAt, dailySpec } from "./settings"

test("daily schedules round-trip", () => {
  expect(dailyAt("0 18 * * *")).toBe("18:00")
  expect(dailyAt("5 4 * * *")).toBe("04:05")
  expect(dailyAt("*/5 * * * *")).toBeUndefined()
  expect(dailyAt("99 1 * * *")).toBeUndefined()
  expect(dailySpec("04:05")).toBe("5 4 * * *")
  expect(dailySpec("24:00")).toBeUndefined()
  expect(dailySpec("")).toBeUndefined()
})
