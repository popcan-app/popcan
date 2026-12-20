import type { Clock } from "popcan"
import { test, expect, testWidget, testPage } from "popcan/test"
import widget, { db, month } from "./index.tsx"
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

test("fits when empty", () => testWidget(widget, { clock }))
test("fits with a month of expenses", async () => {
  for (const q of fixture.sql) db.exec(q)
  await testWidget(widget, { ...fixture, clock })
})
test("the page has stats, a chart and the table", async () => {
  const p = await testPage(month)
  expect(p.blocks.filter((b) => b.type === "widget")).toHaveLength(2)
  expect(p.blocks.some((b) => b.type === "table")).toBe(true)
})
