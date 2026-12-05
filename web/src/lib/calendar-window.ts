import { addMonths, civilFromDays, dayStart, daysFromCivil, startOfWeek, type ZoneOffset } from "@popcan/ui"

export type CalendarMode = "week" | "month" | "year"

export function windowOf(mode: CalendarMode, anchor: number, zone: ZoneOffset): { from: number; to: number } {
  const date = civilFromDays(anchor)
  let first: number
  let last: number
  if (mode === "week") {
    first = startOfWeek(anchor, 1)
    last = first + 7
  } else if (mode === "month") {
    first = daysFromCivil(date.year, date.month, 1) - 7
    const next = addMonths(date.year, date.month, 1)
    last = daysFromCivil(next.year, next.month, 1) + 7
  } else {
    first = daysFromCivil(date.year, 0, 1)
    last = daysFromCivil(date.year + 1, 0, 1)
  }
  return { from: Math.floor(dayStart(first, zone) / 1000), to: Math.floor(dayStart(last, zone) / 1000) }
}

export function shiftAnchor(mode: CalendarMode, anchor: number, step: number): number {
  if (mode === "week") return anchor + step * 7
  const date = civilFromDays(anchor)
  if (mode === "month") {
    const next = addMonths(date.year, date.month, step)
    return daysFromCivil(next.year, next.month, 1)
  }
  return daysFromCivil(date.year + step, 0, 1)
}
