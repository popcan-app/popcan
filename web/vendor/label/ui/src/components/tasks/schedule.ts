import { isInstant, safeOffset } from "./task-format"

export type IntervalUnit = "minutes" | "hours"

export interface ScheduleWindow {
  from: number
  to: number
  days: readonly number[]
}

export type Schedule =
  | { kind: "interval"; every: number; unit: IntervalUnit; window?: ScheduleWindow }
  | { kind: "daily"; at: number }
  | { kind: "weekly"; days: readonly number[]; at: number }
  | { kind: "cron"; expression: string }
  | { kind: "event"; event: string }

export type ScheduleKind = Schedule["kind"]

export const scheduleKinds: readonly ScheduleKind[] = ["interval", "daily", "weekly", "cron", "event"]

export const defaultScheduleWindow: ScheduleWindow = { from: 8 * 60, to: 20 * 60, days: [0, 1, 2, 3, 4, 5, 6] }

export type CronField = "minute" | "hour" | "dayOfMonth" | "month" | "dayOfWeek"

export const cronFields: readonly CronField[] = ["minute", "hour", "dayOfMonth", "month", "dayOfWeek"]

export type CronErrorCode = "empty" | "tooLong" | "fieldCount" | "syntax" | "range" | "step" | "tooMany"

export interface CronError {
  field: CronField | "expression"
  code: CronErrorCode
}

export interface CronSpec {
  minute: readonly number[]
  hour: readonly number[]
  dayOfMonth: readonly number[]
  month: readonly number[]
  dayOfWeek: readonly number[]
  dayOfMonthAny: boolean
  dayOfWeekAny: boolean
}

export type CronResult = { ok: true; spec: CronSpec } | { ok: false; errors: CronError[] }

export const MAX_CRON_LENGTH = 120
export const MAX_CRON_PARTS = 24
export const MAX_NEXT_RUNS = 5
export const MAX_SCHEDULE_INTERVAL = { minutes: 720, hours: 24 } as const
export const MAX_EVENT_ID_LENGTH = 64
const SEARCH_DAYS = 4 * 366 + 1
const MINUTE = 60_000
const DAY = 24 * 60 * MINUTE

const bounds: Record<CronField, readonly [number, number]> = {
  minute: [0, 59],
  hour: [0, 23],
  dayOfMonth: [1, 31],
  month: [1, 12],
  dayOfWeek: [0, 7],
}

function isDigit(code: number): boolean {
  return code >= 48 && code <= 57
}

function parseNumber(text: string): number | null {
  if (text.length === 0 || text.length > 2) return null
  for (let i = 0; i < text.length; i += 1) {
    if (!isDigit(text.charCodeAt(i))) return null
  }
  return Number(text)
}

function isSpace(code: number): boolean {
  return code === 32 || code === 9
}

export function splitCron(expression: string): string[] {
  const parts: string[] = []
  let current = ""
  for (let i = 0; i < expression.length; i += 1) {
    if (isSpace(expression.charCodeAt(i))) {
      if (current) parts.push(current)
      current = ""
    } else {
      current += expression[i]
    }
  }
  if (current) parts.push(current)
  return parts
}

function parseField(field: CronField, text: string): { values: number[] } | { error: CronErrorCode } {
  const [min, max] = bounds[field]
  const parts = text.split(",")
  if (parts.length > MAX_CRON_PARTS) return { error: "tooMany" }
  const seen = new Set<number>()
  for (const part of parts) {
    const slash = part.split("/")
    if (slash.length > 2) return { error: "syntax" }
    const [rangeText = "", stepText] = slash
    let step = 1
    if (stepText !== undefined) {
      const parsed = parseNumber(stepText)
      if (parsed === null) return { error: "syntax" }
      if (parsed < 1 || parsed > max - min + 1) return { error: "step" }
      step = parsed
    }
    let start: number
    let end: number
    if (rangeText === "*") {
      start = min
      end = max
    } else {
      const dash = rangeText.split("-")
      if (dash.length > 2) return { error: "syntax" }
      const from = parseNumber(dash[0] ?? "")
      const to = dash.length === 2 ? parseNumber(dash[1] ?? "") : from
      if (from === null || to === null) return { error: "syntax" }
      if (from < min || to > max || from > to) return { error: "range" }
      start = from
      end = stepText !== undefined && dash.length === 1 ? max : to
    }
    for (let value = start; value <= end; value += step) {
      seen.add(field === "dayOfWeek" && value === 7 ? 0 : value)
    }
  }
  return { values: [...seen].toSorted((a, b) => a - b) }
}

