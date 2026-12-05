import { expect, test } from "bun:test"
import { code128, code128Patterns, qr, rsRemainder } from "./codes"

test("code 128 patterns are well formed", () => {
  expect(code128Patterns.length).toBe(107)
  for (const [i, p] of code128Patterns.entries()) {
    const sum = p.split("").reduce((a, b) => a + Number(b), 0)
    expect(sum).toBe(i === 106 ? 13 : 11)
  }
  expect(new Set(code128Patterns).size).toBe(107)
})

test("code 128 B encodes start, data, checksum and stop", () => {
  const bars = code128("PJJ123C")
  expect(bars.length).toBe(6 * 9 + 7)
  expect(bars.slice(0, 6).join("")).toBe("211214")
  expect(bars.slice(-7).join("")).toBe("2331112")
  expect(code128("")).toEqual([])
  expect(code128("é")).toEqual([])
})

test("reed-solomon matches the HELLO WORLD 1-M example", () => {
  const data = [32, 91, 11, 120, 209, 114, 220, 77, 67, 64, 236, 17, 236, 17, 236, 17]
  expect(rsRemainder(data, 10)).toEqual([196, 35, 39, 119, 235, 215, 231, 226, 93, 23])
})

test("qr picks the smallest version and draws finders", () => {
  const m = qr("2041881200421")
  expect(m.length).toBe(21)
  const row0 = m[0] ?? []
  expect(row0.slice(0, 7).every(Boolean)).toBe(true)
  expect(row0[7]).toBe(false)
  expect(m[13]?.[8]).toBe(true)
  expect(qr("x".repeat(100)).length).toBe(6 * 4 + 17)
  expect(qr("x".repeat(300))).toEqual([])
  expect(qr("")).toEqual([])
})
