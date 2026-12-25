import { expect, test } from "bun:test"
import { PROFILES, profileSettings } from "./a11y-profiles"

test("every profile changes only accessibility settings, with values the server takes", () => {
  const allowed: Record<string, string[]> = {
    "a11y.mode": ["on"],
    "a11y.reading": ["visible"],
    "a11y.view": ["text"],
    "a11y.density": ["large"],
    "a11y.reduceMotion": ["on"],
    "a11y.contrast": ["more"],
  }
  for (const p of PROFILES) {
    const set = profileSettings(p)
    expect(Object.keys(set).length).toBeGreaterThan(0)
    for (const [k, v] of Object.entries(set)) expect(allowed[k]).toContain(v)
  }
  expect(profileSettings("screenReader")["a11y.view"]).toBe("text")
  expect(profileSettings("largeText")["a11y.mode"]).toBeUndefined()
  expect(PROFILES.filter((p) => profileSettings(p)["a11y.reading"] === "visible")).toEqual([
    "screenReader",
    "switch",
    "voice",
  ])
})
