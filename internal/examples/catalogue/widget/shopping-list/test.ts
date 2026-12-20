import { test, expect, testWidget, testPage } from "popcan/test"
import widget, { db, list } from "./index.tsx"
import fixture from "./fixture.json"

test("fits when empty", () => testWidget(widget))
test("fits with items", async () => {
  for (const q of fixture.sql) db.exec(q)
  await testWidget(widget)
})
test("the page adds with a field", async () => {
  const p = await testPage(list)
  expect(p.blocks.some((b) => b.type === "table")).toBe(true)
})
