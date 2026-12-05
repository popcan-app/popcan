import { expect, test } from "bun:test"
import pages from "../vendor/label/pages.json"
import spec from "./api/openapi.json"
import { expectedItems, parseCoverage, renderCoverage, STATUSES } from "./coverage"
import { ROUTES } from "./routes"

const md = await Bun.file(new URL("../../docs/COVERAGE.md", import.meta.url)).text()
const rows = parseCoverage(md)
const ops = new Set<string>()
for (const methods of Object.values(spec.paths as Record<string, Record<string, { operationId?: string }>>)) {
  for (const op of Object.values(methods)) if (op.operationId) ops.add(op.operationId)
}

test("every Pages story and control has a row in docs/COVERAGE.md", () => {
  const have = new Set(rows.map((r) => `${r.page} › ${r.item}`))
  const missing = expectedItems(pages).filter((e) => !have.has(`${e.page} › ${e.item}`))
  expect(missing.map((m) => `${m.page} › ${m.item}`)).toEqual([])
})

test("every row has a known status", () => {
  const bad = rows.filter((r) => !(STATUSES as readonly string[]).includes(r.status))
  expect(bad.map((r) => `${r.page} › ${r.item}: ${r.status}`)).toEqual([])
})

test("done and partial rows name a real route and real API operations", () => {
  const routes = new Set(ROUTES.map((r) => r.path))
  const bad: string[] = []
  for (const r of rows) {
    if (r.status !== "done" && r.status !== "partial") continue
    if (!routes.has(r.route)) bad.push(`${r.page} › ${r.item}: route ${r.route}`)
    for (const op of r.api
      .split(",")
      .map((s) => s.trim())
      .filter(Boolean)) {
      if (op !== "client" && !ops.has(op)) bad.push(`${r.page} › ${r.item}: op ${op}`)
    }
  }
  expect(bad).toEqual([])
})

test("rendering keeps panel-only rows and drops stale ones", () => {
  const page = { file: "x.stories.tsx", title: "Pages/X", stories: ["Default"], controls: [] }
  const out = renderCoverage(
    [page],
    [
      { page: "Pages/X", item: "story: Default", route: "/x", api: "client", status: "done" },
      { page: "Pages/X", item: "panel: Extra", route: "/x", api: "op", status: "done" },
      { page: "Pages/X", item: "story: Gone", route: "/x", api: "op", status: "done" },
    ],
    "# H",
  )
  expect(out).toContain("| panel: Extra | /x | op | done |")
  expect(out).not.toContain("Gone")
})

test("docs/COVERAGE.md is what the renderer writes", () => {
  const header = md.slice(0, md.indexOf("\n## "))
  expect(renderCoverage(pages, rows, header)).toBe(md)
})
