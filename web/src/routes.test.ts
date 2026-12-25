import { expect, test } from "bun:test"
import { ROUTES } from "./routes"

test("routes of one section share one page so moving between them keeps its state, but a chat is a page of its own", () => {
  const bySection = new Map<string, unknown>()
  const split: string[] = []
  for (const r of ROUTES) {
    if (r.path === "/agent/:id") continue
    const seen = bySection.get(r.section)
    if (seen === undefined) bySection.set(r.section, r.page)
    else if (seen !== r.page) split.push(r.path)
  }
  expect(split).toEqual([])
})
