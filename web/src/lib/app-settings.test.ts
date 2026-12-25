import { expect, test } from "bun:test"
import {
  allowedLevels,
  batteryChoices,
  copyOf,
  GROUPS,
  isBattery,
  isLevel,
  listOf,
  sizeTotal,
  SPECIALS,
  toggled,
  toMiB,
} from "./app-settings"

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

test("setting lists keep the known items in a fixed order", () => {
  expect(listOf(" battery,exactAlarm,overlay", SPECIALS)).toEqual(["exactAlarm", "battery"])
  expect(listOf("", GROUPS)).toEqual([])
  for (const [value, item, on, want] of [
    ["exactAlarm,noHibernation,battery", "noHibernation", false, "exactAlarm,battery"],
    ["battery", "exactAlarm", true, "exactAlarm,battery"],
    ["battery,battery,evil", "battery", true, "battery"],
    ["", "battery", false, ""],
  ] as const) {
    expect(toggled(value, item, on, SPECIALS)).toBe(want)
  }
})

test("a copy is named in requests and cannot take unrestricted battery use", () => {
  expect(copyOf({})).toEqual({})
  expect(copyOf({ user: 0 })).toEqual({})
  expect(copyOf({ user: 10 })).toEqual({ user: 10 })
  expect(batteryChoices(0, "optimized")).toContain("unrestricted")
  expect(batteryChoices(10, "optimized")).toEqual(["optimized", "restricted"])
  expect(batteryChoices(10, "unrestricted")).toContain("unrestricted")
})
