export interface Lines {
  lines: string[]
  hidden: number
  clipped: boolean
}

export interface LineLimits {
  maxLines?: number
  maxLineLength?: number
}

export function splitLines(text: string, { maxLines = 2000, maxLineLength = 4000 }: LineLimits = {}): Lines {
  const limit = Math.max(0, Math.floor(Number.isFinite(maxLines) ? maxLines : 0))
  const width = Math.max(1, Math.floor(Number.isFinite(maxLineLength) ? maxLineLength : 1))
  const lines: string[] = []
  let clipped = false
  let start = 0
  let hidden = 0
  const end = text.endsWith("\r\n")
    ? text.length - 2
    : text.endsWith("\n") || text.endsWith("\r")
      ? text.length - 1
      : text.length
  if (text.length === 0) return { lines: [""], hidden: 0, clipped: false }
  while (start <= end) {
    let stop = start
    while (stop < end && text[stop] !== "\n" && text[stop] !== "\r") stop += 1
    if (lines.length < limit) {
      if (stop - start > width) {
        lines.push(text.slice(start, start + width))
        clipped = true
      } else {
        lines.push(text.slice(start, stop))
      }
    } else {
      hidden += 1
    }
    if (stop >= end) break
    start = text[stop] === "\r" && text[stop + 1] === "\n" ? stop + 2 : stop + 1
  }
  return { lines, hidden, clipped }
}

export interface Segment {
  start: number
  text: string
  hidden?: string
}

function isInvisible(code: number): boolean {
  return (
    (code < 0x20 && code !== 0x09) ||
    (code >= 0x7f && code <= 0x9f) ||
    code === 0x061c ||
    (code >= 0x200b && code <= 0x200f) ||
    (code >= 0x202a && code <= 0x202e) ||
    (code >= 0x2060 && code <= 0x2069) ||
    code === 0xfeff
  )
}

export function codePointLabel(code: number): string {
  return `U+${code.toString(16).toUpperCase().padStart(4, "0")}`
}

export function revealInvisibles(text: string): Segment[] {
  const segments: Segment[] = []
  let start = 0
  for (let index = 0; index < text.length; index += 1) {
    const code = text.charCodeAt(index)
    if (!isInvisible(code)) continue
    if (index > start) segments.push({ start, text: text.slice(start, index) })
    segments.push({ start: index, text: "", hidden: codePointLabel(code) })
    start = index + 1
  }
  if (start < text.length || segments.length === 0) segments.push({ start, text: text.slice(start) })
  return segments
}

export function maskValue(
  value: string,
  { visible = 0, maxDots = 12 }: { visible?: number; maxDots?: number } = {},
): string {
  const keep = Math.max(0, Math.min(Math.floor(Number.isFinite(visible) ? visible : 0), Math.floor(value.length / 2)))
  const dots = Math.max(4, Math.min(maxDots, value.length - keep))
  return "•".repeat(dots) + (keep > 0 ? value.slice(value.length - keep) : "")
}
