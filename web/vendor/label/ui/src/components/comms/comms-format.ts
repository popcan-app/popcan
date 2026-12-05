export interface PlainText {
  text: string
  truncated: boolean
}

function hiddenCode(code: number): boolean {
  if (code === 0x09 || code === 0x0a) return false
  if (code < 0x20 || (code >= 0x7f && code <= 0x9f)) return true
  if (code >= 0x200b && code <= 0x200f) return true
  if (code >= 0x202a && code <= 0x202e) return true
  if (code >= 0x2066 && code <= 0x2069) return true
  return code === 0xfeff
}

function limitOf(max: number, fallback: number): number {
  return Number.isFinite(max) && max >= 1 ? Math.floor(max) : fallback
}

export function plainBody(input: string, max = 100_000): PlainText {
  const limit = limitOf(max, 100_000)
  let out = ""
  let kept = 0
  for (let index = 0; index < input.length; index += 1) {
    let code = input.charCodeAt(index)
    if (code === 0x0d) {
      if (input.charCodeAt(index + 1) === 0x0a) index += 1
      code = 0x0a
    }
    if (hiddenCode(code)) continue
    if (kept >= limit) return { text: out, truncated: true }
    out += code === 0x0a ? "\n" : input.charAt(index)
    kept += 1
  }
  return { text: out, truncated: false }
}

export function previewText(input: string, max = 280): string {
  const limit = limitOf(max, 280)
  let out = ""
  let space = false
  for (let index = 0; index < input.length; index += 1) {
    const code = input.charCodeAt(index)
    const blank = code === 0x20 || code === 0x09 || code === 0x0a || code === 0x0d || code === 0xa0
    if (blank) {
      space = out.length > 0
      continue
    }
    if (hiddenCode(code)) continue
    if (out.length >= limit) return `${out.trimEnd()}…`
    if (space) {
      out += " "
      space = false
    }
    out += input.charAt(index)
  }
  return out
}

function pad(value: number): string {
  return value < 10 ? `0${value}` : String(value)
}

export function formatDuration(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds <= 0) return "0:00"
  const total = Math.min(Math.floor(seconds), 359_999)
  const hours = Math.floor(total / 3600)
  const minutes = Math.floor((total % 3600) / 60)
  const rest = total % 60
  return hours > 0 ? `${hours}:${pad(minutes)}:${pad(rest)}` : `${minutes}:${pad(rest)}`
}

const letter = /^\p{L}/u

function firstLetter(word: string): string {
  const first = Array.from(word)[0] ?? ""
  return letter.test(first) ? first : ""
}

function words(name: string): string[] {
  const clean = previewText(name, 200)
  return clean.split(" ").filter((word) => word.length > 0)
}

export function initialsOf(name: string): string {
  const parts = words(name)
  while (parts.length > 1 && parts[0]?.endsWith(".")) parts.shift()
  const first = parts[0] ? firstLetter(parts[0]) : ""
  if (!first) return ""
  const last = parts.length > 1 ? firstLetter(parts[parts.length - 1] ?? "") : ""
  return `${first}${last}`.toLocaleUpperCase("en")
}

export const avatarTints = ["primary", "agent", "ok", "warn", "neutral"] as const

export type AvatarTint = (typeof avatarTints)[number]

export function tintFor(seed: string): AvatarTint {
  let hash = 0x811c9dc5
  const length = Math.min(seed.length, 256)
  for (let index = 0; index < length; index += 1) {
    hash ^= seed.charCodeAt(index)
    hash = Math.imul(hash, 0x01000193) >>> 0
  }
  return avatarTints[hash % avatarTints.length] ?? "neutral"
}

export function initialKey(name: string, locale = "en"): string {
  const first = words(name)[0]
  const char = first ? firstLetter(first) : ""
  if (!char) return "#"
  const base = char.normalize("NFD").charAt(0)
  return (letter.test(base) ? base : char).toLocaleUpperCase(locale)
}

export interface GroupableContact {
  id: string
  name: string
  favorite?: boolean
}

export interface ContactGroup<T extends GroupableContact> {
  key: string
  items: T[]
}

export const favoritesKey = "favorites"

