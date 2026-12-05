import { expect, test } from "bun:test"
import { MAX_BACKLOG, VideoPlayer, type Decoder, type DecoderFactory } from "./video-player"

const SPS = [0x67, 0x42, 0xe0, 0x1f, 0xab]
const SPS2 = [0x67, 0x42, 0xe0, 0x28, 0xab]
const PPS = [0x68, 0xce, 0x3c, 0x80]
const IDR = [0x65, 0x88, 0x84]
const P = [0x41, 0x9a, 0x02]

function frame(key: boolean, ts: number, ...nals: number[][]): ArrayBuffer {
  const payload: number[] = []
  for (const n of nals) payload.push(0, 0, 0, 1, ...n)
  const b = new Uint8Array(9 + payload.length)
  new DataView(b.buffer).setBigUint64(1, BigInt(ts))
  b[0] = key ? 1 : 0
  b.set(payload, 9)
  return b.buffer
}

interface Fake extends Decoder {
  codec: string
  chunks: { type: string; timestamp: number }[]
  closed: boolean
  queue: number
  emit: () => void
  fail: () => void
}

function setup(opts: { throwOnConfigure?: boolean } = {}) {
  const decoders: Fake[] = []
  const drawn: number[] = []
  let keyframes = 0
  let fatal = 0
  const make: DecoderFactory = (output, error) => {
    const d: Fake = {
      codec: "",
      chunks: [],
      closed: false,
      queue: 0,
      configure: (codec) => {
        if (opts.throwOnConfigure) throw new Error("unsupported")
        d.codec = codec
      },
      decode: (c) => d.chunks.push({ type: c.type, timestamp: c.timestamp }),
      backlog: () => d.queue,
      close: () => {
        d.closed = true
      },
      emit: () => output({ close: () => undefined, timestamp: drawn.length } as unknown as VideoFrame),
      fail: error,
    }
    decoders.push(d)
    return d
  }
  const player = new VideoPlayer(make, {
    draw: (f) => drawn.push(f.timestamp),
    keyframe: () => keyframes++,
    fatal: () => fatal++,
  })
  return { player, decoders, drawn, keyframes: () => keyframes, fatal: () => fatal }
}

test("waits for a keyframe, configures from its SPS and decodes in order", () => {
  const s = setup()
  s.player.push(frame(false, 1, P))
  expect(s.decoders).toHaveLength(0)
  expect(s.keyframes()).toBe(1)
  s.player.push(frame(true, 2, SPS, PPS, IDR))
  s.player.push(frame(false, 3, P))
  expect(s.decoders).toHaveLength(1)
  expect(s.decoders[0]?.codec).toBe("avc1.42E01F")
  expect(s.decoders[0]?.chunks).toEqual([
    { type: "key", timestamp: 2 },
    { type: "delta", timestamp: 3 },
  ])
  s.decoders[0]?.emit()
  expect(s.drawn).toEqual([0])
})

test("a new SPS reconfigures, the same SPS does not", () => {
  const s = setup()
  s.player.push(frame(true, 1, SPS, PPS, IDR))
  s.player.push(frame(true, 2, SPS, PPS, IDR))
  expect(s.decoders).toHaveLength(1)
  s.player.push(frame(true, 3, SPS2, PPS, IDR))
  expect(s.decoders).toHaveLength(2)
  expect(s.decoders[0]?.closed).toBe(true)
  expect(s.decoders[1]?.codec).toBe("avc1.42E028")
  s.decoders[0]?.emit()
  expect(s.drawn).toEqual([])
})

test("a decoder error asks for a keyframe and restarts at the next one", () => {
  const s = setup()
  s.player.push(frame(true, 1, SPS, PPS, IDR))
  s.decoders[0]?.fail()
  expect(s.decoders[0]?.closed).toBe(true)
  expect(s.keyframes()).toBe(1)
  s.player.push(frame(false, 2, P))
  expect(s.keyframes()).toBe(2)
  s.player.push(frame(true, 3, SPS, PPS, IDR))
  expect(s.decoders).toHaveLength(2)
  expect(s.decoders[1]?.chunks).toEqual([{ type: "key", timestamp: 3 }])
})

test("a backlog drops deltas until a keyframe", () => {
  const s = setup()
  s.player.push(frame(true, 1, SPS, PPS, IDR))
  const d = s.decoders[0]
  if (!d) throw new Error("no decoder")
  d.queue = MAX_BACKLOG + 1
  s.player.push(frame(false, 2, P))
  d.queue = 0
  s.player.push(frame(false, 3, P))
  s.player.push(frame(true, 4, SPS, PPS, IDR))
  s.player.push(frame(false, 5, P))
  expect(d.chunks.map((c) => c.timestamp)).toEqual([1, 4, 5])
  expect(s.keyframes()).toBe(2)
})

test("repeated failures give up so the page can fall back", () => {
  const s = setup({ throwOnConfigure: true })
  for (let i = 0; i < 5; i++) s.player.push(frame(true, i, SPS, PPS, IDR))
  expect(s.fatal()).toBe(1)
  s.player.push(frame(true, 9, SPS, PPS, IDR))
  expect(s.decoders.length).toBe(3)
})

test("junk frames are ignored and close stops output", () => {
  const s = setup()
  s.player.push(new ArrayBuffer(4))
  s.player.push(frame(true, 1, PPS, IDR))
  expect(s.decoders).toHaveLength(0)
  s.player.push(frame(true, 2, SPS, PPS, IDR))
  s.player.close()
  s.decoders[0]?.emit()
  expect(s.drawn).toEqual([])
  expect(s.decoders[0]?.closed).toBe(true)
})
