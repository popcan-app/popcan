export const MINUTE = 60_000
export const HOUR = 3_600_000
export const DAY = 86_400_000

const MAX_TIME = 8.64e15
const MAX_OFFSET_MINUTES = 18 * 60
const MAX_SPAN_DAYS = 366

export type ZoneOffset = number | ((epochMs: number) => number)

export interface CivilDate {
  year: number
  month: number
  day: number
}

export interface TimeParts extends CivilDate {
  dayNumber: number
  weekday: number
  hour: number
  minute: number
  minuteOfDay: number
}

export interface CalendarEventTiming {
  id: string
  start: number
  end: number
  allDay?: boolean
}

export const calendarWeekdays = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"] as const

export const calendarMonths = [
  "January",
  "February",
  "March",
  "April",
  "May",
  "June",
  "July",
  "August",
  "September",
  "October",
  "November",
  "December",
] as const

function mod(value: number, by: number): number {
  return ((value % by) + by) % by
}

export function isTime(value: number): boolean {
  return Number.isFinite(value) && Math.abs(value) <= MAX_TIME
}

export function offsetAt(zone: ZoneOffset, epochMs: number): number {
  let raw = 0
  if (typeof zone === "function") {
    try {
      raw = zone(epochMs)
    } catch {
      raw = 0
    }
  } else {
    raw = zone
  }
  if (!Number.isFinite(raw)) return 0
  return Math.max(-MAX_OFFSET_MINUTES, Math.min(MAX_OFFSET_MINUTES, Math.trunc(raw)))
}

export function civilFromDays(dayNumber: number): CivilDate {
  const z = Math.floor(dayNumber) + 719_468
  const era = Math.floor(z / 146_097)
  const doe = z - era * 146_097
  const yoe = Math.floor((doe - Math.floor(doe / 1460) + Math.floor(doe / 36_524) - Math.floor(doe / 146_096)) / 365)
  const doy = doe - (365 * yoe + Math.floor(yoe / 4) - Math.floor(yoe / 100))
  const mp = Math.floor((5 * doy + 2) / 153)
  const day = doy - Math.floor((153 * mp + 2) / 5) + 1
  const month = mp < 10 ? mp + 3 : mp - 9
  return { year: yoe + era * 400 + (month <= 2 ? 1 : 0), month: month - 1, day }
}

export function daysFromCivil(year: number, month: number, day: number): number {
  const y0 = Math.trunc(year) + Math.floor(Math.trunc(month) / 12)
  const m = mod(Math.trunc(month), 12) + 1
  const y = m <= 2 ? y0 - 1 : y0
  const era = Math.floor(y / 400)
  const yoe = y - era * 400
  const doy = Math.floor((153 * (m + (m > 2 ? -3 : 9)) + 2) / 5) + Math.trunc(day) - 1
  const doe = yoe * 365 + Math.floor(yoe / 4) - Math.floor(yoe / 100) + doy
  return era * 146_097 + doe - 719_468
}

export function weekdayOf(dayNumber: number): number {
  return mod(Math.floor(dayNumber) + 4, 7)
}

export function daysInMonth(year: number, month: number): number {
  return daysFromCivil(year, month + 1, 1) - daysFromCivil(year, month, 1)
}

export function normalizeWeekStart(weekStart: number): number {
  return Number.isFinite(weekStart) ? mod(Math.trunc(weekStart), 7) : 1
}

export function dayOf(epochMs: number, zone: ZoneOffset): number {
  if (!isTime(epochMs)) return Number.NaN
  return Math.floor((epochMs + offsetAt(zone, epochMs) * MINUTE) / DAY)
}

export function dayStart(dayNumber: number, zone: ZoneOffset): number {
  const midnight = Math.floor(dayNumber) * DAY
  const guess = midnight - offsetAt(zone, midnight) * MINUTE
  return midnight - offsetAt(zone, guess) * MINUTE
}