function hasControl(text: string): boolean {
  for (let i = 0; i < text.length; i += 1) {
    const code = text.charCodeAt(i)
    if ((code < 32 && code !== 9) || (code >= 127 && code <= 159)) return true
    if (code === 0x200e || code === 0x200f || (code >= 0x202a && code <= 0x202e) || (code >= 0x2066 && code <= 0x2069))
      return true
  }
  return false
}

export function validateCron(expression: string): CronResult {
  if (expression.length > MAX_CRON_LENGTH) return { ok: false, errors: [{ field: "expression", code: "tooLong" }] }
  if (hasControl(expression)) return { ok: false, errors: [{ field: "expression", code: "syntax" }] }
  const parts = splitCron(expression)
  if (parts.length === 0) return { ok: false, errors: [{ field: "expression", code: "empty" }] }
  if (parts.length !== 5) return { ok: false, errors: [{ field: "expression", code: "fieldCount" }] }
  const errors: CronError[] = []
  const values: Partial<Record<CronField, number[]>> = {}
  cronFields.forEach((field, index) => {
    const result = parseField(field, parts[index] ?? "")
    if ("error" in result) errors.push({ field, code: result.error })
    else values[field] = result.values
  })
  if (errors.length > 0) return { ok: false, errors }
  return {
    ok: true,
    spec: {
      minute: values.minute ?? [],
      hour: values.hour ?? [],
      dayOfMonth: values.dayOfMonth ?? [],
      month: values.month ?? [],
      dayOfWeek: values.dayOfWeek ?? [],
      dayOfMonthAny: parts[2] === "*",
      dayOfWeekAny: parts[4] === "*",
    },
  }
}

export type ScheduleErrorCode = "interval" | "time" | "days" | "window" | "event"

export interface ScheduleError {
  field: CronField | "expression" | "every" | "at" | "days" | "window" | "windowDays" | "event"
  code: CronErrorCode | ScheduleErrorCode
}

export function isMinuteOfDay(at: number): boolean {
  return Number.isInteger(at) && at >= 0 && at < 1440
}

export function cleanWeekdays(days: readonly number[]): number[] {
  const set = new Set<number>()
  for (const day of days) {
    if (Number.isInteger(day) && day >= 0 && day <= 6) set.add(day)
  }
  return [...set].toSorted((a, b) => a - b)
}

export function validateWindow(window: ScheduleWindow): ScheduleError[] {
  const errors: ScheduleError[] = []
  if (!isMinuteOfDay(window.from) || !isMinuteOfDay(window.to) || window.from >= window.to)
    errors.push({ field: "window", code: "window" })
  if (cleanWeekdays(window.days).length === 0) errors.push({ field: "windowDays", code: "days" })
  return errors
}

export function isEventId(event: string): boolean {
  return event.length > 0 && event.length <= MAX_EVENT_ID_LENGTH && !hasControl(event)
}

export function validateSchedule(schedule: Schedule, events?: readonly string[]): ScheduleError[] {
  switch (schedule.kind) {
    case "interval": {
      const max = MAX_SCHEDULE_INTERVAL[schedule.unit] ?? 0
      const errors: ScheduleError[] =
        Number.isInteger(schedule.every) && schedule.every >= 1 && schedule.every <= max
          ? []
          : [{ field: "every", code: "interval" }]
      return schedule.window ? [...errors, ...validateWindow(schedule.window)] : errors
    }
    case "event":
      return isEventId(schedule.event) && (!events || events.includes(schedule.event))
        ? []
        : [{ field: "event", code: "event" }]
    case "daily":
      return isMinuteOfDay(schedule.at) ? [] : [{ field: "at", code: "time" }]
    case "weekly": {
      const errors: ScheduleError[] = []
      if (!isMinuteOfDay(schedule.at)) errors.push({ field: "at", code: "time" })
      if (cleanWeekdays(schedule.days).length === 0) errors.push({ field: "days", code: "days" })
      return errors
    }
    case "cron": {
      const result = validateCron(schedule.expression)
      return result.ok ? [] : result.errors
    }
  }
  return []
}

interface Plan {
  slots: readonly number[]
  matchesDay: (dayOfMonth: number, month: number, dayOfWeek: number) => boolean
}

const everyDay = () => true

