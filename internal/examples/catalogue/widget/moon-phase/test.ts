import type { Clock } from "popcan"
import { test, expect, testWidget } from "popcan/test"
import widget, { phaseAt } from "./index.tsx"

const clock: Clock = {
  now: 1797757200000,
  zone: "UTC",
  date: "2026-12-20",
  time: "09:00",
  weekday: "sun",
  hour: 9,
  minute: 0,
}

test("a known full moon is near one half", () => {
  expect(Math.abs(phaseAt(Date.UTC(2024, 0, 25, 17, 54)) - 0.5) < 0.02).toBe(true)
})
test("fits", () => testWidget(widget, { clock }))
