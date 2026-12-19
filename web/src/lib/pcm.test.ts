import { expect, test } from "bun:test"
import { Chunker, level, LISTEN_RATE, Resampler, toPCM16 } from "./pcm"

const sine = (n: number, rate: number, hz: number, from = 0) =>
  Float32Array.from({ length: n }, (_, i) => Math.sin((2 * Math.PI * hz * (i + from)) / rate))

test("48 kHz becomes 16 kHz with a third of the samples, chunk by chunk as in one piece", () => {
  const whole = new Resampler(48_000, LISTEN_RATE).push(sine(4800, 48_000, 300))
  expect(whole.length).toBe(1600)
  const parts = new Resampler(48_000, LISTEN_RATE)
  const out: number[] = []
  for (let i = 0; i < 4800; i += 128) out.push(...parts.push(sine(Math.min(128, 4800 - i), 48_000, 300, i)))
  expect(out.length).toBe(1600)
  for (let i = 0; i < out.length; i++) expect(Math.abs((out[i] ?? 0) - (whole[i] ?? 0))).toBeLessThan(1e-6)
})

test("an odd rate keeps the tone and the length", () => {
  const r = new Resampler(44_100, LISTEN_RATE)
  let n = 0
  for (let i = 0; i < 100; i++) n += r.push(sine(441, 44_100, 200, i * 441)).length
  expect(Math.abs(n - LISTEN_RATE)).toBeLessThanOrEqual(1)
  const s = new Resampler(16_000, 16_000).push(Float32Array.of(0.5))
  expect([...s]).toEqual([0.5])
})

test("PCM16 is little-endian and clipped", () => {
  const v = new DataView(toPCM16(Float32Array.of(0, 1, -1, 2, -2, 0.5)))
  expect([0, 1, 2, 3, 4, 5].map((i) => v.getInt16(i * 2, true))).toEqual([0, 32767, -32768, 32767, -32768, 16384])
})

test("level is 0 for silence and grows with loudness up to 1", () => {
  expect(level(new Float32Array(100))).toBe(0)
  expect(level(new Float32Array(0))).toBe(0)
  const quiet = level(sine(1600, 16_000, 200).map((s) => s * 0.02))
  const loud = level(sine(1600, 16_000, 200).map((s) => s * 0.3))
  expect(quiet).toBeGreaterThan(0)
  expect(loud).toBe(1)
  expect(quiet).toBeLessThan(loud)
})

test("chunks have one size and the rest waits", () => {
  const c = new Chunker(4)
  expect(c.push(Float32Array.of(1, 2, 3))).toEqual([])
  expect(c.push(Float32Array.of(4, 5, 6, 7, 8, 9)).map((x) => Array.from(x))).toEqual([
    [1, 2, 3, 4],
    [5, 6, 7, 8],
  ])
  expect([...(c.flush() ?? [])]).toEqual([9])
  expect(c.flush()).toBeUndefined()
})
