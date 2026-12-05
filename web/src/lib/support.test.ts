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
