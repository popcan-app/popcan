export interface Countdown {
  expired: boolean
  remainingMs: number
  text: string
}

const second = 1000
const minute = 60 * second
const hour = 60 * minute
const day = 24 * hour

function pad(value: number): string {
  return value < 10 ? `0${value}` : String(value)
}

export function formatCountdown(ms: number): string {
  if (!Number.isFinite(ms) || ms <= 0) return "0:00"
  const total = Math.ceil(ms / second)
  if (total * second >= day) return `${Math.floor((total * second) / day)}d`
  const hours = Math.floor(total / 3600)
  const minutes = Math.floor((total % 3600) / 60)
  const seconds = total % 60
  return hours > 0 ? `${hours}:${pad(minutes)}:${pad(seconds)}` : `${minutes}:${pad(seconds)}`
}

export function countdown(expiresAt: number, now: number): Countdown {
  if (!Number.isFinite(expiresAt) || !Number.isFinite(now)) return { expired: true, remainingMs: 0, text: "0:00" }
  const remaining = expiresAt - now
  if (remaining <= 0) return { expired: true, remainingMs: 0, text: "0:00" }
  return { expired: false, remainingMs: remaining, text: formatCountdown(remaining) }
}

export interface DisplayText {
  text: string
  truncated: boolean
}

function hidden(code: number): boolean {
  if (code === 0x09 || code === 0x0a) return false
  if (code < 0x20 || (code >= 0x7f && code <= 0x9f)) return true
  if (code === 0x061c || code === 0x180e) return true
  if (code >= 0x200b && code <= 0x200f) return true
  if (code >= 0x202a && code <= 0x202e) return true
  if (code >= 0x2060 && code <= 0x2069) return true
  return code === 0xfeff
}

export function displayText(input: string, max = 4000): DisplayText {
  const limit = Number.isFinite(max) && max >= 1 ? Math.floor(max) : 4000
  let out = ""
  let kept = 0
  let truncated = false
  for (let index = 0; index < input.length; index += 1) {
    const code = input.charCodeAt(index)
    if (code === 0x0d) {
      if (input.charCodeAt(index + 1) !== 0x0a) {
        if (kept >= limit) {
          truncated = true
          break
        }
        out += "\n"
        kept += 1
      }
      continue
    }
    if (hidden(code)) continue
    if (kept >= limit) {
      truncated = true
      break
    }
    out += input[index]
    kept += 1
  }
  if (truncated) {
    const last = out.charCodeAt(out.length - 1)
    if (last >= 0xd800 && last <= 0xdbff) out = out.slice(0, -1)
    out = `${out.trimEnd()}…`
  }
  return { text: out, truncated }
}

export function needsClamp(text: string, chars: number, lines = 3): boolean {
  const limit = Number.isFinite(chars) && chars >= 1 ? Math.floor(chars) : 180
  if (text.length > limit) return true
  let breaks = 0
  for (let index = 0; index < text.length; index += 1) {
    if (text.charCodeAt(index) === 0x0a) {
      breaks += 1
      if (breaks >= lines) return true
    }
  }
  return false
}

export function uniqueBy<T>(items: readonly T[], key: (item: T) => string): T[] {
  const seen = new Set<string>()
  const out: T[] = []
  for (const item of items) {
    const id = key(item)
    if (seen.has(id)) continue
    seen.add(id)
    out.push(item)
  }
  return out
}

export interface ClockOptions {
  timeZone?: string
  locale?: string
}

const formatters = new Map<string, Intl.DateTimeFormat>()

function clockFormatter(locale: string, timeZone: string): Intl.DateTimeFormat | null {
  const key = `${locale}|${timeZone}`
  const cached = formatters.get(key)
  if (cached) return cached
  try {
    const made = new Intl.DateTimeFormat(locale, { hour: "2-digit", minute: "2-digit", hourCycle: "h23", timeZone })
    if (formatters.size >= 16) formatters.clear()
    formatters.set(key, made)
    return made
  } catch {
    return null
  }
}

export function formatClock(at: number, { timeZone = "UTC", locale = "en-GB" }: ClockOptions = {}): string {
  if (!Number.isFinite(at)) return ""
  const formatter = clockFormatter(locale, timeZone) ?? clockFormatter("en-GB", "UTC")
  if (!formatter) return ""
  try {
    return formatter.format(at)
  } catch {
    return ""
  }
}