export function timeParts(epochMs: number, zone: ZoneOffset): TimeParts | null {
  if (!isTime(epochMs)) return null
  const local = epochMs + offsetAt(zone, epochMs) * MINUTE
  const dayNumber = Math.floor(local / DAY)
  const minuteOfDay = Math.floor((local - dayNumber * DAY) / MINUTE)
  return {
    ...civilFromDays(dayNumber),
    dayNumber,
    weekday: weekdayOf(dayNumber),
    hour: Math.floor(minuteOfDay / 60),
    minute: minuteOfDay % 60,
    minuteOfDay,
  }
}

export function startOfWeek(dayNumber: number, weekStart: number): number {
  return dayNumber - mod(weekdayOf(dayNumber) - normalizeWeekStart(weekStart), 7)
}

export function weekDays(dayNumber: number, weekStart: number, count = 7): number[] {
  const first = startOfWeek(dayNumber, weekStart)
  const length = Number.isFinite(count) ? Math.max(1, Math.min(14, Math.trunc(count))) : 7
  return Array.from({ length }, (_, index) => first + index)
}

export function addMonths(year: number, month: number, delta: number): { year: number; month: number } {
  const total = Math.trunc(year) * 12 + Math.trunc(month) + (Number.isFinite(delta) ? Math.trunc(delta) : 0)
  return { year: Math.floor(total / 12), month: mod(total, 12) }
}

export function monthWeeks(year: number, month: number, weekStart: number, fixedWeeks = true): number[][] {
  const first = daysFromCivil(year, month, 1)
  const start = startOfWeek(first, weekStart)
  const last = first + daysInMonth(year, month) - 1
  const count = fixedWeeks ? 6 : Math.ceil((last - start + 1) / 7)
  return Array.from({ length: count }, (_week, week) =>
    Array.from({ length: 7 }, (_day, day) => start + week * 7 + day),
  )
}

export function eventSpan(event: CalendarEventTiming): { start: number; end: number } | null {
  if (!isTime(event.start)) return null
  const end = isTime(event.end) && event.end >= event.start ? event.end : event.start
  return { start: event.start, end }
}

export function isAllDayLike(event: CalendarEventTiming): boolean {
  if (event.allDay) return true
  const span = eventSpan(event)
  return span !== null && span.end - span.start >= DAY
}

export function eventDayRange(event: CalendarEventTiming, zone: ZoneOffset): { first: number; last: number } | null {
  const span = eventSpan(event)
  if (!span) return null
  const first = dayOf(span.start, zone)
  const last = span.end > span.start ? dayOf(span.end - 1, zone) : first
  return { first, last: Math.min(Math.max(first, last), first + MAX_SPAN_DAYS) }
}

function compareText(a: string, b: string): number {
  if (a < b) return -1
  return a > b ? 1 : 0
}

export function compareEvents(a: CalendarEventTiming, b: CalendarEventTiming): number {
  const allDay = Number(isAllDayLike(b)) - Number(isAllDayLike(a))
  if (allDay !== 0) return allDay
  const sa = eventSpan(a)
  const sb = eventSpan(b)
  if (sa && sb) {
    if (sa.start !== sb.start) return sa.start - sb.start
    if (sa.end !== sb.end) return sb.end - sa.end
  } else if (sa || sb) {
    return sa ? -1 : 1
  }
  return compareText(a.id, b.id)
}

export function bucketByDay<T extends CalendarEventTiming>(
  events: readonly T[],
  fromDay: number,
  toDay: number,
  zone: ZoneOffset,
): Map<number, T[]> {
  const buckets = new Map<number, T[]>()
  if (!Number.isFinite(fromDay) || !Number.isFinite(toDay) || toDay < fromDay) return buckets
  for (const event of events) {
    const range = eventDayRange(event, zone)
    if (!range) continue
    const first = Math.max(range.first, fromDay)
    const last = Math.min(range.last, toDay)
    for (let day = first; day <= last; day++) {
      const bucket = buckets.get(day)
      if (bucket) bucket.push(event)
      else buckets.set(day, [event])
    }
  }
  for (const [day, bucket] of buckets) buckets.set(day, bucket.toSorted(compareEvents))
  return buckets
}

