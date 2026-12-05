export type VaultKind = "password" | "otp" | "passkey" | "key" | "variable" | "card" | "persona" | "note"

export const vaultKinds: readonly VaultKind[] = [
  "password",
  "otp",
  "passkey",
  "key",
  "variable",
  "card",
  "persona",
  "note",
]

export const vaultKindLabels: Record<VaultKind, string> = {
  password: "Password",
  otp: "One-time code",
  passkey: "Passkey",
  key: "API key",
  variable: "Variable",
  card: "Bank card",
  persona: "Persona",
  note: "Note",
}

export type ActorKind = "you" | "agent" | "mcp" | "skill" | "task"

export const actorLabels: Record<ActorKind, string> = {
  you: "You",
  agent: "Agent",
  mcp: "MCP",
  skill: "Skill",
  task: "Task",
}

export const maskGlyph = "•"

export function maskText(length = 12): string {
  const count = Math.max(1, Math.min(64, Math.floor(Number.isFinite(length) ? length : 12)))
  return maskGlyph.repeat(count)
}

export function clipText(text: string, max: number): { text: string; clipped: boolean } {
  const limit = Math.max(0, Math.floor(Number.isFinite(max) ? max : 0))
  if (text.length <= limit) return { text, clipped: false }
  return { text: text.slice(0, limit), clipped: true }
}

export interface OtpGroups {
  groups: string[]
  valid: boolean
}

const maxOtpLength = 10

export function splitOtp(code: string): OtpGroups {
  let digits = ""
  for (let index = 0; index < code.length && digits.length <= maxOtpLength; index += 1) {
    const char = code[index] ?? ""
    if (char >= "0" && char <= "9") digits += char
  }
  if (digits.length === 0 || digits.length > maxOtpLength) return { groups: [], valid: false }
  if (digits.length === 6) return { groups: [digits.slice(0, 3), digits.slice(3)], valid: true }
  if (digits.length === 8) return { groups: [digits.slice(0, 4), digits.slice(4)], valid: true }
  const half = Math.ceil(digits.length / 2)
  return { groups: [digits.slice(0, half), digits.slice(half)].filter(Boolean), valid: false }
}

export interface OtpCountdown {
  seconds: number
  fraction: number
  expired: boolean
}

const maxPeriodSeconds = 86_400

export function otpCountdown({
  period,
  issuedAt,
  now,
}: {
  period: number
  issuedAt: number
  now: number
}): OtpCountdown {
  if (![period, issuedAt, now].every(Number.isFinite) || period <= 0 || period > maxPeriodSeconds) {
    return { seconds: 0, fraction: 0, expired: true }
  }
  const total = period * 1000
  const left = Math.min(total, Math.max(0, issuedAt + total - now))
  if (left <= 0) return { seconds: 0, fraction: 0, expired: true }
  return { seconds: Math.ceil(left / 1000), fraction: left / total, expired: false }
}

export function ringDash(fraction: number, radius: number): { length: number; offset: number } {
  const length = 2 * Math.PI * Math.max(0, Number.isFinite(radius) ? radius : 0)
  const part = Math.min(1, Math.max(0, Number.isFinite(fraction) ? fraction : 0))
  return { length, offset: length * (1 - part) }
}

function safeCount(value: number): number {
  return Math.max(0, Math.floor(Number.isFinite(value) ? value : 0))
}

export interface VisibleCount {
  shown: number
  hidden: number
}

export function visibleCount(
  total: number,
  { maxItems, expanded, cap }: { maxItems: number; expanded: boolean; cap: number },
): VisibleCount {
  const count = safeCount(total)
  const hardCap = safeCount(cap)
  const limit = Math.min(expanded ? hardCap : safeCount(maxItems), hardCap)
  const shown = Math.min(count, limit)
  return { shown, hidden: count - shown }
}

const maxCardDigits = 19

export function cardDigits(number: string): string {
  let digits = ""
  for (const char of number) {
    if (digits.length >= maxCardDigits) break
    if (char >= "0" && char <= "9") digits += char
  }
  return digits
}

export function cardLast4(number: string): string {
  const digits = cardDigits(number)
  return digits.length > 4 ? digits.slice(-4) : ""
}

export function groupCardNumber(number: string): string {
  const digits = cardDigits(number)
  return digits.replace(/(\d{4})(?=\d)/g, "$1 ")
}

export function maskCardNumber(number: string): string {
  const last = cardLast4(number)
  return last ? `•••• ${last}` : "••••"
}

export interface CardExpiry {
  month: number
  year: number
}

export function parseCardExpiry(text: string): CardExpiry | null {
  const match = /^\s*(\d{1,2})\s*\/\s*(\d{2}|\d{4})\s*$/.exec(text.slice(0, 16))
  if (!match) return null
  const month = Number(match[1])
  const rawYear = Number(match[2])
  if (!Number.isInteger(month) || month < 1 || month > 12) return null
  const year = (match[2] ?? "").length === 2 ? 2000 + rawYear : rawYear
  return { month, year }
}

export function isCardExpired(expiry: CardExpiry, now: number): boolean {
  if (!Number.isFinite(now)) return false
  const date = new Date(now)
  const year = date.getUTCFullYear()
  const month = date.getUTCMonth() + 1
  return expiry.year < year || (expiry.year === year && expiry.month < month)
}
