export const PHRASE_RATE = 8000
export const PHRASE_SECONDS = 6

/** Turns recorded blocks into a mono WAV file of 16-bit PCM at the rate of a phone call, at most PHRASE_SECONDS long. */
export function phraseWav(blocks: readonly Float32Array[], rate: number): Uint8Array {
  const total = blocks.reduce((n, b) => n + b.length, 0)
  const all = new Float32Array(total)
  let at = 0
  for (const b of blocks) {
    all.set(b, at)
    at += b.length
  }
  const step = rate / PHRASE_RATE
  const n = Math.min(Math.floor(total / step), PHRASE_RATE * PHRASE_SECONDS)
  const out = new DataView(new ArrayBuffer(44 + 2 * n))
  const word = (offset: number, s: string) => {
    for (let i = 0; i < s.length; i++) out.setUint8(offset + i, s.charCodeAt(i))
  }
  word(0, "RIFF")
  out.setUint32(4, 36 + 2 * n, true)
  word(8, "WAVEfmt ")
  out.setUint32(16, 16, true)
  out.setUint16(20, 1, true)
  out.setUint16(22, 1, true)
  out.setUint32(24, PHRASE_RATE, true)
  out.setUint32(28, 2 * PHRASE_RATE, true)
  out.setUint16(32, 2, true)
  out.setUint16(34, 16, true)
  word(36, "data")
  out.setUint32(40, 2 * n, true)
  for (let i = 0; i < n; i++) {
    const from = Math.floor(i * step)
    const to = Math.max(from + 1, Math.min(Math.floor((i + 1) * step), total))
    let sum = 0
    for (let j = from; j < to; j++) sum += all[j] ?? 0
    const v = Math.max(-1, Math.min(1, sum / (to - from)))
    out.setInt16(44 + 2 * i, Math.round(v * 32767), true)
  }
  return new Uint8Array(out.buffer)
}

export function toBase64(bytes: Uint8Array): string {
  let s = ""
  for (let i = 0; i < bytes.length; i += 4096) s += String.fromCharCode(...bytes.subarray(i, i + 4096))
  return btoa(s)
}