export interface DayLayoutItem<T> {
  event: T
  top: number
  height: number
  lane: number
  lanes: number
  clippedStart: boolean
  clippedEnd: boolean
}

export interface DayLayoutOptions {
  startHour?: number
  endHour?: number
  minMinutes?: number
}

export function hourWindow(startHour = 0, endHour = 24): { startHour: number; endHour: number } {
  const start = Number.isFinite(startHour) ? Math.max(0, Math.min(23, Math.trunc(startHour))) : 0
  const end = Number.isFinite(endHour) ? Math.max(start + 1, Math.min(24, Math.trunc(endHour))) : 24
  return { startHour: start, endHour: end }
}

interface Placed<T> {
  event: T
  start: number
  end: number
  clippedStart: boolean
  clippedEnd: boolean
}

export function layoutDay<T extends CalendarEventTiming>(
  events: readonly T[],
  dayNumber: number,
  zone: ZoneOffset,
  options: DayLayoutOptions = {},
): DayLayoutItem<T>[] {
  const { startHour, endHour } = hourWindow(options.startHour, options.endHour)
  const minMs = (Number.isFinite(options.minMinutes) ? Math.max(1, options.minMinutes ?? 15) : 15) * MINUTE
  const midnight = dayStart(dayNumber, zone)
  const windowStart = midnight + startHour * HOUR
  const windowEnd = midnight + endHour * HOUR
  const placed: Placed<T>[] = []
  for (const event of events) {
    if (isAllDayLike(event)) continue
    const span = eventSpan(event)
    if (!span) continue
    const end = Math.max(span.end, span.start + minMs)
    if (span.start >= windowEnd || end <= windowStart) continue
    const start = Math.max(span.start, windowStart)
    const clippedEnd = Math.min(end, windowEnd)
    if (clippedEnd <= start) continue
    placed.push({
      event,
      start,
      end: clippedEnd,
      clippedStart: span.start < windowStart,
      clippedEnd: end > windowEnd,
    })
  }
  const ordered = placed.toSorted((a, b) => a.start - b.start || b.end - a.end || compareText(a.event.id, b.event.id))
  const total = windowEnd - windowStart
  const result: DayLayoutItem<T>[] = []
  let cluster: DayLayoutItem<T>[] = []
  let laneEnds: number[] = []
  let clusterEnd = Number.NEGATIVE_INFINITY
  const flush = () => {
    for (const item of cluster) item.lanes = laneEnds.length
    result.push(...cluster)
    cluster = []
    laneEnds = []
  }
  for (const item of ordered) {
    if (item.start >= clusterEnd) flush()
    let lane = laneEnds.findIndex((laneEnd) => laneEnd <= item.start)
    if (lane < 0) {
      lane = laneEnds.length
      laneEnds.push(item.end)
    } else {
      laneEnds[lane] = item.end
    }
    clusterEnd = Math.max(clusterEnd, item.end)
    cluster.push({
      event: item.event,
      top: (item.start - windowStart) / total,
      height: (item.end - item.start) / total,
      lane,
      lanes: 1,
      clippedStart: item.clippedStart,
      clippedEnd: item.clippedEnd,
    })
  }
  flush()
  return result
}

export function nowOffset(
  now: number,
  dayNumber: number,
  zone: ZoneOffset,
  startHour = 0,
  endHour = 24,
): number | null {
  if (!isTime(now)) return null
  const window = hourWindow(startHour, endHour)
  const midnight = dayStart(dayNumber, zone)
  const from = midnight + window.startHour * HOUR
  const to = midnight + window.endHour * HOUR
  if (now < from || now >= to) return null
  return (now - from) / (to - from)
}

export type EventPhase = "past" | "now" | "soon" | "later"

export interface EventProgress {
  phase: EventPhase
  ratio: number
  remainingMs: number
  untilMs: number
}

