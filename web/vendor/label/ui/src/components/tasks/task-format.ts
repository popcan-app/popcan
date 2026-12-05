export type TaskStatus = "queued" | "running" | "waiting" | "done" | "failed" | "cancelled" | "skipped"

export const taskStatuses: readonly TaskStatus[] = [
  "queued",
  "running",
  "waiting",
  "done",
  "failed",
  "cancelled",
  "skipped",
]

const MINUTE = 60_000
const HOUR = 60 * MINUTE
const DAY = 24 * HOUR
const MAX_OFFSET_MINUTES = 14 * 60

export const taskWeekdayNames = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"] as const
export const taskMonthNames = [
  "Jan",
  "Feb",
  "Mar",
  "Apr",
  "May",
  "Jun",
  "Jul",
  "Aug",
  "Sep",
  "Oct",
  "Nov",
  "Dec",
] as const

export function safeOffset(offsetMinutes: number | undefined): number {
  if (offsetMinutes === undefined || !Number.isFinite(offsetMinutes)) return 0
  return Math.max(-MAX_OFFSET_MINUTES, Math.min(MAX_OFFSET_MINUTES, Math.trunc(offsetMinutes)))
}

export function isInstant(value: number): boolean {
  return Number.isFinite(value) && Math.abs(value) <= 8.64e15
}

function pad(value: number): string {
  return value < 10 ? `0${value}` : String(value)
}

export function formatRunClock(at: number, offsetMinutes = 0): string {
  if (!isInstant(at)) return "—"
  const local = new Date(at + safeOffset(offsetMinutes) * MINUTE)
  return `${pad(local.getUTCHours())}:${pad(local.getUTCMinutes())}`
}

export function runIsoTime(at: number): string | undefined {
  if (!isInstant(at)) return undefined
  return new Date(at).toISOString()
}

export interface RunTimeLabels {
  today: string
  tomorrow: string
  yesterday: string
  weekdays: readonly string[]
  months: readonly string[]
}

export const defaultRunTimeLabels: RunTimeLabels = {
  today: "Today",
  tomorrow: "Tomorrow",
  yesterday: "Yesterday",
  weekdays: taskWeekdayNames,
  months: taskMonthNames,
}

function localDay(at: number, offset: number): number {
  return Math.floor((at + offset * MINUTE) / DAY)
}

export function formatRunTime(at: number, now: number, offsetMinutes = 0, labels: Partial<RunTimeLabels> = {}): string {
  if (!isInstant(at)) return "—"
  const merged = { ...defaultRunTimeLabels, ...labels }
  const offset = safeOffset(offsetMinutes)
  const clock = formatRunClock(at, offset)
  if (!isInstant(now)) return clock
  const diff = localDay(at, offset) - localDay(now, offset)
  if (diff === 0) return `${merged.today} ${clock}`
  if (diff === 1) return `${merged.tomorrow} ${clock}`
  if (diff === -1) return `${merged.yesterday} ${clock}`
  const local = new Date(at + offset * MINUTE)
  const weekday = merged.weekdays[local.getUTCDay()] ?? ""
  const month = merged.months[local.getUTCMonth()] ?? ""
  return `${weekday} ${local.getUTCDate()} ${month} ${clock}`.trim()
}

export function formatRunDuration(ms: number): string {
  if (!Number.isFinite(ms) || ms < 0 || ms > 8.64e15) return "—"
  const totalSeconds = Math.floor(ms / 1000)
  if (totalSeconds < 60) return `${totalSeconds}s`
  const totalMinutes = Math.floor(totalSeconds / 60)
  if (totalMinutes < 60) return `${totalMinutes}m ${pad(totalSeconds % 60)}s`
  const totalHours = Math.floor(totalMinutes / 60)
  if (totalHours < 24) return `${totalHours}h ${pad(totalMinutes % 60)}m`
  const days = Math.min(Math.floor(totalHours / 24), 99_999)
  return `${days}d ${pad(totalHours % 24)}h`
}

export function formatRunIn(ms: number, prefix = "in"): string {
  if (!Number.isFinite(ms) || ms < 0) return ""
  const minutes = Math.ceil(ms / MINUTE)
  if (minutes < 60) return `${prefix} ${minutes} min`
  const hours = Math.floor(minutes / 60)
  const rest = minutes % 60
  if (hours < 24) return rest === 0 ? `${prefix} ${hours} h` : `${prefix} ${hours} h ${rest} min`
  const days = Math.min(Math.floor(hours / 24), 99_999)
  return `${prefix} ${days} d`
}

export type TaskStatusLabels = Record<TaskStatus, string>

export const defaultTaskStatusLabels: TaskStatusLabels = {
  queued: "Queued",
  running: "Running",
  waiting: "Waiting for you",
  done: "Succeeded",
  failed: "Failed",
  cancelled: "Cancelled",
  skipped: "Skipped",
}

const statusOrder: readonly TaskStatus[] = ["running", "waiting", "queued", "done", "failed", "cancelled", "skipped"]

export function countTaskStatuses(statuses: readonly TaskStatus[]): Record<TaskStatus, number> {
  const counts: Record<TaskStatus, number> = {
    queued: 0,
    running: 0,
    waiting: 0,
    done: 0,
    failed: 0,
    cancelled: 0,
    skipped: 0,
  }
  for (const status of statuses) {
    if (Object.hasOwn(counts, status)) counts[status] += 1
  }
  return counts
}

export function summarizeTaskStatuses(
  statuses: readonly TaskStatus[],
  labels: Partial<TaskStatusLabels> = {},
  separator = ", ",
): string {
  const merged = { ...defaultTaskStatusLabels, ...labels }
  const counts = countTaskStatuses(statuses)
  return statusOrder
    .filter((status) => counts[status] > 0)
    .map((status) => `${counts[status]} ${merged[status].toLowerCase()}`)
    .join(separator)
}

export function keepLast<T>(items: readonly T[], max: number, fallback: number): { shown: T[]; hidden: number } {
  const limit = Number.isFinite(max) && max >= 1 ? Math.floor(max) : fallback
  if (items.length <= limit) return { shown: [...items], hidden: 0 }
  return { shown: items.slice(items.length - limit), hidden: items.length - limit }
}
