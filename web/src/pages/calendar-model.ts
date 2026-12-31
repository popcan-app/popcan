import {
  civilFromDays,
  type CalendarEvent,
  type CalendarEventDetail,
  type CalendarSource,
  type EventTone,
} from "@popcan/ui"
import type { CalendarEventItem, CalendarInput, CalendarSource as ApiSource } from "../api/api.gen"

export interface SourceNames {
  popcan: string
  imported: string
  device: string
}

export function sourceGroup(s: { source: string }, names: SourceNames): string {
  if (s.source === "device") return names.device
  return s.source === "import" ? names.imported : names.popcan
}

export function sourceRows(sources: readonly ApiSource[], names: SourceNames): CalendarSource[] {
  return sources.map((s) => ({
    id: s.id,
    name: s.name,
    device: sourceGroup(s, names),
    tone: s.tone as EventTone,
    count: s.count,
  }))
}

export function sourceKey(e: { calendar: string; source: string }): string {
  return `${e.source}:${e.calendar}`
}

export function toEvent(e: CalendarEventItem, deviceName?: string): CalendarEvent {
  return {
    id: e.id,
    title: e.title,
    start: e.start * 1000,
    end: e.end * 1000,
    allDay: e.allDay,
    calendar: e.calendar,
    source: e.source === "device" ? deviceName : undefined,
    location: e.location,
    tone: e.tone as EventTone,
  }
}

export function toDetail(e: CalendarEventItem, deviceName?: string): CalendarEventDetail {
  return {
    ...toEvent(e, deviceName),
    notes: e.note,
    deviceId: e.onDevice ? "phone" : undefined,
  }
}

const pad = (n: number) => String(n).padStart(2, "0")

export function dayDefaults(day: number, startHour = 9): { start: string; end: string } {
  const d = civilFromDays(day)
  const date = `${String(d.year).padStart(4, "0")}-${pad(d.month + 1)}-${pad(d.day)}`
  const h = Math.min(Math.max(Math.trunc(startHour), 0), 22)
  return { start: `${date}T${pad(h)}:00`, end: `${date}T${pad(h + 1)}:00` }
}

const DAY = 86_400

const utcDay = (at: number) => new Date(at * 1000).toISOString().slice(0, 10)

function localTime(at: number): string {
  const d = new Date(at * 1000)
  const date = `${String(d.getFullYear()).padStart(4, "0")}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
  return `${date}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

/** The start and the end as the fields of the form show them. All-day events are whole days of UTC, their end is the day after. */
export function eventTimes(e: Pick<CalendarEventItem, "start" | "end" | "allDay">): { start: string; end: string } {
  if (e.allDay) return { start: utcDay(e.start), end: utcDay(Math.max(e.start, e.end - DAY)) }
  return { start: localTime(e.start), end: localTime(e.end) }
}

export type EventFields = Record<"title" | "calendar" | "location" | "note" | "start" | "end", string>

/** What the form asks the server to keep, or nothing when the times make no event. What the form does not show stays. */
export function eventInput(f: EventFields, old?: CalendarEventItem): CalendarInput | undefined {
  const before = old && eventTimes(old)
  const read = (value: string) => Math.floor(Date.parse(old?.allDay ? `${value}T00:00Z` : value) / 1000)
  const start = old && f.start === before?.start ? old.start : read(f.start)
  const end = old && f.end === before?.end ? old.end : read(f.end) + (old?.allDay ? DAY : 0)
  if (!Number.isFinite(start) || !Number.isFinite(end) || end < start) return undefined
  return {
    title: f.title.trim(),
    calendar: f.calendar.trim(),
    location: f.location.trim(),
    note: f.note,
    start,
    end,
    ...(old && { allDay: old.allDay, rrule: old.rrule, zone: old.zone }),
  }
}

const spans = [
  ["weeks", 7 * DAY],
  ["days", DAY],
  ["hours", 3600],
  ["minutes", 60],
] as const

/** How long before or after an event it reminds, in the largest unit that needs no part of it. */
export function alarmSpan(before: number): { unit: (typeof spans)[number][0]; count: number } {
  const s = Math.max(60, Math.round(Math.abs(before) / 60) * 60)
  const [unit, size] = spans.find(([, n]) => s % n === 0) ?? spans[3]
  return { unit, count: s / size }
}

export type Scope = "one" | "all"

/** The id that stands for this one time of an event, or for every time of it. */
export const scopeId = (e: Pick<CalendarEventItem, "id" | "eventId">, scope: Scope) =>
  scope === "one" ? e.id : e.eventId

export const oneOfMany = (e: Pick<CalendarEventItem, "id" | "eventId" | "repeats">) =>
  e.repeats === true && e.id !== e.eventId
