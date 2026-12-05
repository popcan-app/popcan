const maxTextLength = 200

function isUnsafe(code: number): boolean {
  return (
    code < 0x20 ||
    (code >= 0x7f && code < 0xa0) ||
    (code >= 0x202a && code <= 0x202e) ||
    (code >= 0x2066 && code <= 0x2069) ||
    code === 0x200e ||
    code === 0x200f ||
    code === 0x061c ||
    code === 0x2028 ||
    code === 0x2029
  )
}

function isAlnum(char: string): boolean {
  return (char >= "0" && char <= "9") || (char >= "a" && char <= "z") || (char >= "A" && char <= "Z")
}

export interface MaskedNumber {
  text: string
  last: string
}

export function maskNumber(value: string, visible = 4): MaskedNumber {
  const keep = Math.max(0, Math.min(8, Math.floor(Number.isFinite(visible) ? visible : 4)))
  const chars: string[] = []
  let seen = 0
  for (const char of value) {
    if (seen >= maxTextLength) break
    seen += 1
    if (isUnsafe(char.codePointAt(0) ?? 0)) continue
    if (isAlnum(char)) chars.push(char)
  }
  if (chars.length === 0) return { text: "", last: "" }
  if (chars.length <= keep) return { text: "••••", last: "" }
  const last = chars.slice(chars.length - keep).join("")
  return { text: keep === 0 ? "••••" : `•••• ${last}`, last }
}

const minute = 60_000
const hour = 60 * minute
const day = 24 * hour

export interface UpdatedTextLabels {
  justNow: string
  minutes: (count: number) => string
  hours: (count: number) => string
  days: (count: number) => string
  longAgo: string
}

export function updatedText(at: number, now: number, labels: UpdatedTextLabels): string {
  if (!Number.isFinite(at) || !Number.isFinite(now)) return ""
  const elapsed = now - at
  if (elapsed < minute) return labels.justNow
  if (elapsed < hour) return labels.minutes(Math.floor(elapsed / minute))
  if (elapsed < day) return labels.hours(Math.floor(elapsed / hour))
  const days = Math.floor(elapsed / day)
  if (days > 9999) return labels.longAgo
  return labels.days(days)
}
