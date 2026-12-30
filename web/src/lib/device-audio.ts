import { wsUrl } from "../api/request"

export const AUDIO_HEADER = 8
export const START_DELAY = 0.08
export const MAX_LATENCY = 0.5

export type AudioNotice = {
  type: "audio"
  codec: string
  sampleRate: number
  channels: number
  opusHead: string
}

export type SoundEnd = "unsupported" | "error" | "stopped"

export function audioPath(): string {
  return "/api/v1/device/audio"
}

export function audioAvailable(): boolean {
  return typeof AudioDecoder !== "undefined" && typeof AudioContext !== "undefined"
}

export function parseAudioNotice(text: string): AudioNotice | { type: "error"; code: string } | undefined {
  let v: unknown
  try {
    v = JSON.parse(text)
  } catch {
    return undefined
  }
  if (typeof v !== "object" || v === null) return undefined
  const o = v as Record<string, unknown>
  if (o["type"] === "error" && typeof o["code"] === "string") return { type: "error", code: o["code"] }
  const { codec, sampleRate, channels, opusHead } = o
  if (
    o["type"] !== "audio" ||
    codec !== "opus" ||
    typeof sampleRate !== "number" ||
    !(sampleRate > 0 && sampleRate <= 48000) ||
    (channels !== 1 && channels !== 2) ||
    typeof opusHead !== "string" ||
    opusHead.length > 2048
  ) {
    return undefined
  }
  return { type: "audio", codec, sampleRate, channels, opusHead }
}

export function splitPacket(buf: ArrayBuffer): { pts: number; data: Uint8Array } | undefined {
  if (buf.byteLength <= AUDIO_HEADER || buf.byteLength > AUDIO_HEADER + (64 << 10)) return undefined
  const pts = Number(new DataView(buf).getBigUint64(0))
  return { pts, data: new Uint8Array(buf, AUDIO_HEADER) }
}

export function playAt(now: number, next: number): number {
  if (next < now + 0.01 || next > now + MAX_LATENCY) return now + START_DELAY
  return next
}

function base64Bytes(s: string): Uint8Array {
  const bin = atob(s)
  const out = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
  return out
}

interface Listener {
  /** The phone's sound is on its way, though it may be silent. */
  begins?: () => void
  sound: (d: AudioData) => void
  end: (why: SoundEnd) => void
}

let source: { listeners: Set<Listener>; begun: () => boolean; close: () => void } | undefined

/** One connection and one decoder for all who listen to the phone in this tab. */
function open(): NonNullable<typeof source> {
  const sock = new WebSocket(wsUrl(audioPath()))
  sock.binaryType = "arraybuffer"
  const listeners = new Set<Listener>()
  let decoder: AudioDecoder | null = null
  const close = () => {
    if (source?.listeners === listeners) source = undefined
    if (decoder && decoder.state !== "closed") decoder.close()
    sock.close()
  }
  const stop = (why: SoundEnd) => {
    if (source?.listeners !== listeners) return
    close()
    for (const l of listeners) l.end(why)
  }
  sock.addEventListener("message", (ev: MessageEvent<ArrayBuffer | string>) => {
    if (typeof ev.data === "string") {
      const n = parseAudioNotice(ev.data)
      if (n?.type === "error") {
        stop(n.code === "unsupported" ? "unsupported" : "error")
        return
      }
      if (n?.type !== "audio") return
      decoder = new AudioDecoder({
        output: (d) => {
          for (const l of listeners) l.sound(d)
          d.close()
        },
        error: () => stop("error"),
      })
      decoder.configure({
        codec: "opus",
        sampleRate: n.sampleRate,
        numberOfChannels: n.channels,
        description: base64Bytes(n.opusHead),
      })
      for (const l of listeners) l.begins?.()
      return
    }
    const p = splitPacket(ev.data)
    if (!p || !decoder || decoder.state !== "configured") return
    decoder.decode(new EncodedAudioChunk({ type: "key", timestamp: p.pts, data: p.data }))
  })
  sock.addEventListener("close", () => stop("error"))
  return { listeners, begun: () => decoder !== null, close }
}

function listen(l: Listener): () => void {
  source ??= open()
  const from = source
  from.listeners.add(l)
  if (from.begun()) l.begins?.()
  return () => {
    from.listeners.delete(l)
    if (from.listeners.size === 0) from.close()
  }
}

function plane(d: AudioData, channel: number): Float32Array<ArrayBuffer> {
  const out = new Float32Array(d.numberOfFrames)
  d.copyTo(out, { planeIndex: channel, format: "f32-planar" })
  return out
}

/** The phone's sound as one channel of samples, without playing it. */
export function readDeviceAudio({
  begins,
  samples,
  end,
}: {
  begins: () => void
  samples: (block: Float32Array, rate: number) => void
  end: (why: SoundEnd) => void
}): () => void {
  return listen({
    begins,
    sound: (d) => {
      const mono = plane(d, 0)
      for (let ch = 1; ch < d.numberOfChannels; ch++)
        for (const [i, v] of plane(d, ch).entries()) mono[i] = (mono[i] ?? 0) + v
      if (d.numberOfChannels > 1) for (let i = 0; i < mono.length; i++) mono[i] = (mono[i] ?? 0) / d.numberOfChannels
      samples(mono, d.sampleRate)
    },
    end,
  })
}

export function startDeviceAudio(onEnd: (why: SoundEnd) => void): () => void {
  if (!audioAvailable()) {
    onEnd("unsupported")
    return () => undefined
  }
  const ctx = new AudioContext({ latencyHint: "interactive" })
  let next = 0
  let stopped = false
  const stop = (why: SoundEnd) => {
    if (stopped) return
    stopped = true
    unlisten()
    void ctx.close()
    onEnd(why)
  }
  const unlisten = listen({
    sound: (d) => {
      const buf = ctx.createBuffer(d.numberOfChannels, d.numberOfFrames, d.sampleRate)
      for (let ch = 0; ch < d.numberOfChannels; ch++) buf.copyToChannel(plane(d, ch), ch)
      const src = ctx.createBufferSource()
      src.buffer = buf
      src.connect(ctx.destination)
      const at = playAt(ctx.currentTime, next)
      src.start(at)
      next = at + buf.duration
    },
    end: stop,
  })
  void ctx.resume()
  return () => stop("stopped")
}
