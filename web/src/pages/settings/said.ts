import { t } from "../../i18n"
import { clock, dayOf, shortDate } from "../../lib/format"

/** A moment for the middle of a sentence: "today, 14:03" or "21 Dec". */
export function saidWhen(unixSeconds: number, nowMs: number): string {
  const day = dayOf(unixSeconds, nowMs)
  return day === "earlier" ? shortDate(unixSeconds) : t(`settings.time.${day}`, { time: clock(unixSeconds) })
}

const BROWSERS = [
  ["Edg/", "Edge"],
  ["OPR/", "Opera"],
  ["Firefox/", "Firefox"],
  ["FxiOS/", "Firefox"],
  ["CriOS/", "Chrome"],
  ["Chrome/", "Chrome"],
  ["Safari/", "Safari"],
] as const

const SYSTEMS = [
  ["iPhone", "iPhone"],
  ["iPad", "iPad"],
  ["Android", "Android"],
  ["Mac OS X", "macOS"],
  ["Windows", "Windows"],
  ["CrOS", "ChromeOS"],
  ["Linux", "Linux"],
] as const

/** A browser by the name people know. What is not one keeps what it said about itself. */
export function browserName(userAgent: string): string {
  const name = BROWSERS.find(([mark]) => userAgent.includes(mark))?.[1]
  if (!name) return userAgent || t("settings.panel.security.unknownBrowser")
  const system = SYSTEMS.find(([mark]) => userAgent.includes(mark))?.[1]
  return system ? t("settings.security.browserOn", { browser: name, system }) : name
}
