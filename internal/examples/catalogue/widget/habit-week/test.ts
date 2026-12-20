import type { Clock } from "popcan"
import { test, testWidget } from "popcan/test"
import widget, { db } from "./index.tsx"
import fixture from "./fixture.json"

const clock: Clock = {
  now: 1797757200000,
  zone: "UTC",
  date: "2026-12-20",
  time: "09:00",
  weekday: "sun",
  hour: 9,
  minute: 0,
}

test("fits on an empty week", () => testWidget(widget, { clock }))
test("fits with days done", async () => {
  for (const q of fixture.sql) db.exec(q)
  await testWidget(widget, { ...fixture, clock })
})
