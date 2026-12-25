import { expect, test } from "bun:test"
import { currentHourCycle } from "./format"
import {
  accessibilityOn,
  applyPrefs,
  contrast,
  density,
  forwardsTab,
  fullResolution,
  glassBlur,
  kitReducedMotion,
  reduceMotion,
  releaseKey,
  shortcutsOn,
  arrangement,
  sidebarWidth,
  startPath,
  startsAt,
} from "./prefs"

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
  expect(sidebarWidth({})).toBe(264)
  expect(sidebarWidth({ "appearance.sidebarWidth": "300" })).toBe(300)
  expect(sidebarWidth({ "appearance.sidebarWidth": "9000" })).toBe(380)
  expect(shortcutsOn({})).toBe(true)
  expect(shortcutsOn({ "panel.shortcuts": "false" })).toBe(false)
})

test("Develop opens on the changes until the phone is chosen, and is arranged as it was left", () => {
  expect(arrangement(undefined)).toEqual({
    side: "changes",
    bottom: "runs",
    panelOpen: true,
    panelHeight: 208,
    sideWidth: 304,
  })
  expect(
    arrangement({
      "develop.side": "phone",
      "develop.bottom": "x",
      "develop.panelOpen": "false",
      "develop.panelHeight": "9000",
      "develop.sideWidth": "350",
    }),
  ).toEqual({ side: "phone", bottom: "runs", panelOpen: false, panelHeight: 560, sideWidth: 350 })
})

test("only the bare address goes to the chosen page", () => {
  const prefs = { "panel.openOn": "inbox" }
  expect(startsAt("/", "/", prefs, null)).toBe("/inbox")
  expect(startsAt("/?prompt=Order%20milk", "/", prefs, null)).toBeNull()
  expect(startsAt("/", "/apps", prefs, null)).toBeNull()
})

test("startPath never leaves the panel", () => {
  expect(startPath(undefined, null)).toBeNull()
  expect(startPath({ "panel.openOn": "overview" }, "/inbox")).toBeNull()
  expect(startPath({ "panel.openOn": "phone" }, null)).toBe("/phone")
  expect(startPath({ "panel.openOn": "inbox" }, null)).toBe("/inbox")
  expect(startPath({ "panel.openOn": "last" }, "/skills/a")).toBe("/skills/a")
  for (const hostile of ["//evil.example", "https://evil.example", "javascript:alert(1)", "/", "", null]) {
    expect(startPath({ "panel.openOn": "last" }, hostile)).toBeNull()
  }
})

test("applyPrefs sets the blur variable and the clock", () => {
  const set: Record<string, string> = {}
  const root = {
    style: { setProperty: (k: string, v: string) => (set[k] = v) },
    setAttribute: (k: string, v: string) => (set[k] = v),
    removeAttribute: (k: string) => delete set[k],
  } as unknown as HTMLElement
  applyPrefs(root, { "appearance.glass": "false", "panel.timeFormat": "12" })
  expect(set["--blur-glass"]).toBe("0px")
  expect(currentHourCycle()).toBe("h12")
  applyPrefs(root, { "panel.timeFormat": "24" })
  expect(currentHourCycle()).toBe("h23")
  applyPrefs(root, undefined)
})

test("accessibility preferences fall back to the defaults on anything unknown", () => {
  expect([density(undefined), contrast(undefined), reduceMotion(undefined), releaseKey(undefined)]).toEqual([
    "comfortable",
    "system",
    "system",
    "ctrlBracket",
  ])
  const odd = {
    "a11y.density": "huge",
    "a11y.contrast": "max",
    "a11y.reduceMotion": "yes",
    "a11y.releaseKey": "ctrlEscape",
  }
  expect([density(odd), contrast(odd), reduceMotion(odd), releaseKey(odd)]).toEqual([
    "comfortable",
    "system",
    "system",
    "ctrlBracket",
  ])
  expect(kitReducedMotion(odd)).toBe("user")
  expect(kitReducedMotion({ "a11y.reduceMotion": "on" })).toBe("always")
  expect(kitReducedMotion({ "a11y.reduceMotion": "off" })).toBe("never")
  expect(accessibilityOn({ "a11y.mode": "on" })).toBe(true)
  expect(accessibilityOn({})).toBe(false)
  expect(forwardsTab({ "a11y.forwardTab": "true" })).toBe(true)
  expect(fullResolution({})).toBe(false)
})

test("applyPrefs marks the root for density, contrast and motion through the kit's attributes", () => {
  const set: Record<string, string> = {}
  const root = {
    style: { setProperty: () => undefined },
    setAttribute: (k: string, v: string) => (set[k] = v),
    removeAttribute: (k: string) => delete set[k],
  } as unknown as HTMLElement
  applyPrefs(root, { "a11y.density": "large", "a11y.contrast": "more", "a11y.reduceMotion": "on" })
  expect(set).toEqual({ "data-density": "large", "data-contrast": "more", "data-reduce-motion": "on" })
  applyPrefs(root, { "a11y.contrast": "standard" })
  expect(set).toEqual({ "data-contrast": "normal", "data-reduce-motion": "system" })
})
