export const FRAME_HEADER = 9
export const FLAG_KEYFRAME = 1

export interface VideoChunk {
  key: boolean
  timestamp: number
  data: Uint8Array
}

export function parseFrame(buf: ArrayBuffer): VideoChunk | null {
  if (buf.byteLength <= FRAME_HEADER) return null
  const view = new DataView(buf)
  const flags = view.getUint8(0)
  const timestamp = Number(view.getBigUint64(1))
  if (!Number.isSafeInteger(timestamp)) return null
  return { key: (flags & FLAG_KEYFRAME) !== 0, timestamp, data: new Uint8Array(buf, FRAME_HEADER) }
}

export function nalUnits(data: Uint8Array): Uint8Array[] {
  const out: Uint8Array[] = []
  let start = -1
  let i = 0
  while (i + 2 < data.length) {
    if (data[i] === 0 && data[i + 1] === 0 && data[i + 2] === 1) {
      if (start >= 0) out.push(trimZeros(data.subarray(start, i)))
      i += 3
      start = i
      continue
    }
    i++
  }
  if (start >= 0 && start < data.length) out.push(trimZeros(data.subarray(start)))
  return out.filter((n) => n.length > 0)
}

function trimZeros(n: Uint8Array): Uint8Array {
  let end = n.length
  while (end > 0 && n[end - 1] === 0) end--
  return n.subarray(0, end)
}

export function findSPS(data: Uint8Array): Uint8Array | null {
  return nalUnits(data).find((n) => (n[0] ?? 0x80) < 0x80 && ((n[0] ?? 0) & 0x1f) === 7) ?? null
}

const hex = (b: number) => b.toString(16).toUpperCase().padStart(2, "0")

export function codecFromSPS(sps: Uint8Array): string | null {
  const [head, profile, constraints, level] = sps
  if (head === undefined || profile === undefined || constraints === undefined || level === undefined) return null
  if ((head & 0x80) !== 0 || (head & 0x1f) !== 7 || profile === 0 || level === 0) return null
  return `avc1.${hex(profile)}${hex(constraints)}${hex(level)}`
}

export function sameBytes(a: Uint8Array | null, b: Uint8Array | null): boolean {
  if (a === b) return true
  if (!a || !b || a.length !== b.length) return false
  for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false
  return true
}
