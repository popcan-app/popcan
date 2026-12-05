import { expect, test } from "bun:test"
import {
  AUDIO_HEADER,
  audioPath,
  MAX_LATENCY,
  parseAudioNotice,
  playAt,
  splitPacket,
  START_DELAY,
} from "./device-audio"

test("audio notices are checked before the decoder sees them", () => {
  const ok = { type: "audio" as const, codec: "opus", sampleRate: 48000, channels: 2, opusHead: "T3B1c0hlYWQ=" }
  expect(parseAudioNotice(JSON.stringify(ok))).toEqual(ok)
  expect(parseAudioNotice(JSON.stringify({ type: "error", code: "unsupported" }))).toEqual({
    type: "error",
    code: "unsupported",
  })
  for (const bad of [
    { ...ok, codec: "aac" },
    { ...ok, sampleRate: 96000 },
    { ...ok, channels: 6 },
    { ...ok, opusHead: "a".repeat(5000) },
    { ...ok, opusHead: 1 },
  ]) {
    expect(parseAudioNotice(JSON.stringify(bad))).toBeUndefined()
  }
  expect(parseAudioNotice("{")).toBeUndefined()
  expect(parseAudioNotice("null")).toBeUndefined()
})

test("packets carry a big-endian timestamp and stay within bounds", () => {
  const buf = new ArrayBuffer(AUDIO_HEADER + 2)
  new DataView(buf).setBigUint64(0, 20000n)
  new Uint8Array(buf).set([7, 8], AUDIO_HEADER)
  const p = splitPacket(buf)
  expect(p?.pts).toBe(20000)
  expect(Array.from(p?.data ?? [])).toEqual([7, 8])
  expect(splitPacket(new ArrayBuffer(AUDIO_HEADER))).toBeUndefined()
  expect(splitPacket(new ArrayBuffer(AUDIO_HEADER + (64 << 10) + 1))).toBeUndefined()
})

test("playback keeps a short queue and restarts when it falls behind or runs ahead", () => {
  expect(playAt(10, 0)).toBe(10 + START_DELAY)
  expect(playAt(10, 10.1)).toBe(10.1)
  expect(playAt(10, 10 + MAX_LATENCY + 0.1)).toBe(10 + START_DELAY)
  expect(playAt(10, 9.9)).toBe(10 + START_DELAY)
})

test("audio path escapes the device id", () => {
  expect(audioPath("a/b")).toBe("/api/v1/devices/a%2Fb/audio")
})
