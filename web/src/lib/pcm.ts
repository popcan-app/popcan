/** Sound as the server takes it: mono PCM16 little-endian at a fixed rate, made from the browser's float samples. */

export const LISTEN_RATE = 16_000
export const PHONE_RATE = 48_000

/** Resamples a stream of chunks, carrying the position between them so that the joins do not click. */
export class Resampler {
  private readonly step: number
  private readonly same: boolean
  private pos = 0
  private prev = 0

  constructor(from: number, to: number) {
    this.step = from / to
    this.same = from === to
  }

  push(input: Float32Array): Float32Array {
    if (input.length === 0) return new Float32Array(0)
    if (this.same) return input.slice()
    const at = (i: number) => (i < 0 ? this.prev : (input[i] ?? 0))
    const out: number[] = []
    let pos = this.pos
    while (pos <= input.length - 1) {
      const i = Math.floor(pos)
      const f = pos - i
      out.push(f === 0 ? at(i) : at(i) + (at(i + 1) - at(i)) * f)
      pos += this.step
    }
    this.pos = pos - input.length
    this.prev = input[input.length - 1] ?? 0
    return Float32Array.from(out)
  }
}

/** PCM16 little-endian bytes of float samples, clipped to the range. */
export function toPCM16(samples: Float32Array): ArrayBuffer {
  const out = new DataView(new ArrayBuffer(samples.length * 2))
  for (let i = 0; i < samples.length; i++) {
    const s = Math.max(-1, Math.min(1, samples[i] ?? 0))
    out.setInt16(i * 2, Math.round(s < 0 ? s * 0x8000 : s * 0x7fff), true)
  }
  return out.buffer
}

/** How loud the samples are, from 0 to 1, scaled so that ordinary speech fills most of it. */
export function level(samples: Float32Array): number {
  if (samples.length === 0) return 0
  let sum = 0
  for (const s of samples) sum += s * s
  return Math.min(1, Math.sqrt(sum / samples.length) * 6)
}

/** Collects samples into chunks of a fixed length, so that the socket sends a few messages a second. */
export class Chunker {
  private buf: number[] = []
  private readonly size: number

  constructor(size: number) {
    this.size = size
  }

  push(samples: Float32Array): Float32Array[] {
    for (const s of samples) this.buf.push(s)
    const out: Float32Array[] = []
    while (this.buf.length >= this.size) out.push(Float32Array.from(this.buf.splice(0, this.size)))
    return out
  }

  flush(): Float32Array | undefined {
    if (this.buf.length === 0) return undefined
    const rest = Float32Array.from(this.buf)
    this.buf = []
    return rest
  }
}