export function groupContacts<T extends GroupableContact>(contacts: readonly T[], locale = "en"): ContactGroup<T>[] {
  const collator = new Intl.Collator(locale, { sensitivity: "base", numeric: true })
  const order = (a: T, b: T) => collator.compare(a.name, b.name) || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0)
  const favorites = contacts.filter((contact) => contact.favorite).toSorted(order)
  const rest = contacts.filter((contact) => !contact.favorite).toSorted(order)
  const groups: ContactGroup<T>[] = favorites.length > 0 ? [{ key: favoritesKey, items: favorites }] : []
  const byKey = new Map<string, ContactGroup<T>>()
  let other: ContactGroup<T> | undefined
  for (const contact of rest) {
    const key = initialKey(contact.name, locale)
    if (key === "#") {
      other ??= { key, items: [] }
      other.items.push(contact)
      continue
    }
    let group = byKey.get(key)
    if (!group) {
      group = { key, items: [] }
      byKey.set(key, group)
      groups.push(group)
    }
    group.items.push(contact)
  }
  if (other) groups.push(other)
  return groups
}

export interface Recipients {
  valid: string[]
  invalid: string[]
  overflow: boolean
}

export function isAddress(value: string): boolean {
  if (value.length < 3 || value.length > 254) return false
  const at = value.indexOf("@")
  if (at <= 0 || at !== value.lastIndexOf("@") || at === value.length - 1) return false
  for (let index = 0; index < value.length; index += 1) {
    const code = value.charCodeAt(index)
    if (code <= 0x20 || code === 0x7f || hiddenCode(code)) return false
    const char = value.charAt(index)
    if (char === "<" || char === ">" || char === "," || char === ";" || char === '"') return false
  }
  const domain = value.slice(at + 1)
  const dot = domain.indexOf(".")
  return dot > 0 && !domain.endsWith(".") && !domain.includes("..")
}

export function parseRecipients(input: string, max = 50): Recipients {
  const limit = limitOf(max, 50)
  const valid: string[] = []
  const invalid: string[] = []
  let overflow = false
  let current = ""
  const flush = () => {
    const item = current.trim()
    current = ""
    if (!item) return
    if (valid.length + invalid.length >= limit) {
      overflow = true
      return
    }
    if (isAddress(item)) valid.push(item)
    else invalid.push(item.slice(0, 254))
  }
  const scan = Math.min(input.length, limit * 256)
  for (let index = 0; index < scan; index += 1) {
    const char = input.charAt(index)
    if (char === "," || char === ";" || char === "\n") flush()
    else current += char
  }
  flush()
  if (input.length > scan) overflow = true
  return { valid, invalid, overflow }
}

const dialChars = "0123456789*#+"

export function sanitizeDial(input: string, max = 32): string {
  const limit = limitOf(max, 32)
  let out = ""
  for (let index = 0; index < input.length && out.length < limit; index += 1) {
    const char = input.charAt(index)
    if (dialChars.includes(char)) out += char
  }
  return out
}

export function waveformBars(peaks: readonly number[], count = 48): number[] {
  const bars = Math.min(96, limitOf(count, 48))
  const source = peaks.length > 10_000 ? peaks.slice(0, 10_000) : peaks
  const floor = 0.12
  if (source.length === 0) return Array.from({ length: bars }, () => floor)
  const clean = source.map((peak) => (Number.isFinite(peak) && peak > 0 ? peak : 0))
  const sampled = Array.from({ length: bars }, (_, bar) => {
    const start = Math.floor((bar * clean.length) / bars)
    const end = Math.max(start + 1, Math.floor(((bar + 1) * clean.length) / bars))
    let top = 0
    for (let index = start; index < end && index < clean.length; index += 1) top = Math.max(top, clean[index] ?? 0)
    return top
  })
  const highest = Math.max(...sampled)
  if (highest <= 0) return sampled.map(() => floor)
  return sampled.map((value) => floor + (1 - floor) * (value / highest))
}

export function nextIndex(key: string, index: number, count: number): number | null {
  if (count <= 0 || index < 0) return null
  const last = count - 1
  if (key === "Home") return 0
  if (key === "End") return last
  if (key === "ArrowDown") return Math.min(last, index + 1)
  if (key === "ArrowUp") return Math.max(0, index - 1)
  return null
}
