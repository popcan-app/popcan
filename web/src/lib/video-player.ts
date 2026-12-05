import { codecFromSPS, findSPS, parseFrame, sameBytes } from "./h264"

export const MAX_BACKLOG = 6
export const MAX_FAILURES = 3

export interface Decoder {
  configure: (codec: string) => void
  decode: (chunk: { type: "key" | "delta"; timestamp: number; data: Uint8Array }) => void
  backlog: () => number
  close: () => void
}

export type DecoderFactory = (output: (frame: VideoFrame) => void, error: () => void) => Decoder

export interface PlayerHooks {
  draw: (frame: VideoFrame) => void
  keyframe: () => void
  fatal: () => void
}

export class VideoPlayer {
  private decoder: Decoder | null = null
  private sps: Uint8Array | null = null
  private waitKey = true
  private failures = 0
  private closed = false
  private readonly make: DecoderFactory
  private readonly hooks: PlayerHooks

  constructor(make: DecoderFactory, hooks: PlayerHooks) {
    this.make = make
    this.hooks = hooks
  }

  push(buf: ArrayBuffer): void {
    if (this.closed) return
    const f = parseFrame(buf)
    if (!f) return
    if (f.key) {
      const sps = findSPS(f.data)
      if (sps && (!this.decoder || !sameBytes(sps, this.sps)) && !this.configure(sps)) return
    }
    const decoder = this.decoder
    if (!decoder || (this.waitKey && !f.key)) {
      this.hooks.keyframe()
      return
    }
    if (!f.key && decoder.backlog() > MAX_BACKLOG) {
      this.waitKey = true
      this.hooks.keyframe()
      return
    }
    try {
      decoder.decode({ type: f.key ? "key" : "delta", timestamp: f.timestamp, data: f.data })
      this.waitKey = false
    } catch {
      this.fail()
    }
  }

  close(): void {
    this.closed = true
    this.drop()
  }

  private configure(sps: Uint8Array): boolean {
    this.drop()
    const codec = codecFromSPS(sps)
    if (!codec) {
      this.fail()
      return false
    }
    let decoder: Decoder | null = null
    try {
      decoder = this.make(
        (frame) => this.output(decoder, frame),
        () => {
          if (this.decoder === decoder) this.fail()
        },
      )
      decoder.configure(codec)
    } catch {
      decoder?.close()
      this.fail()
      return false
    }
    this.decoder = decoder
    this.sps = sps.slice()
    this.waitKey = true
    return true
  }

  private output(decoder: Decoder | null, frame: VideoFrame): void {
    if (this.closed || decoder !== this.decoder) {
      frame.close()
      return
    }
    this.failures = 0
    this.hooks.draw(frame)
  }

  private drop(): void {
    const d = this.decoder
    this.decoder = null
    this.sps = null
    this.waitKey = true
    try {
      d?.close()
    } catch {
      return
    }
  }

  private fail(): void {
    this.drop()
    this.failures++
    if (this.failures >= MAX_FAILURES) {
      this.closed = true
      this.hooks.fatal()
      return
    }
    this.hooks.keyframe()
  }
}

export function webCodecsAvailable(): boolean {
  return typeof VideoDecoder === "function" && typeof EncodedVideoChunk === "function"
}

export const webCodecsDecoder: DecoderFactory = (output, error) => {
  const d = new VideoDecoder({ output, error: () => error() })
  return {
    configure: (codec) => d.configure({ codec, optimizeForLatency: true, hardwareAcceleration: "no-preference" }),
    decode: (c) => d.decode(new EncodedVideoChunk(c)),
    backlog: () => d.decodeQueueSize,
    close: () => {
      if (d.state !== "closed") d.close()
    },
  }
}