export function eventProgress(start: number, end: number, now: number, soonMs = 2 * HOUR): EventProgress {
  const span = eventSpan({ id: "", start, end })
  if (!span || !isTime(now)) return { phase: "later", ratio: 0, remainingMs: 0, untilMs: 0 }
  const horizon = Number.isFinite(soonMs) && soonMs > 0 ? soonMs : 2 * HOUR
  if (now >= span.end && (span.end > span.start || now >= span.start)) {
    return { phase: "past", ratio: 1, remainingMs: 0, untilMs: 0 }
  }
  if (now >= span.start) {
    return {
      phase: "now",
      ratio: Math.min(1, Math.max(0, (now - span.start) / (span.end - span.start))),
      remainingMs: span.end - now,
      untilMs: 0,
    }
  }
  const untilMs = span.start - now
  if (untilMs <= horizon) {
    return { phase: "soon", ratio: Math.min(1, Math.max(0, 1 - untilMs / horizon)), remainingMs: 0, untilMs }
  }
  return { phase: "later", ratio: 0, remainingMs: 0, untilMs }
}

function pad2(value: number): string {
  return value < 10 ? `0${value}` : String(value)
}

export interface CalendarClockOptions {
  hour12?: boolean
  am?: string
  pm?: string
}

export function formatHourMinute(hour: number, minute: number, options: CalendarClockOptions = {}): string {
  const h = mod(Math.trunc(Number.isFinite(hour) ? hour : 0), 24)
  const m = mod(Math.trunc(Number.isFinite(minute) ? minute : 0), 60)
  if (!options.hour12) return `${pad2(h)}:${pad2(m)}`
  const suffix = h < 12 ? (options.am ?? "AM") : (options.pm ?? "PM")
  return `${h % 12 === 0 ? 12 : h % 12}:${pad2(m)} ${suffix}`
}

export function formatTimeOf(epochMs: number, zone: ZoneOffset, options: CalendarClockOptions = {}): string {
  const parts = timeParts(epochMs, zone)
  return parts ? formatHourMinute(parts.hour, parts.minute, options) : ""
}

export function formatTimeRange(
  start: number,
  end: number,
  zone: ZoneOffset,
  options: CalendarClockOptions = {},
): string {
  const span = eventSpan({ id: "", start, end })
  if (!span) return ""
  const from = formatTimeOf(span.start, zone, options)
  if (span.end === span.start) return from
  const dayDelta = dayOf(span.end, zone) - dayOf(span.start, zone)
  const to = formatTimeOf(span.end, zone, options)
  return dayDelta > 0 ? `${from}–${to} +${dayDelta}` : `${from}–${to}`
}

export function formatSpan(ms: number): string {
  const minutes = Number.isFinite(ms) && ms > 0 ? Math.ceil(ms / MINUTE) : 0
  if (minutes < 60) return `${minutes} min`
  if (minutes < 24 * 60) {
    const hours = Math.round(minutes / 6) / 10
    return `${hours} h`
  }
  return `${Math.round(minutes / 144) / 10} d`
}

export function nameAt(names: readonly string[], index: number, fallback: readonly string[]): string {
  return names[index] ?? fallback[index] ?? ""
}

export interface DayNames {
  weekdays?: readonly string[]
  months?: readonly string[]
}

export function formatDayTitle(dayNumber: number, names: DayNames = {}): string {
  const date = civilFromDays(dayNumber)
  const weekday = nameAt(names.weekdays ?? calendarWeekdays, weekdayOf(dayNumber), calendarWeekdays)
  const month = nameAt(names.months ?? calendarMonths, date.month, calendarMonths)
  return `${weekday} ${date.day} ${month} ${date.year}`
}

export function formatWeekRange(firstDay: number, lastDay: number, names: DayNames = {}): string {
  const months = names.months ?? calendarMonths
  const a = civilFromDays(firstDay)
  const b = civilFromDays(lastDay)
  const short = (month: number) => nameAt(months, month, calendarMonths).slice(0, 3)
  if (a.year !== b.year) return `${a.day} ${short(a.month)} ${a.year} – ${b.day} ${short(b.month)} ${b.year}`
  if (a.month !== b.month) return `${a.day} ${short(a.month)} – ${b.day} ${short(b.month)} ${b.year}`
  return `${a.day}–${b.day} ${short(a.month)} ${a.year}`
}

