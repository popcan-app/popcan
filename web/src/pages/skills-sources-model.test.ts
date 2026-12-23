import { expect, test } from "bun:test"
import type { SourceStatus } from "../api/api.gen"
import { ApiError } from "../api/request"
import { clock, dateTime } from "../lib/format"
import { sourceLine, startError } from "./skills-sources-model"

const now = new Date(2026, 11, 23, 12, 0, 0).getTime()
const at = now / 1000
const status = (over: Partial<SourceStatus> = {}): SourceStatus => ({
  source: "forecast",
  every: "30m",
  state: "fresh",
  updatedAt: at - 600,
  nextAt: at + 1200,
  attempts: 0,
  running: false,
  canRun: true,
  paused: false,
  ...over,
})

test("a fresh source shows its schedule, last success and next run", () => {
  expect(sourceLine(status(), now)).toEqual({
    name: "forecast",
    state: "Fresh",
    tone: "ok",
    every: "Every 30 minutes",
    last: `Last success ${clock(at - 600)}`,
    next: `Next run ${clock(at + 1200)}`,
    error: undefined,
    canRun: true,
  })
})

test("another day is named, not only its time", () => {
  const line = sourceLine(status({ every: "weekly", nextAt: at + 5 * 86_400, updatedAt: at - 2 * 86_400 }), now)
  expect(line.next).toBe(`Next run ${dateTime(at + 5 * 86_400)}`)
  expect(line.last).toBe(`Last success ${dateTime(at - 2 * 86_400)}`)
})

test("every state and reason has fixed words", () => {
  const states: SourceStatus["state"][] = ["waiting", "fresh", "stale", "offline", "broken", "repairing"]
  expect(new Set(states.map((state) => sourceLine(status({ state }), now).state)).size).toBe(states.length)
  const reasons = ["unreachable", "owner", "not-started", "too-large", "timeout", "unexpected", "code"] as const
  expect(new Set(reasons.map((reason) => sourceLine(status({ reason }), now).error)).size).toBe(reasons.length)
})

const next = (over: Partial<SourceStatus>) => sourceLine(status(over), now).next

test("the next run says why there is no time", () => {
  expect(next({ running: true })).toBe("Running")
  expect(next({ nextAt: undefined, canRun: false })).toBe("Does not run now")
  expect(next({ paused: true })).toBe("Next run when the connection is back")
  expect(next({ nextAt: at })).toBe("Next run soon")
})

test("run now waits for a run under way and for a module that can run", () => {
  expect(sourceLine(status({ running: true }), now).canRun).toBe(false)
  expect(sourceLine(status({ canRun: false }), now).canRun).toBe(false)
})

test("a refused start says so in fixed words", () => {
  expect(startError(new ApiError(409, "raw"))).toBe("It is running already, or the module cannot run now.")
  expect(startError(new ApiError(429, "raw"))).toBe("Too many runs are waiting. Try again in a minute.")
})
