import { expect, test } from "bun:test"
import { has, keys, t } from "./index"

test("strings come from the vendored translations", () => {
  expect(keys().length).toBeGreaterThan(100)
  expect(has("shell.section.devices")).toBe(true)
  expect(t("shell.section.devices")).toBe("Devices")
  expect(t("shell.count.devices", { count: 1 })).toBe("1 device")
  expect(t("shell.count.devices", { count: 3 })).toBe("3 devices")
})

test("a missing key renders the key, never throws", () => {
  expect(t("nope.missing")).toBe("nope.missing")
})
