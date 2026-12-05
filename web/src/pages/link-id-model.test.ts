import { expect, test } from "bun:test"
import { ApiError } from "../api/request"
import { confirmMatches, confirmPositions, phraseProblem, phraseReady, phraseWords } from "./link-id-model"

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
