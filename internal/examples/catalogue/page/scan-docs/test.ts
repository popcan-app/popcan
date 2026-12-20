import { test, expect, testWidget, testPage } from "popcan/test"
import widget, { db, scan } from "./index.tsx"
import fixture from "./fixture.json"

test("fits when empty", () => testWidget(widget))
test("fits with documents", async () => {
  for (const q of fixture.sql) db.exec(q)
  await testWidget(widget)
})
test("the page holds one capture", async () => {
  const p = await testPage(scan, { params: { mode: "qr" } })
  expect(p.blocks.filter((b) => b.type === "capture")).toHaveLength(1)
})
