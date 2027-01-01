import { expect, test } from "bun:test"
import spec from "./api/openapi.json"
import { parseCoverage, STATUSES } from "./coverage"
import { memberPlace } from "./pages/member/paths"
import { ROUTES } from "./routes"

const md = await Bun.file(new URL("../../docs/COVERAGE.md", import.meta.url)).text()
const rows = parseCoverage(md)
const MEMBER = ["/invite", "/my-apps", "/my-apps/account", "/my-apps/messages", "/open/:app"]
const ops = new Set<string>()
for (const methods of Object.values(spec.paths as Record<string, Record<string, { operationId?: string }>>)) {
  for (const op of Object.values(methods)) if (op.operationId) ops.add(op.operationId)
}

test("every row says where it comes from and stands once", () => {
  const names = rows.map((r) => `${r.page} › ${r.item}`)
  expect(rows.length).toBeGreaterThan(200)
  expect(names.filter((_, i) => !/^(panel|design): ./.test(rows[i]?.item ?? ""))).toEqual([])
  expect(names.filter((name, i) => names.indexOf(name) !== i)).toEqual([])
})

test("every row has a known status", () => {
  const bad = rows.filter((r) => !(STATUSES as readonly string[]).includes(r.status))
  expect(bad.map((r) => `${r.page} › ${r.item}: ${r.status}`)).toEqual([])
})

test("done and partial rows name a real route and real API operations", () => {
  const routes = new Set([...ROUTES.map((r) => r.path), ...MEMBER])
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

test("the addresses of invited people are no page of the panel", () => {
  for (const path of MEMBER)
    expect([path, memberPlace(path.replace(":app", "films")) !== undefined]).toEqual([path, true])
})
