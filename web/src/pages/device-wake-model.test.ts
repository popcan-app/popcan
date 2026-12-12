import { expect, test } from "bun:test"
import { isWakeInterval, wakeIntervals, wakeMinuteOptions, wakeSummary } from "./device-wake-model"

const at = (d: Date) => Math.floor(d.getTime() / 1000)

test("every interval the server accepts has a label and only those", () => {
  expect(wakeIntervals.map((w) => w.value)).toEqual(["off", "every15", "every30", "every60"])
  expect(isWakeInterval("every30")).toBe(true)
  expect(isWakeInterval("every5")).toBe(false)
})

test("a stored window length outside the choices stays selectable", () => {
  for (const [current, has] of [
    [3, true],
    [7, true],
    [0, false],
    [45, false],
  ] as const) {
    expect(wakeMinuteOptions(current).includes(current)).toBe(has)
  }
  expect(wakeMinuteOptions(7)).toEqual([1, 2, 3, 5, 7, 10, 15, 30])
})

test("the summary says when the device checks next and what the last check brought", () => {
  const next = at(new Date(2026, 11, 12, 14, 30))
  const last = at(new Date(2026, 11, 12, 14, 0))
  const wake = { active: false, nextAt: next, lastAt: last, lastNotes: 2 }
  const cases = [
    { mode: "always-on", wakeForPush: "every30", wake, want: undefined },
    { mode: "eco", wakeForPush: "off", wake, want: undefined },
    {
      mode: "eco",
      wakeForPush: "every30",
      wake: { active: true, lastNotes: 0 },
      want: "Checking for notifications now",
    },
    { mode: "on-demand", wakeForPush: "every30", wake: { active: false, lastNotes: 0 }, want: undefined },
  ] as const
  for (const c of cases) expect(wakeSummary(c)).toBe(c.want)
  const s = wakeSummary({ mode: "eco", wakeForPush: "every30", wake }) ?? ""
  expect(s).toContain("Next check at")
  expect(s).toContain("2 notifications")
})
