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

test("fits", () => testWidget(widget, { clock }))