export interface EventStatusLabels {
  now: (remaining: string) => string
  soon: (until: string) => string
  later: (startText: string) => string
  past: (endedAt: string) => string
  elapsed: (percent: number) => string
}

export const defaultEventStatusLabels: EventStatusLabels = {
  now: (remaining) => `Now · ${remaining} left`,
  soon: (until) => `In ${until}`,
  later: (startText) => startText,
  past: (endedAt) => `Ended ${endedAt}`,
  elapsed: (percent) => `${percent}% elapsed`,
}

export interface StatusTextOptions extends CalendarClockOptions {
  labels?: Partial<EventStatusLabels>
  weekdays?: readonly string[]
}

export function eventStatusText(
  progress: EventProgress,
  event: CalendarEventTiming,
  now: number,
  zone: ZoneOffset,
  options: StatusTextOptions = {},
): string {
  const labels = { ...defaultEventStatusLabels, ...options.labels }
  const span = eventSpan(event)
  if (!span) return ""
  if (progress.phase === "past") return labels.past(formatTimeOf(span.end, zone, options))
  if (progress.phase === "now") return labels.now(formatSpan(progress.remainingMs))
  if (progress.phase === "soon") return labels.soon(formatSpan(progress.untilMs))
  const clock = formatTimeOf(span.start, zone, options)
  const day = dayOf(span.start, zone)
  if (day === dayOf(now, zone)) return labels.later(clock)
  const weekday = nameAt(options.weekdays ?? calendarWeekdays, weekdayOf(day), calendarWeekdays)
  return labels.later(`${weekday} ${clock}`)
}

export function densityLevel(count: number, steps = 4): number {
  if (!Number.isFinite(count) || count <= 0) return 0
  const cap = Number.isFinite(steps) && steps >= 1 ? Math.trunc(steps) : 4
  return Math.min(cap, Math.ceil(count))
}

export interface DayGroup<T> {
  day: number
  events: T[]
}

export function groupByStartDay<T extends CalendarEventTiming>(events: readonly T[], zone: ZoneOffset): DayGroup<T>[] {
  const groups = new Map<number, T[]>()
  for (const event of events) {
    const span = eventSpan(event)
    if (!span) continue
    const day = dayOf(span.start, zone)
    const group = groups.get(day)
    if (group) group.push(event)
    else groups.set(day, [event])
  }
  return [...groups.entries()]
    .toSorted(([a], [b]) => a - b)
    .map(([day, items]) => ({ day, events: items.toSorted(compareEvents) }))
}

export function pageOf<T>(
  items: readonly T[],
  page: number,
  pageSize: number,
): { items: T[]; page: number; pageCount: number } {
  const size = Number.isFinite(pageSize) && pageSize >= 1 ? Math.trunc(pageSize) : 7
  const pageCount = Math.max(1, Math.ceil(items.length / size))
  const current = Number.isFinite(page) ? Math.max(0, Math.min(pageCount - 1, Math.trunc(page))) : 0
  return { items: items.slice(current * size, current * size + size), page: current, pageCount }
}

export function pastEvents<T extends CalendarEventTiming>(events: readonly T[], now: number): T[] {
  if (!isTime(now)) return []
  return events
    .filter((event) => {
      const span = eventSpan(event)
      return span !== null && span.end <= now
    })
    .toSorted((a, b) => {
      const sa = eventSpan(a)
      const sb = eventSpan(b)
      return (sa?.end ?? 0) - (sb?.end ?? 0) || (sa?.start ?? 0) - (sb?.start ?? 0) || compareText(a.id, b.id)
    })
}

export function formatUtcOffset(zone: ZoneOffset, epochMs: number): string {
  const offset = offsetAt(zone, epochMs)
  const sign = offset < 0 ? "−" : "+"
  const abs = Math.abs(offset)
  return `UTC${sign}${pad2(Math.floor(abs / 60))}:${pad2(abs % 60)}`
}
