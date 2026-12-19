import { expect, test } from "bun:test"
import { freshAlerts, stillFlash, visualAlertsOn } from "./alerts"

test("each alert is shown once, and none that were there before the panel looked", () => {
  const seen = new Set<string>()
  const a = { id: "1", kind: "call" as const, app: "Phone", at: 1 }
  expect(freshAlerts([a], seen, true)).toEqual([])
  expect(freshAlerts([a, { id: "2", kind: "alarm", app: "Clock", at: 2 }], seen, false)).toEqual([
    {
      id: "phone:2",
      kind: "alarm",
      app: "Clock",
      title: undefined,
      phone: true,
    },
  ])
  expect(freshAlerts([a], seen, false)).toEqual([])
  expect(freshAlerts(undefined, seen, false)).toEqual([])
})

test("the flash keeps still when the panel or the system asks for less motion", () => {
  expect(stillFlash({ "a11y.reduceMotion": "on" }, false)).toBe(true)
  expect(stillFlash({ "a11y.reduceMotion": "off" }, true)).toBe(false)
  expect(stillFlash({}, true)).toBe(true)
  expect(stillFlash(undefined, false)).toBe(false)
})

test("alerts are off until the owner turns them on", () => {
  expect(visualAlertsOn(undefined)).toBe(false)
  expect(visualAlertsOn({ "a11y.visualAlerts": "true" })).toBe(true)
})
