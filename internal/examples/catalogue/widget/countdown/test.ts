import type { Clock } from "popcan"
import { test, testWidget } from "popcan/test"
import widget from "./index.tsx"

const clock: Clock = {
  now: 1797757200000,
  zone: "UTC",
  date: "2026-12-20",
  time: "09:00",
  weekday: "sun",
  hour: 9,
  minute: 0,
}

test("fits before the day", () => testWidget(widget, { clock }))
test("fits on the day", () => testWidget(widget, { clock, config: { title: "Holiday", date: "2026-12-20" } }))
test("fits with a long title", () =>
  testWidget(widget, { clock, config: { title: "Trip to the mountains", date: "2027-03-01" } }))
