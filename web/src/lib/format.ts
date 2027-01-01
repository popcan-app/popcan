import { locale } from "../i18n"

export type HourCycle = "h23" | "h12"

let hourCycle: HourCycle = "h23"

function formatters(hc: HourCycle) {
  return {
    time: new Intl.DateTimeFormat(locale, { hour: "2-digit", minute: "2-digit", hourCycle: hc }),
    precise: new Intl.DateTimeFormat(locale, {
      hour: "2-digit",
      minute: "2-digit",
      second: "2-digit",
      fractionalSecondDigits: 3,
      hourCycle: hc,
    }),
    date: new Intl.DateTimeFormat(locale, { day: "numeric", month: "short" }),
    dateTime: new Intl.DateTimeFormat(locale, {
      day: "numeric",
      month: "short",
      year: "numeric",
      hour: "2-digit",
      minute: "2-digit",
      hourCycle: hc,
    }),
  }
}

let fmt = formatters(hourCycle)

export function setHourCycle(next: HourCycle): void {
  if (next === hourCycle) return
  hourCycle = next
  fmt = formatters(next)
}

export function currentHourCycle(): HourCycle {
  return hourCycle
}

const compact = new Intl.NumberFormat(locale, { notation: "compact" })
const exact = new Intl.NumberFormat(locale)

/** A count that may be large, as 950, 3.5K, 45K or 3.3M. `exactCount` is the whole of it. */
export function shortCount(n: number): string {
  return compact.format(Math.max(0, Math.round(n)))
}

export function exactCount(n: number): string {
  return exact.format(Math.max(0, Math.round(n)))
}

export type Day = "today" | "yesterday" | "earlier"

export function dayOf(unixSeconds: number, nowMs: number): Day {
  const d = new Date(unixSeconds * 1000)
  const start = new Date(nowMs)
  start.setHours(0, 0, 0, 0)
  if (d.getTime() >= start.getTime()) return "today"
  if (d.getTime() >= start.getTime() - 86_400_000) return "yesterday"
  return "earlier"
}

export function clock(unixSeconds: number): string {
  return fmt.time.format(new Date(unixSeconds * 1000))
}

export function preciseClock(ms: number): string {
  return Number.isFinite(ms) ? fmt.precise.format(new Date(ms)) : "—"
}

export function shortDate(unixSeconds: number): string {
  return fmt.date.format(new Date(unixSeconds * 1000))
}

const longDay = new Intl.DateTimeFormat(locale, { weekday: "long", day: "numeric", month: "long", timeZone: "UTC" })

/** A day of the calendar, counted from 1 January 1970, as "Friday, 4 December". */
export function dayName(day: number): string {
  return longDay.format(day * 86_400_000)
}

export function dateTime(unixSeconds: number): string {
  return fmt.dateTime.format(new Date(unixSeconds * 1000))
}

export function when(unixSeconds: number, nowMs: number): string {
  return dayOf(unixSeconds, nowMs) === "earlier" ? shortDate(unixSeconds) : clock(unixSeconds)
}

export function bytes(n: number): string {
  if (n < 1024) return `${n} B`
  const units = ["KB", "MB", "GB", "TB"]
  let v = n / 1024
  let i = 0
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return `${v.toFixed(v < 10 ? 1 : 0)} ${units[i]}`
}
