import { expect, test } from "bun:test"
import type { Call } from "../../lib/call-wire"
import { goodCode, hearable, timeLeft } from "./call-waits-model"

const c = (patch: Partial<Call>) => ({ id: "a", wait: "w", state: "active", may: ["listen"], ...patch }) as Call

test("the time left of a wait", () => {
  expect(timeLeft(600_000, 0)).toBe("10:00")
  expect(timeLeft(61_500, 0)).toBe("1:02")
  expect(timeLeft(1, 0)).toBe("0:01")
  expect(timeLeft(5, 5)).toBeUndefined()
})

test("codes somebody can type", () => {
  for (const ok of ["123", "12 34 56", "123-456", "aB3dE6"]) expect(goodCode(ok)).toBe(true)
  for (const bad of ["", "12", "1234567890123", "12.34", "\u0661\u0662\u0663\u0664"]) expect(goodCode(bad)).toBe(false)
})

test("only an answered call of this wait can be heard", () => {
  expect(hearable([c({ wait: "x" }), c({ id: "b" })], "w")?.id).toBe("b")
  expect(hearable([c({ may: [] }), c({ state: "ended" })], "w")).toBeUndefined()
})
