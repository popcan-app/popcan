import { expect, test } from "bun:test"
import { splitLines } from "./files"

test("splitLines trims, drops blanks and caps", () => {
  expect(splitLines(" a \n\n b\nc", 2)).toEqual(["a", "b"])
  expect(splitLines("", 5)).toEqual([])
})
