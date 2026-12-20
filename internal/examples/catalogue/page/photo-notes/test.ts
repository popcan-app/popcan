import { test, expect, testWidget, testPage } from "popcan/test"
import widget, { db, add, all } from "./index.tsx"
import fixture from "./fixture.json"

test("fits", () => testWidget(widget))
test("the add page captures a photo", async () => {
  const p = await testPage(add)
  expect(p.blocks.some((b) => b.type === "capture")).toBe(true)
})
test("the grid shows the photos", async () => {
  for (const q of fixture.sql) db.exec(q)
  const p = await testPage(all)
  expect(p.blocks.some((b) => b.type === "grid")).toBe(true)
})