function planFor(schedule: Schedule): Plan | null {
  if (validateSchedule(schedule).length > 0) return null
  switch (schedule.kind) {
    case "interval": {
      const step = schedule.unit === "hours" ? schedule.every * 60 : schedule.every
      const slots: number[] = []
      const window = schedule.window
      if (!window) {
        for (let minute = 0; minute < 1440; minute += step) slots.push(minute)
        return { slots, matchesDay: everyDay }
      }
      for (let minute = window.from; minute <= window.to; minute += step) slots.push(minute)
      const days = new Set(cleanWeekdays(window.days))
      return { slots, matchesDay: (_dom, _month, dow) => days.has(dow) }
    }
    case "event":
      return null
    case "daily":
      return { slots: [schedule.at], matchesDay: everyDay }
    case "weekly": {
      const days = new Set(cleanWeekdays(schedule.days))
      return { slots: [schedule.at], matchesDay: (_dom, _month, dow) => days.has(dow) }
    }
    case "cron": {
      const result = validateCron(schedule.expression)
      if (!result.ok) return null
      const { spec } = result
      const slots = spec.hour.flatMap((hour) => spec.minute.map((minute) => hour * 60 + minute))
      const doms = new Set(spec.dayOfMonth)
      const months = new Set(spec.month)
      const dows = new Set(spec.dayOfWeek)
      return {
        slots,
        matchesDay: (dom, month, dow) => {
          if (!months.has(month)) return false
          if (spec.dayOfMonthAny && spec.dayOfWeekAny) return true
          if (spec.dayOfMonthAny) return dows.has(dow)
          if (spec.dayOfWeekAny) return doms.has(dom)
          return doms.has(dom) || dows.has(dow)
        },
      }
    }
  }
  return null
}

export function nextRuns(schedule: Schedule, now: number, offsetMinutes = 0, count = MAX_NEXT_RUNS): number[] {
  const limit = Number.isFinite(count) ? Math.max(0, Math.min(MAX_NEXT_RUNS, Math.floor(count))) : 0
  if (limit === 0 || !isInstant(now)) return []
  const plan = planFor(schedule)
  if (!plan || plan.slots.length === 0) return []
  const offset = safeOffset(offsetMinutes) * MINUTE
  const local = now + offset
  const firstDay = Math.floor(local / DAY) * DAY
  const runs: number[] = []
  for (let day = 0; day < SEARCH_DAYS && runs.length < limit; day += 1) {
    const start = firstDay + day * DAY
    const date = new Date(start)
    if (!plan.matchesDay(date.getUTCDate(), date.getUTCMonth() + 1, date.getUTCDay())) continue
    for (const slot of plan.slots) {
      const at = start + slot * MINUTE
      if (at <= local) continue
      runs.push(at - offset)
      if (runs.length >= limit) break
    }
  }
  return runs
}

export function parseTimeInput(value: string): number {
  if (value.length < 4 || value.length > 8) return Number.NaN
  const parts = value.split(":")
  if (parts.length < 2 || parts.length > 3) return Number.NaN
  const [hText = "", mText = "", sText] = parts
  const hour = parseNumber(hText)
  const minute = mText.length === 2 ? parseNumber(mText) : null
  if (hour === null || minute === null || hour > 23 || minute > 59) return Number.NaN
  if (sText !== undefined) {
    const second = sText.length === 2 ? parseNumber(sText) : null
    if (second === null || second > 59) return Number.NaN
  }
  return hour * 60 + minute
}

export function formatTimeInput(at: number): string {
  if (!isMinuteOfDay(at)) return ""
  const hour = Math.floor(at / 60)
  const minute = at % 60
  return `${hour < 10 ? "0" : ""}${hour}:${minute < 10 ? "0" : ""}${minute}`
}

export function convertSchedule(schedule: Schedule, kind: ScheduleKind, event = ""): Schedule {
  if (schedule.kind === kind) return schedule
  const at = schedule.kind === "daily" || schedule.kind === "weekly" ? schedule.at : 9 * 60
  switch (kind) {
    case "interval":
      return { kind: "interval", every: 1, unit: "hours" }
    case "daily":
      return { kind: "daily", at }
    case "weekly":
      return { kind: "weekly", days: [1], at }
    case "cron":
      return { kind: "cron", expression: toCron(schedule) }
    case "event":
      return { kind: "event", event }
  }
  return schedule
}

