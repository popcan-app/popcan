import { expect, test } from "bun:test"
import { supportUrl } from "./support"

test("supportUrl builds a clean https link", () => {
  expect(supportUrl("https://pay.example.test/give?x=1#y", 1500, "EUR", "month")).toBe(
    "https://pay.example.test/give?amount=1500&currency=EUR&period=month",
  )
  expect(supportUrl("https://pay.example.test", 499.6, "USD", "once")).toBe(
    "https://pay.example.test/?amount=500&currency=USD&period=once",
  )
})

test("supportUrl refuses anything but https", () => {
  expect(() => supportUrl("javascript:alert(1)", 1, "EUR", "once")).toThrow()
  expect(() => supportUrl("http://pay.example.test", 1, "EUR", "once")).toThrow()
})

test("supportUrl keeps a pay token only when asked and well formed", () => {
  expect(supportUrl("https://pay.example.test/give#t=abc.DEF_1-2~", 500, "EUR", "once", true)).toBe(
    "https://pay.example.test/give?amount=500&currency=EUR&period=once#t=abc.DEF_1-2~",
  )
  expect(supportUrl("https://pay.example.test/give#t=abc", 500, "EUR", "once")).toBe(
    "https://pay.example.test/give?amount=500&currency=EUR&period=once",
  )
  for (const hash of ["#t=", "#t=a b", "#x=abc", "#t=abc&evil=1", "#t=<script>"])
    expect(supportUrl(`https://pay.example.test/${hash}`, 1, "EUR", "once", true)).toBe(
      "https://pay.example.test/?amount=1&currency=EUR&period=once",
    )
  expect(() => supportUrl("https://user:pw@pay.example.test/#t=abc", 1, "EUR", "once", true)).toThrow()
})
