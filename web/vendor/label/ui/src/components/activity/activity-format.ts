export interface ActivityCounts {
  live: number
  queued: number
  scheduled: number
}

export interface ActivitySummaryLabels {
  live: string
  queued: string
  scheduled: string
  separator: string
}

export const defaultSummaryLabels: ActivitySummaryLabels = {
  live: "live",
  queued: "queued",
  scheduled: "scheduled",
  separator: " · ",
}

export function safeCount(value: number): number {
  if (!Number.isFinite(value) || value <= 0) return 0
  return Math.min(Number.MAX_SAFE_INTEGER, Math.floor(value))
}

export function totalActivity(counts: ActivityCounts): number {
  return safeCount(counts.live) + safeCount(counts.queued) + safeCount(counts.scheduled)
}

export function summarizeActivity(counts: ActivityCounts, labels: Partial<ActivitySummaryLabels> = {}): string {
  const merged = { ...defaultSummaryLabels, ...labels }
  const keys = ["live", "queued", "scheduled"] as const
  return keys
    .map((key) => [safeCount(counts[key]), merged[key]] as const)
    .filter(([value]) => value > 0)
    .map(([value, label]) => `${value} ${label}`)
    .join(merged.separator)
}

export function capItems<T>(items: readonly T[], max: number, fallback: number): { shown: T[]; hidden: number } {
  const limit = Number.isFinite(max) && max >= 1 ? Math.floor(max) : fallback
  if (items.length <= limit) return { shown: [...items], hidden: 0 }
  return { shown: items.slice(items.length - limit), hidden: items.length - limit }
}

export function capLeading<T>(items: readonly T[], max: number, fallback: number): { shown: T[]; hidden: number } {
  const limit = Number.isFinite(max) && max >= 1 ? Math.floor(max) : fallback
  if (items.length <= limit) return { shown: [...items], hidden: 0 }
  return { shown: items.slice(0, limit), hidden: items.length - limit }
}

export function stepPosition(reached: number, total?: number): { current: number; total: number | null } {
  const current = safeCount(reached)
  if (total === undefined || !Number.isFinite(total) || total <= 0) return { current, total: null }
  return { current, total: Math.max(current, safeCount(total)) }
}

export interface ScheduleFormatOptions {
  timeZone?: string
  tomorrow?: string
  overdue?: string
}

interface ZonedParts {
  year: number
  month: number
  day: number
  hour: number
  minute: number
  weekday: string
  monthName: string
}

const weekdays = new Set(["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"])

function formatterFor(timeZone: string): Intl.DateTimeFormat {
  const options: Intl.DateTimeFormatOptions = {
    year: "numeric",
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    weekday: "short",
    hourCycle: "h23",
  }
  try {
    return new Intl.DateTimeFormat("en-US", { ...options, timeZone })
  } catch {
    return new Intl.DateTimeFormat("en-US", { ...options, timeZone: "UTC" })
  }
}

const monthNumbers: Record<string, number> = {
  Jan: 1,
  Feb: 2,
  Mar: 3,
  Apr: 4,
  May: 5,
  Jun: 6,
  Jul: 7,
  Aug: 8,
  Sep: 9,
  Oct: 10,
  Nov: 11,
  Dec: 12,
}

function zoned(at: number, formatter: Intl.DateTimeFormat): ZonedParts {
  const parts = Object.fromEntries(formatter.formatToParts(at).map((part) => [part.type, part.value]))
  const monthName = parts.month ?? "Jan"
  return {
    year: Number(parts.year),
    month: monthNumbers[monthName] ?? 1,
    day: Number(parts.day),
    hour: Number(parts.hour) % 24,
    minute: Number(parts.minute),
    weekday: weekdays.has(parts.weekday ?? "") ? (parts.weekday ?? "") : "",
    monthName,
  }
}

const pad = (value: number) => String(value).padStart(2, "0")

export function formatScheduleTime(at: number, now: number, options: ScheduleFormatOptions = {}): string {
  if (!Number.isFinite(at) || !Number.isFinite(now) || Math.abs(at) > 8.64e15 || Math.abs(now) > 8.64e15) return "—"
  const { timeZone = "UTC", tomorrow = "Tomorrow", overdue = "Overdue" } = options
  if (at < now) return overdue
  const formatter = formatterFor(timeZone)
  const target = zoned(at, formatter)
  const today = zoned(now, formatter)
  const clock = `${pad(target.hour)}:${pad(target.minute)}`
  const days = Math.round(
    (Date.UTC(target.year, target.month - 1, target.day) - Date.UTC(today.year, today.month - 1, today.day)) /
      86_400_000,
  )
  if (days <= 0) return clock
  if (days === 1) return `${tomorrow} ${clock}`
  if (days < 7 && target.weekday) return `${target.weekday} ${clock}`
  return `${target.monthName} ${target.day}, ${clock}`
}

export function isoTime(at: number | undefined): string | undefined {
  if (at === undefined || !Number.isFinite(at) || Math.abs(at) > 8.64e15) return undefined
  return new Date(at).toISOString()
}