function cronList(values: readonly number[], min: number, max: number): string {
  const first = values[0] ?? min
  const last = values.at(-1) ?? min
  if (values.length === max - min + 1) return "*"
  if (values.length >= 3) {
    const step = (values[1] ?? first) - first
    if (step > 0 && values.every((value, index) => value === first + index * step)) {
      if (last + step > max) return first === min ? `*/${step}` : `${first}/${step}`
      return step === 1 ? `${first}-${last}` : `${first}-${last}/${step}`
    }
  }
  return values.join(",")
}

interface IntervalCron {
  expression: string
  exact: boolean
}

function intervalCron(every: number, unit: IntervalUnit, window?: ScheduleWindow): IntervalCron {
  const step = unit === "hours" ? every * 60 : every
  const valid = window && validateWindow(window).length === 0 ? window : undefined
  const from = valid ? valid.from : 0
  const to = valid ? valid.to : 1439
  const byHour = new Map<number, number[]>()
  for (let minute = from; minute <= to; minute += step) {
    const hour = Math.floor(minute / 60)
    const minutes = byHour.get(hour) ?? []
    minutes.push(minute % 60)
    byHour.set(hour, minutes)
  }
  const counts = new Map<string, { minutes: number[]; count: number }>()
  for (const minutes of byHour.values()) {
    const key = minutes.join(",")
    const entry = counts.get(key)
    if (entry) entry.count += 1
    else counts.set(key, { minutes, count: 1 })
  }
  let dominant: { minutes: number[]; count: number } | undefined
  for (const entry of counts.values()) {
    if (
      !dominant ||
      entry.count > dominant.count ||
      (entry.count === dominant.count && entry.minutes.length > dominant.minutes.length)
    )
      dominant = entry
  }
  const minutes = dominant?.minutes ?? [0]
  const hours = [...byHour].filter(([, list]) => minutes.every((minute) => list.includes(minute))).map(([hour]) => hour)
  const days = valid ? cleanWeekdays(valid.days) : []
  const dow = !valid || days.length === 7 ? "*" : days.join(",")
  return {
    expression: `${cronList(minutes, 0, 59)} ${cronList(hours, 0, 23)} * * ${dow}`,
    exact: counts.size === 1,
  }
}

export function isExactCron(schedule: Schedule): boolean {
  if (schedule.kind !== "interval") return schedule.kind !== "event" && validateSchedule(schedule).length === 0
  if (validateSchedule(schedule).length > 0) return false
  return intervalCron(schedule.every, schedule.unit, schedule.window).exact
}

export function toCron(schedule: Schedule): string {
  switch (schedule.kind) {
    case "interval": {
      const max = MAX_SCHEDULE_INTERVAL[schedule.unit] ?? 0
      if (!Number.isInteger(schedule.every) || schedule.every < 1 || schedule.every > max) return "0 * * * *"
      return intervalCron(schedule.every, schedule.unit, schedule.window).expression
    }
    case "daily":
      return isMinuteOfDay(schedule.at) ? `${schedule.at % 60} ${Math.floor(schedule.at / 60)} * * *` : "0 9 * * *"
    case "weekly": {
      const days = cleanWeekdays(schedule.days)
      if (!isMinuteOfDay(schedule.at) || days.length === 0) return "0 9 * * 1"
      return `${schedule.at % 60} ${Math.floor(schedule.at / 60)} * * ${days.join(",")}`
    }
    case "cron":
      return schedule.expression
    case "event":
      return "0 9 * * *"
  }
  return "0 9 * * *"
}

export const defaultCronErrorText: Record<CronErrorCode | ScheduleErrorCode, string> = {
  empty: "Enter five fields: minute, hour, day of month, month and day of week.",
  tooLong: `Use at most ${MAX_CRON_LENGTH} characters.`,
  fieldCount: "Use exactly five fields: minute, hour, day of month, month and day of week.",
  syntax: "Use numbers, *, ranges like 1-5, lists like 1,3 and steps like */15.",
  range: "A value is out of range for this field.",
  step: "A step must be at least 1 and fit the field.",
  tooMany: `Use at most ${MAX_CRON_PARTS} list items in one field.`,
  interval: "Choose a whole number in the allowed range.",
  time: "Choose a time.",
  days: "Choose at least one day.",
  window: "The window must start before it ends.",
  event: "Choose an event from the list.",
}

export const defaultCronFieldLabels: Record<CronField, string> = {
  minute: "Minute",
  hour: "Hour",
  dayOfMonth: "Day of month",
  month: "Month",
  dayOfWeek: "Day of week",
}
