import { test, expect, testWidget, testPage } from "popcan/test"
import widget, { db, books } from "./index.tsx"
import fixture from "./fixture.json"

test("fits when empty", () => testWidget(widget))
test("fits with books", async () => {
  for (const q of fixture.sql) db.exec(q)
  await testWidget(widget)
})
test("the page has two tabs", async () => {
  const p = await testPage(books)
  expect(p.blocks.some((b) => b.type === "tabs")).toBe(true)
})
