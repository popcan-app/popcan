import { expect, test } from "bun:test"
import { allowedLevels, isBattery, isLevel, sizeTotal, toMiB } from "./app-settings"

test("levels keep their order and drop what the group does not allow", () => {
  expect(allowedLevels(["deny", "allow", "root"])).toEqual(["allow", "deny"])
  expect(allowedLevels([])).toEqual([])
  expect(isLevel("use")).toBe(true)
  expect(isLevel("sudo")).toBe(false)
  expect(isBattery("restricted")).toBe(true)
  expect(isBattery("turbo")).toBe(false)
})

test("storage totals ignore broken numbers", () => {
  expect(sizeTotal(undefined)).toBe(0)
  expect(sizeTotal({ package: "a", app: 1, data: 2, cache: 3 })).toBe(6)
  expect(sizeTotal({ package: "a", app: -5, data: Number.NaN, cache: 3 })).toBe(3)
  expect(toMiB(3 << 20)).toBe(3)
  expect(toMiB(1536 << 10)).toBe(1.5)
})
