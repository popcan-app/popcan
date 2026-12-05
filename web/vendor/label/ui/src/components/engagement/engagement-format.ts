export interface AmountLimits {
  min: number
  max: number
  decimals: number
}

export type AmountError = "empty" | "invalid" | "too-small" | "too-large"

export type AmountParse = { ok: true; amount: number } | { ok: false; error: AmountError }

export const amountInputMaxLength = 16

export const defaultAmountLimits: AmountLimits = { min: 100, max: 100_000, decimals: 2 }

const maxIntegerDigits = 12
const maxTotalDigits = 15

function isAsciiDigit(char: string): boolean {
  return char >= "0" && char <= "9"
}

export function parseAmount(input: string, limits: AmountLimits = defaultAmountLimits): AmountParse {
  const decimals = Number.isFinite(limits.decimals) ? Math.min(4, Math.max(0, Math.trunc(limits.decimals))) : 0
  const min = Number.isFinite(limits.min) ? limits.min : 0
  const max = Number.isFinite(limits.max) ? limits.max : Number.MAX_SAFE_INTEGER
  if (input.length > amountInputMaxLength * 4) return { ok: false, error: "invalid" }
  const text = input.trim()
  if (text === "") return { ok: false, error: "empty" }
  if (text.length > amountInputMaxLength) return { ok: false, error: "invalid" }
  let whole = ""
  let fraction = ""
  let separator = false
  for (const char of text) {
    if (isAsciiDigit(char)) {
      if (separator) fraction += char
      else whole += char
    } else if ((char === "." || char === ",") && !separator && decimals > 0) {
      separator = true
    } else {
      return { ok: false, error: "invalid" }
    }
  }
  if (whole === "" && fraction === "") return { ok: false, error: "invalid" }
  if (fraction.length > decimals) return { ok: false, error: "invalid" }
  const digits = whole.replace(/^0+(?=\d)/, "")
  if (digits.length > Math.min(maxIntegerDigits, maxTotalDigits - decimals)) return { ok: false, error: "too-large" }
  const amount = Number(digits || "0") * 10 ** decimals + Number(fraction.padEnd(decimals, "0") || "0")
  if (amount > max) return { ok: false, error: "too-large" }
  if (amount < min) return { ok: false, error: "too-small" }
  return { ok: true, amount }
}

export interface MoneyFormat {
  symbol?: string
  decimals?: number
  symbolPosition?: "start" | "end"
  trimWholeZeros?: boolean
  groupSeparator?: string
  decimalSeparator?: string
}

function groupDigits(digits: string, separator: string): string {
  if (separator === "") return digits
  let out = ""
  for (let index = 0; index < digits.length; index += 1) {
    const fromEnd = digits.length - index
    if (index > 0 && fromEnd % 3 === 0) out += separator
    out += digits.charAt(index)
  }
  return out
}

export function formatMinor(minor: number, format: MoneyFormat = {}): string {
  const {
    symbol = "€",
    decimals: rawDecimals = 2,
    symbolPosition = "start",
    trimWholeZeros = true,
    groupSeparator = ",",
    decimalSeparator = ".",
  } = format
  if (!Number.isFinite(minor)) return "—"
  const decimals = Math.min(4, Math.max(0, Math.trunc(rawDecimals)))
  const scale = 10 ** decimals
  const units = Math.round(Math.abs(minor))
  const whole = Math.floor(units / scale)
  const fraction = units - whole * scale
  const wholeText = groupDigits(whole.toFixed(0), groupSeparator)
  const showFraction = decimals > 0 && !(trimWholeZeros && fraction === 0)
  const number = showFraction ? `${wholeText}${decimalSeparator}${String(fraction).padStart(decimals, "0")}` : wholeText
  const sign = minor < 0 && units > 0 ? "-" : ""
  return symbolPosition === "start" ? `${sign}${symbol}${number}` : `${sign}${number} ${symbol}`.trimEnd()
}

export function percentShares(values: readonly number[], decimals = 0): number[] {
  const places = Math.min(3, Math.max(0, Math.trunc(decimals)))
  const unit = 10 ** places
  const clean = values.map((value) => (Number.isFinite(value) && value > 0 ? value : 0))
  const largest = clean.reduce((max, value) => Math.max(max, value), 0)
  if (largest === 0) return clean.map(() => 0)
  const normalized = clean.map((value) => value / largest)
  const sum = normalized.reduce((total, value) => total + value, 0)
  const total = 100 * unit
  const raw = normalized.map((value) => (value / sum) * total)
  const floors = raw.map((value) => Math.floor(value))
  let left = total - floors.reduce((acc, value) => acc + value, 0)
  const order = raw
    .map((value, index) => ({ index, rest: value - Math.floor(value) }))
    .filter((entry) => clean[entry.index] !== 0)
    .toSorted((a, b) => b.rest - a.rest || a.index - b.index)
  for (const entry of order) {
    if (left <= 0) break
    floors[entry.index] = (floors[entry.index] ?? 0) + 1
    left -= 1
  }
  return floors.map((value) => value / unit)
}

export interface BreakdownItem {
  id: string
  label: string
  value: number
}

export interface BreakdownSlice extends BreakdownItem {
  share: number
  other: boolean
}

function cleanValue(value: number): number {
  return Number.isFinite(value) && value > 0 ? value : 0
}

export function breakdownSlices(
  items: readonly BreakdownItem[],
  maxItems: number,
  otherLabel: string,
  decimals = 1,
): BreakdownSlice[] {
  const cap = Math.max(1, Math.trunc(Number.isFinite(maxItems) ? maxItems : 1))
  const folded = items.length > cap
  const head = folded ? items.slice(0, cap - 1) : items
  const kept: Omit<BreakdownSlice, "share">[] = head.map((item) => ({
    id: item.id,
    label: item.label,
    value: cleanValue(item.value),
    other: false,
  }))
  if (folded) {
    const rest = items.slice(cap - 1).reduce((total, item) => total + cleanValue(item.value), 0)
    kept.push({ id: "other", label: otherLabel, value: rest, other: true })
  }
  const shares = percentShares(
    kept.map((item) => item.value),
    decimals,
  )
  return kept.map((item, index) => Object.assign(item, { share: shares[index] ?? 0 }))
}

export function ringGeometry(size: number, stroke: number, ratio: number) {
  const radius = Math.max(0, (size - stroke) / 2)
  const circumference = 2 * Math.PI * radius
  const clamped = Number.isFinite(ratio) ? Math.min(1, Math.max(0, ratio)) : 0
  return { radius, circumference, offset: circumference * (1 - clamped) }
}

export function formatShortDate(epochMs: number, locale = "en-US", timeZone = "UTC"): string {
  if (!Number.isFinite(epochMs)) return ""
  const date = new Date(epochMs)
  if (Number.isNaN(date.getTime())) return ""
  try {
    return new Intl.DateTimeFormat(locale, { month: "short", day: "numeric", year: "numeric", timeZone }).format(date)
  } catch {
    return new Intl.DateTimeFormat("en-US", {
      month: "short",
      day: "numeric",
      year: "numeric",
      timeZone: "UTC",
    }).format(date)
  }
}
