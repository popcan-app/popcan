import { expect, test } from "bun:test"
import { PHRASE_RATE, PHRASE_SECONDS, phraseWav, toBase64 } from "./phrase-wav"

const samples = (wav: Uint8Array) => {
  const v = new DataView(wav.buffer)
  return Array.from({ length: (wav.length - 44) / 2 }, (_, i) => v.getInt16(44 + 2 * i, true))
}

test("a phrase becomes a call-rate WAV file", () => {
  const wav = phraseWav([new Float32Array(24_000).fill(0.5), new Float32Array(24_000).fill(-0.5)], 48_000)
  const v = new DataView(wav.buffer)
  expect(new TextDecoder().decode(wav.subarray(0, 4))).toBe("RIFF")
  expect(v.getUint32(24, true)).toBe(PHRASE_RATE)
  expect(v.getUint32(40, true)).toBe(2 * PHRASE_RATE)
  const pcm = samples(wav)
  expect(pcm).toHaveLength(PHRASE_RATE)
  expect(pcm[0]).toBe(16_384)
  expect(pcm.at(-1)).toBe(-16_383)
})

test("rates that do not divide evenly, loud samples and long phrases stay in bounds", () => {
  const pcm = samples(phraseWav([new Float32Array(44_100 * 8).fill(2)], 44_100))
  expect(pcm).toHaveLength(PHRASE_RATE * PHRASE_SECONDS)
  expect(new Set(pcm)).toEqual(new Set([32_767]))
  expect(phraseWav([], 48_000)).toHaveLength(44)
})

test("base64 of more than one piece", () => {
  const bytes = Uint8Array.from({ length: 10_000 }, (_, i) => i % 256)
  expect(Uint8Array.from(atob(toBase64(bytes)), (c) => c.charCodeAt(0))).toEqual(bytes)
})
