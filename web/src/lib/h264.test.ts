import { expect, test } from "bun:test"
import { codecFromSPS, findSPS, nalUnits, parseFrame, sameBytes } from "./h264"

const SPS = [0x67, 0x42, 0xe0, 0x1f, 0xab]
const PPS = [0x68, 0xce, 0x3c, 0x80]
const IDR = [0x65, 0x88, 0x84, 0x00]

function frame(flags: number, ts: number, payload: number[]): ArrayBuffer {
  const b = new Uint8Array(9 + payload.length)
  const v = new DataView(b.buffer)
  v.setUint8(0, flags)
  v.setBigUint64(1, BigInt(ts))
  b.set(payload, 9)
  return b.buffer
}

test("parseFrame reads flags, timestamp and payload", () => {
  const f = parseFrame(frame(1, 1500, [0, 0, 0, 1, ...IDR]))
  expect(f?.key).toBe(true)
  expect(f?.timestamp).toBe(1500)
  expect(Array.from(f?.data ?? [])).toEqual([0, 0, 0, 1, ...IDR])
  expect(parseFrame(frame(0, 2, [1]))?.key).toBe(false)
  expect(parseFrame(new ArrayBuffer(9))).toBeNull()
  expect(parseFrame(new ArrayBuffer(3))).toBeNull()
  const huge = new Uint8Array(10)
  huge.fill(0xff, 1, 9)
  expect(parseFrame(huge.buffer)).toBeNull()
})

test("nalUnits splits on 3- and 4-byte start codes and drops trailing zeros", () => {
  const data = new Uint8Array([9, 9, 0, 0, 0, 1, ...SPS, 0, 0, 1, ...PPS, 0, 0, 0, 0, 1, ...IDR, 0, 0, 1])
  expect(nalUnits(data).map((n) => Array.from(n))).toEqual([SPS, PPS, [0x65, 0x88, 0x84]])
  expect(nalUnits(new Uint8Array([1, 2, 3]))).toEqual([])
})

test("findSPS and codecFromSPS build the avc1 codec string", () => {
  const sps = findSPS(new Uint8Array([0, 0, 0, 1, ...SPS, 0, 0, 0, 1, ...PPS]))
  expect(sps && Array.from(sps)).toEqual(SPS)
  expect(codecFromSPS(new Uint8Array(SPS))).toBe("avc1.42E01F")
  expect(codecFromSPS(new Uint8Array([0x67, 0x64, 0x00, 0x28]))).toBe("avc1.640028")
  expect(findSPS(new Uint8Array([0, 0, 1, ...PPS, 0, 0, 1, 0xe7, 1, 2, 3]))).toBeNull()
  expect(codecFromSPS(new Uint8Array([0x67, 0x42]))).toBeNull()
  expect(codecFromSPS(new Uint8Array(PPS))).toBeNull()
  expect(codecFromSPS(new Uint8Array([0x67, 0, 0, 0x1f]))).toBeNull()
})

test("sameBytes", () => {
  expect(sameBytes(new Uint8Array([1, 2]), new Uint8Array([1, 2]))).toBe(true)
  expect(sameBytes(new Uint8Array([1, 2]), new Uint8Array([1, 3]))).toBe(false)
  expect(sameBytes(null, new Uint8Array([1]))).toBe(false)
  expect(sameBytes(null, null)).toBe(true)
})
