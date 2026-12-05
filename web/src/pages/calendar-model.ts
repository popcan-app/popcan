import {
  civilFromDays,
  type CalendarEvent,
  type CalendarEventDetail,
  type CalendarSource,
  type EventTone,
} from "@popcan/ui"
import type { CalendarEventItem, CalendarSource as ApiSource } from "../api/api.gen"

export interface SourceNames {
  popcan: string
  imported: string
}

export function sourceGroup(s: { source: string; device?: string; deviceName?: string }, names: SourceNames): string {
  if (s.source === "device") return s.deviceName || s.device || names.popcan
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

export function sourceKey(e: { calendar: string; source: string; device?: string }): string {
  return `${e.source}:${e.device ?? ""}:${e.calendar}`
}

export function toEvent(e: CalendarEventItem): CalendarEvent {
  return {
    id: e.id,
    title: e.title,
    start: e.start * 1000,
    end: e.end * 1000,
    allDay: e.allDay,
    calendar: e.calendar,
    source: e.source === "device" ? e.deviceName || e.device : undefined,
    location: e.location,
    tone: e.tone as EventTone,
  }
}

export function toDetail(e: CalendarEventItem): CalendarEventDetail {
  return {
    ...toEvent(e),
    notes: e.note,
    deviceId: e.onDevice && e.device ? e.device : undefined,
  }
}

const pad = (n: number) => String(n).padStart(2, "0")

export function dayDefaults(day: number, startHour = 9): { start: string; end: string } {
  const d = civilFromDays(day)
  const date = `${String(d.year).padStart(4, "0")}-${pad(d.month + 1)}-${pad(d.day)}`
  const h = Math.min(Math.max(Math.trunc(startHour), 0), 22)
  return { start: `${date}T${pad(h)}:00`, end: `${date}T${pad(h + 1)}:00` }
}
