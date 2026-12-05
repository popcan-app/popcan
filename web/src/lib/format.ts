import { locale } from "../i18n"

const timeFmt = new Intl.DateTimeFormat(locale, { hour: "2-digit", minute: "2-digit", hourCycle: "h23" })
const dateFmt = new Intl.DateTimeFormat(locale, { day: "numeric", month: "short" })
const dateTimeFmt = new Intl.DateTimeFormat(locale, {
  day: "numeric",
  month: "short",
  year: "numeric",
  hour: "2-digit",
  minute: "2-digit",
  hourCycle: "h23",
})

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
  return timeFmt.format(new Date(unixSeconds * 1000))
}

export function shortDate(unixSeconds: number): string {
  return dateFmt.format(new Date(unixSeconds * 1000))
}

export function dateTime(unixSeconds: number): string {
  return dateTimeFmt.format(new Date(unixSeconds * 1000))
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
