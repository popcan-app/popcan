import { expect, test } from "bun:test"
import { ApiError } from "../../api/request"
import {
  actionProblem,
  confirmMatches,
  confirmPositions,
  DELETE_WORD,
  deleteConfirmed,
  EXPORT_LIFETIME,
  EXPORT_PATH,
  exportState,
  knownExport,
  phraseProblem,
  phraseReady,
  phraseWords,
} from "./link-id-model"

const e = (status: number, msg: string) => new ApiError(status, msg)
const twelve = "Abandon ability able about above absent absorb abstract absurd abuse access accident"

test("phraseWords normalises case and any whitespace", () => {
  expect(phraseWords(`  ${twelve.replaceAll(" ", "\n\t ")}  `)).toEqual(twelve.toLowerCase().split(" "))
  expect(phraseWords("")).toEqual([])
})

test("phraseReady wants exactly 12 words and a bounded length", () => {
  expect(phraseReady(twelve)).toBe(true)
  expect(phraseReady(twelve.split(" ").slice(0, 11).join(" "))).toBe(false)
  expect(phraseReady(`${twelve} zoo`)).toBe(false)
  expect(phraseReady(`${twelve} ${twelve}`)).toBe(false)
  expect(phraseReady(`${twelve}${" ".repeat(2000)}`)).toBe(false)
})

test("confirmPositions gives two distinct sorted positions for any random source", () => {
  for (const [r1, r2] of [
    [0, 0],
    [0.999999, 0.999999],
    [0.5, 0.5],
    [0.1, 0.95],
    [1, 1],
  ]) {
    const seq = [r1, r2]
    const [a, b] = confirmPositions(() => seq.shift() ?? 0)
    expect(a).toBeGreaterThanOrEqual(0)
    expect(b).toBeLessThan(12)
    expect(a).toBeLessThan(b)
  }
})

test("confirmMatches compares trimmed, case-folded answers", () => {
  const words = twelve.toLowerCase().split(" ")
  expect(confirmMatches(words, [0, 11], [" ABANDON ", "accident"])).toBe(true)
  expect(confirmMatches(words, [0, 11], ["abandon", "access"])).toBe(false)
  expect(confirmMatches(words, [0, 12], ["abandon", ""])).toBe(false)
  expect(confirmMatches(words, [0, 1], ["abandon"])).toBe(false)
})

test("phraseProblem reads the server's reason and never trusts odd positions", () => {
  expect(phraseProblem(e(422, "invalid recovery phrase (wordCount)"))).toEqual({ kind: "wordCount" })
  expect(phraseProblem(e(422, "invalid recovery phrase (checksum)"))).toEqual({ kind: "checksum" })
  expect(phraseProblem(e(422, "invalid recovery phrase (unknownWord:5)"))).toEqual({ kind: "unknownWord", position: 5 })
  expect(phraseProblem(e(422, "invalid recovery phrase (unknownWord:99)"))).toEqual({ kind: "wordCount" })
  expect(phraseProblem(e(422, "invalid recovery phrase (unknownWord:0)"))).toEqual({ kind: "wordCount" })
  expect(phraseProblem(e(422, "validation failed"))).toEqual({ kind: "wordCount" })
  expect(phraseProblem(e(409, "x"))).toEqual({ kind: "exists" })
  expect(phraseProblem(e(502, "x"))).toEqual({ kind: "other" })
  expect(phraseProblem(new Error("x"))).toEqual({ kind: "other" })
})

test("deleteConfirmed wants the shown word and nothing else", () => {
  expect(deleteConfirmed("delete")).toBe(true)
  expect(deleteConfirmed("  DELETE ")).toBe(true)
  expect(deleteConfirmed("")).toBe(false)
  expect(deleteConfirmed("delet")).toBe(false)
  expect(deleteConfirmed("delete now")).toBe(false)
  expect(deleteConfirmed("d​elete")).toBe(false)
  expect(deleteConfirmed("‮eteled")).toBe(false)
  expect(deleteConfirmed(`delete${" ".repeat(100)}`)).toBe(false)
  expect(DELETE_WORD).toBe("delete")
})

test("merge reuses the restore phrase check", () => {
  expect(phraseReady(twelve)).toBe(true)
  expect(phraseReady(`${twelve} ${twelve}`)).toBe(false)
  expect(phraseReady("x".repeat(5000))).toBe(false)
})

test("actionProblem maps statuses and ignores what the server wrote", () => {
  expect(actionProblem(e(422, "invalid input"))).toBe("phrase")
  expect(actionProblem(e(422, "<script>alert(1)</script>"))).toBe("phrase")
  expect(actionProblem(e(404, "not found"))).toBe("notReady")
  expect(actionProblem(e(410, "deleted"))).toBe("gone")
  expect(actionProblem(e(503, "later"))).toBe("busy")
  expect(actionProblem(e(409, "no ID"))).toBe("other")
  expect(actionProblem(e(502, "x"))).toBe("other")
  expect(actionProblem(new Error("x"))).toBe("other")
  expect(actionProblem(undefined)).toBe("other")
})

test("actionProblem tells an unpinned build and a merge's other ID apart", () => {
  expect(actionProblem(e(503, "later"), { pinned: false, op: "export" })).toBe("unpinned")
  expect(actionProblem(e(503, "later"), { pinned: true, op: "export" })).toBe("busy")
  expect(actionProblem(e(410, "deleted"), { pinned: true, op: "merge" })).toBe("goneEither")
  expect(actionProblem(e(410, "deleted"), { pinned: true, op: "delete" })).toBe("gone")
  expect(actionProblem(e(422, "x"), { pinned: false, op: "merge" })).toBe("phrase")
})

test("knownExport forgets a local request once the ID was deleted", () => {
  const at = 1_800_000_000
  expect(knownExport({ at, epoch: 0 }, 0, undefined)).toBe(at)
  expect(knownExport({ at, epoch: 0 }, 1, undefined)).toBeUndefined()
  expect(knownExport({ at, epoch: 0 }, 1, at + 5)).toBe(at + 5)
  expect(knownExport(undefined, 3, at)).toBe(at)
  expect(knownExport({ at: at + 9, epoch: 2 }, 2, at)).toBe(at + 9)
  expect(knownExport(undefined, 0, undefined)).toBeUndefined()
})

test("exportState is pending for 24 hours after a request", () => {
  const at = 1_800_000_000
  expect(exportState(undefined, at * 1000)).toEqual({ kind: "none" })
  expect(exportState(0, at * 1000)).toEqual({ kind: "none" })
  expect(exportState(-5, at * 1000)).toEqual({ kind: "none" })
  expect(exportState(Number.NaN, at * 1000)).toEqual({ kind: "none" })
  expect(exportState(at, at * 1000)).toEqual({ kind: "pending", since: at, until: at + EXPORT_LIFETIME })
  expect(exportState(at, (at + EXPORT_LIFETIME - 1) * 1000).kind).toBe("pending")
  expect(exportState(at, (at + EXPORT_LIFETIME) * 1000)).toEqual({ kind: "none" })
  expect(exportState(at + 60, at * 1000)).toEqual({ kind: "pending", since: at, until: at + 60 + EXPORT_LIFETIME })
})

test("the export download path is the link-id-export-download operation", async () => {
  const doc = (await import("../../api/openapi.json")).default as {
    paths: Record<string, Record<string, { operationId?: string }>>
  }
  const found = Object.entries(doc.paths).find(([, ops]) => ops.get?.operationId === "link-id-export-download")
  expect(found?.[0]).toBe(EXPORT_PATH)
})
