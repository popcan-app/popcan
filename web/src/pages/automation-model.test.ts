import { expect, test } from "bun:test"
import type { SkillRun, TraceRecord } from "../api/api.gen"
import { failingNames, healthOf, inRun, optionLabel, patchLines, traceSteps } from "./automation-model"

const run = (over: Partial<SkillRun> = {}): SkillRun =>
  ({
    id: "run_1",
    skill: "promo",
    function: "claim",
    ref: "promo#claim",
    status: "failed",
    queuedAt: 100,
    finishedAt: 110,
    ...over,
  }) as SkillRun

const rec = (id: number, at: number, kind: string, data: unknown): TraceRecord => ({
  id,
  at,
  kind,
  data,
  blob: false,
  size: 0,
})

test("traceSteps keeps the run's records and labels each kind", () => {
  const records = [
    rec(1, 99_000, "lease", { event: "queued" }),
    rec(2, 100_500, "lease", { event: "granted" }),
    rec(3, 101_000, "step", { run: "run_1", step: 1, name: "open", ok: true, effect: true }),
    rec(4, 101_500, "flow", {
      method: "GET",
      host: "api.example.com",
      endpoint: "GET api.example.com/v2/promos",
      status: 200,
      resp: '{items:[2×{title:"Half off"}]}',
    }),
    rec(5, 102_000, "checkpoint", {
      run: "run_1",
      name: "promos",
      ok: false,
      kind: "ui-timeout",
      ms: 5000,
      file: "index.ts",
      line: 4,
    }),
    rec(6, 102_100, "failure", { run: "run_1", message: "no Promos", hint: "tab renamed?", file: "index.ts", line: 4 }),
    rec(7, 102_200, "signal", { event: "matched", kind: "code", channel: "sms", from: "Greenleaf", code: "<code 6>" }),
    rec(8, 102_300, "step", { run: "run_0", step: 1, name: "other run", ok: true }),
    rec(9, 102_400, "step", { run: "run_1", step: 2, name: "replayed", ok: true, skipped: true }),
    rec(10, 120_000, "action", { op: "devices.tap" }),
    rec(11, 102_500, "mystery", null),
  ]
  const steps = traceSteps(records, run())
  expect(steps.map((s) => s.id)).toEqual(["2", "3", "4", "5", "6", "7", "9", "11"])
  expect(steps.map((s) => s.status)).toEqual(["done", "done", "done", "failed", "failed", "done", "skipped", "done"])
  expect(steps[1]?.label).toBe("Step open")
  expect(steps[1]?.detail).toBe("Paid, sent or deleted something")
  expect(steps[2]?.detail).toBe('GET api.example.com/v2/promos 200 → {items:[2×{title:"Half off"}]}')
  expect(steps[3]).toMatchObject({ label: "Checkpoint promos", detail: "ui-timeout index.ts:4", durationMs: 5000 })
  expect(steps[4]).toMatchObject({ label: "Stopped: no Promos", detail: "tab renamed? · index.ts:4" })
  expect(steps[5]).toMatchObject({ label: "Code from sms", detail: "Greenleaf <code 6>" })
  expect(steps[6]?.label).toBe("Step replayed: recorded result reused")
  expect(steps[7]?.label).toBe("mystery")
})

const sessionLabel = (what: string) =>
  traceSteps([rec(1, 101_000, "session", { session: "work", for: what })], run())[0]?.label

test("a page or a request in a separate browser session says which", () => {
  expect(sessionLabel("page")).toBe("Opened a page in the browser session work")
  expect(sessionLabel("request")).toBe("Sent a request in the browser session work")
})

test("inRun leaves runs that are still going open-ended", () => {
  const live = run({ finishedAt: undefined, status: "running" })
  expect(inRun(rec(1, 5_000_000, "flow", {}), live)).toBe(true)
  expect(inRun(rec(1, 99_999, "flow", {}), live)).toBe(false)
  expect(inRun(rec(1, 5_000_000, "step", { run: "run_2" }), live)).toBe(false)
})

test("patchLines reads a unified diff", () => {
  const lines = patchLines(
    "diff --git a/index.ts b/index.ts\n--- a/index.ts\n+++ b/index.ts\n@@ -1,2 +1,2 @@\n keep\n-old\n+new",
  )
  expect(lines.map((l) => l.kind)).toEqual(["context", "context", "context", "context", "context", "remove", "add"])
  expect(lines.slice(4).map((l) => l.text)).toEqual(["keep", "old", "new"])
})

test("optionLabel translates the server's card options and keeps others", () => {
  expect(optionLabel("Revert")).toBe("Revert")
  expect(optionLabel("Send to review")).toBe("Send to review")
  expect(optionLabel("Accept")).toBe("Accept")
  expect(optionLabel("SPRING24")).toBe("SPRING24")
  expect(optionLabel("toString")).toBe("toString")
})

test("healthOf reports functions whose last finished run failed", () => {
  const runs = [
    run({ id: "r1", function: "claim", status: "failed", queuedAt: 10 }),
    run({ id: "r2", function: "claim", status: "done", queuedAt: 5 }),
    run({ id: "r3", function: "list", status: "done", queuedAt: 10 }),
    run({ id: "r4", function: "list", status: "failed", queuedAt: 5 }),
    run({ id: "r5", function: "list", status: "running", queuedAt: 20 }),
  ]
  const repair = { id: "rep_1", run: "r1", ref: "promo#claim", status: "running" as const, createdAt: 11 }
  expect(healthOf(runs, [repair])).toEqual({ failing: ["claim"], repair })
  expect(healthOf([], [])).toEqual({ failing: [], repair: undefined })
  expect(failingNames([undefined, "a", "", "b"])).toBe("a, b")
  expect(failingNames([])).toBeUndefined()
})
