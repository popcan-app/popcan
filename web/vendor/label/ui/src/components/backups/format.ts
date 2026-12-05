export interface BackupTimeOptions {
  locale?: string
  timeZone?: string
  today?: string
  yesterday?: string
}

const dayMs = 86_400_000
const maxDateMs = 8.64e15

interface TimeParts {
  year: number
  month: number
  day: number
  monthName: string
  time: string
}

function formatter(locale: string, timeZone: string, month: "short" | "numeric") {
  const options: Intl.DateTimeFormatOptions = {
    timeZone,
    year: "numeric",
    month,
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
    calendar: "gregory",
    numberingSystem: "latn",
  }
  try {
    return new Intl.DateTimeFormat(locale, options)
  } catch {
    return new Intl.DateTimeFormat("en-US", { ...options, timeZone: "UTC" })
  }
}

function pick(parts: readonly Intl.DateTimeFormatPart[], type: Intl.DateTimeFormatPartTypes): string {
  return parts.find((part) => part.type === type)?.value ?? ""
}

function partsOf(epochMs: number, locale: string, timeZone: string): TimeParts {
  const named = formatter(locale, timeZone, "short").formatToParts(epochMs)
  const numeric = formatter("en-US", timeZone, "numeric").formatToParts(epochMs)
  return {
    year: Number(pick(numeric, "year")),
    month: Number(pick(numeric, "month")),
    day: Number(pick(numeric, "day")),
    monthName: pick(named, "month"),
    time: `${pick(numeric, "hour")}:${pick(numeric, "minute")}`,
  }
}

function calendarDay(parts: TimeParts): number {
  return Math.round(Date.UTC(parts.year, parts.month - 1, parts.day) / dayMs)
}

function inRange(value: number): boolean {
  return Number.isFinite(value) && Math.abs(value) <= maxDateMs
}

export function formatBackupTime(epochMs: number, nowMs: number, options: BackupTimeOptions = {}): string {
  if (!inRange(epochMs)) return "—"
  const locale = options.locale ?? "en-US"
  const timeZone = options.timeZone ?? "UTC"
  const at = partsOf(epochMs, locale, timeZone)
  if (inRange(nowMs)) {
    const now = partsOf(nowMs, locale, timeZone)
    const daysAgo = calendarDay(now) - calendarDay(at)
    if (daysAgo === 0) return `${options.today ?? "Today"} ${at.time}`
    if (daysAgo === 1) return `${options.yesterday ?? "Yesterday"} ${at.time}`
    if (now.year !== at.year) return `${at.monthName} ${at.day}, ${at.year}, ${at.time}`
  }
  return `${at.monthName} ${at.day}, ${at.time}`
}

export type DeltaDirection = "up" | "down" | "flat"

export function deltaDirection(value: number): DeltaDirection {
  if (!Number.isFinite(value) || value === 0) return "flat"
  return value > 0 ? "up" : "down"
}

export function clampPercent(value: number | null | undefined): number | null {
  if (value === null || value === undefined || !Number.isFinite(value)) return null
  return Math.round(Math.min(100, Math.max(0, value)))
}
