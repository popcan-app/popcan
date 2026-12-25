import { expect, test } from "bun:test"
import { goodCode } from "./call-waits-model"

test("codes somebody can type", () => {
  for (const ok of ["123", "12 34 56", "123-456", "aB3dE6"]) expect(goodCode(ok)).toBe(true)
  for (const bad of ["", "12", "1234567890123", "12.34", "\u0661\u0662\u0663\u0664"]) expect(goodCode(bad)).toBe(false)
})
