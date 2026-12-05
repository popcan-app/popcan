import { expect, test } from "bun:test"
import { currentHourCycle } from "./format"
import { applyPrefs, glassBlur, shortcutsOn, sidebarWidth, startPath } from "./prefs"

test("glassBlur follows the switch and clamps", () => {
  expect(glassBlur(undefined)).toBe("28px")
  expect(glassBlur({ "appearance.blur": "12" })).toBe("12px")
  expect(glassBlur({ "appearance.blur": "999" })).toBe("40px")
  expect(glassBlur({ "appearance.blur": "-3" })).toBe("0px")
  expect(glassBlur({ "appearance.blur": "1e3" })).toBe("40px")
  expect(glassBlur({ "appearance.blur": "x" })).toBe("28px")
  expect(glassBlur({ "appearance.glass": "false", "appearance.blur": "20" })).toBe("0px")
})

test("sidebarWidth and shortcuts", () => {
  expect(sidebarWidth({})).toBe(276)
  expect(sidebarWidth({ "appearance.sidebarWidth": "300" })).toBe(300)
  expect(sidebarWidth({ "appearance.sidebarWidth": "9000" })).toBe(380)
  expect(shortcutsOn({})).toBe(true)
  expect(shortcutsOn({ "panel.shortcuts": "false" })).toBe(false)
})

test("startPath never leaves the panel", () => {
  expect(startPath(undefined, null)).toBeNull()
  expect(startPath({ "panel.openOn": "overview" }, "/inbox")).toBeNull()
  expect(startPath({ "panel.openOn": "devices" }, null)).toBe("/devices")
  expect(startPath({ "panel.openOn": "inbox" }, null)).toBe("/inbox")
  expect(startPath({ "panel.openOn": "last" }, "/skills/a")).toBe("/skills/a")
  for (const hostile of ["//evil.example", "https://evil.example", "javascript:alert(1)", "/", "", null]) {
    expect(startPath({ "panel.openOn": "last" }, hostile)).toBeNull()
  }
})

test("applyPrefs sets the blur variable and the clock", () => {
  const set: Record<string, string> = {}
  const root = { style: { setProperty: (k: string, v: string) => (set[k] = v) } } as unknown as HTMLElement
  applyPrefs(root, { "appearance.glass": "false", "panel.timeFormat": "12" })
  expect(set["--blur-glass"]).toBe("0px")
  expect(currentHourCycle()).toBe("h12")
  applyPrefs(root, { "panel.timeFormat": "24" })
  expect(currentHourCycle()).toBe("h23")
  applyPrefs(root, undefined)
})
