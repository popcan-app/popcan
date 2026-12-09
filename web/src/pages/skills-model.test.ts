import { expect, test } from "bun:test"
import type { Skill, SkillRun } from "../api/api.gen"
import { commitsOf, outputOf, problemsOf, runSummary, splitId, template, treeOf, validSlug } from "./skills-model"

const skill = (slug: string): Skill => ({
  slug,
  commit: "c",
  treeHash: "t",
  updatedAt: 0,
  functions: [],
  meta: { name: slug, hosts: [], needs: [] },
})

test("slugs follow the server's rule", () => {
  expect(validSlug("weather-2", [])).toBe(true)
  for (const bad of ["", "2x", "Weather", "a_b", "types", "x".repeat(41), "weather"])
    expect(validSlug(bad, ["weather"])).toBe(false)
})

test("the template names the skill and exports one function", () => {
  const [f] = template("parcel-tracker")
  expect(f?.path).toBe("index.ts")
  expect(f?.content).toContain('name: "Parcel Tracker"')
})

test("tree lists only the open skill's files, folders first, dirty marked", () => {
  const t = treeOf(
    [skill("weather"), skill("greenleaf")],
    "weather",
    ["index.ts", "fixtures/http.json", "a.test.ts"],
    new Set(["weather/index.ts"]),
  )
  expect(t.map((n) => n.id)).toEqual(["greenleaf", "weather"])
  expect(t[0]?.children).toEqual([])
  const kids = t[1]?.children ?? []
  expect(kids.map((n) => n.name)).toEqual(["fixtures", "a.test.ts", "index.ts"])
  expect(kids[0]?.children?.[0]?.id).toBe("weather/fixtures/http.json")
  expect(kids[2]?.status).toBe("modified")
})

test("ids split into slug and path", () => {
  expect(splitId("weather")).toEqual({ slug: "weather", path: "" })
  expect(splitId("weather/fixtures/http.json")).toEqual({ slug: "weather", path: "fixtures/http.json" })
})

const run: SkillRun = {
  id: "run_1",
  caller: "owner",
  callerKind: "owner",
  display: 0,
  function: "today",
  logs: [
    { level: "info", text: "a" },
    { level: "warn", text: "b" },
    { level: "weird", text: "c" },
  ],
  queuedAt: 10,
  startedAt: 12,
  finishedAt: 15,
  ref: "weather#today",
  skill: "weather",
  status: "failed",
  error: "boom",
  steps: [],
}

test("runs and output", () => {
  const s = runSummary(run, (at) => `at${at}`)
  expect(s).toMatchObject({ result: "failed", durationMs: 3000, startedText: "at12", device: "—" })
  expect(
    runSummary({ ...run, status: "queued", startedAt: undefined, finishedAt: undefined }, String).durationMs,
  ).toBeNull()
  expect(outputOf(run).map((l) => l.level)).toEqual(["info", "warn", "info", "error"])
  expect(outputOf(undefined)).toEqual([])
})

test("problems from check errors and failed tests", () => {
  const p = problemsOf(
    "does not compile",
    {
      ranAt: 0,
      treeHash: "t",
      results: [
        { name: "ok", ok: true, millis: 1 },
        { name: "bad", ok: false, millis: 1, error: "nope" },
      ],
    },
    "weather/index.ts",
  )
  expect(p.map((x) => x.severity)).toEqual(["error", "warning"])
  expect(problemsOf(undefined, undefined, "x")).toEqual([])
})

test("commits", () => {
  const c = commitsOf([{ hash: "abc", message: "m", author: "Owner", at: 5, pushed: true }], (at) => `t${at}`)
  expect(c[0]).toMatchObject({ authorKind: "person", timeText: "t5" })
})
