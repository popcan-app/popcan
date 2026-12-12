export const appTones = [
  "primary",
  "agent",
  "ok",
  "warn",
  "danger",
  "brand",
  "primary-solid",
  "agent-solid",
  "danger-solid",
  "neutral",
] as const

export type AppTone = (typeof appTones)[number]

const maxHashed = 256

export function hashName(name: string): number {
  let hash = 0x811c9dc5
  let seen = 0
  for (const char of name) {
    if (seen >= maxHashed) break
    hash ^= char.codePointAt(0) ?? 0
    hash = Math.imul(hash, 0x01000193) >>> 0
    seen += 1
  }
  return hash >>> 0
}

export function appTone(name: string): AppTone {
  return appTones[hashName(name.trim().toLowerCase()) % appTones.length] ?? "neutral"
}

export const appColors = [
  "green",
  "amber",
  "blue",
  "yellow",
  "violet",
  "teal",
  "orange",
  "slate",
  "pink",
  "red",
  "sky",
  "emerald",
  "indigo",
  "purple",
  "gold",
  "charcoal",
  "brown",
] as const

export type AppColor = (typeof appColors)[number]

const darkInk: ReadonlySet<AppColor> = new Set<AppColor>(["amber", "yellow"])

export function appColor(name: string): AppColor {
  return appColors[hashName(name.trim().toLowerCase()) % appColors.length] ?? "slate"
}

export function appInk(color: AppColor): "light" | "dark" {
  return darkInk.has(color) ? "dark" : "light"
}

const darkInkGain = 1.5

const paintPattern = /^#[0-9a-f]{6}$/i

export function isPaint(value: string | undefined): value is string {
  return value !== undefined && paintPattern.test(value)
}

function channel(hex: string, at: number): number {
  const c = Number.parseInt(hex.slice(at, at + 2), 16) / 255
  return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
}

export function paintInk(paint: string): "light" | "dark" {
  if (!isPaint(paint)) return "light"
  const l = 0.2126 * channel(paint, 1) + 0.7152 * channel(paint, 3) + 0.0722 * channel(paint, 5)
  return (l + 0.05) / 0.05 >= darkInkGain * (1.05 / (l + 0.05)) ? "dark" : "light"
}

function isCombining(code: number): boolean {
  return (
    (code >= 0x300 && code <= 0x36f) ||
    (code >= 0x1ab0 && code <= 0x1aff) ||
    (code >= 0x1dc0 && code <= 0x1dff) ||
    (code >= 0x20d0 && code <= 0x20ff) ||
    (code >= 0xfe20 && code <= 0xfe2f)
  )
}

function isInvisible(code: number): boolean {
  return (
    code <= 0x20 ||
    (code >= 0x7f && code <= 0xa0) ||
    code === 0xad ||
    (code >= 0x200b && code <= 0x200f) ||
    (code >= 0x2028 && code <= 0x202e) ||
    (code >= 0x2060 && code <= 0x206f) ||
    code === 0xfeff ||
    (code >= 0xfe00 && code <= 0xfe0f) ||
    isCombining(code)
  )
}

const maxScanned = 64

export function appInitial(name: string, fallback = "?"): string {
  let scanned = 0
  for (const char of name) {
    if (scanned >= maxScanned) break
    scanned += 1
    const code = char.codePointAt(0) ?? 0
    if (!isInvisible(code)) return char.toLocaleUpperCase("en")
  }
  return fallback
}
