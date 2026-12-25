import { t } from "../i18n"
import { clock, dayOf, shortDate } from "./format"

/** A moment as it reads inside a sentence: "today, 14:00", "yesterday, 09:10", or the date with its time. */
export function dayTime(unixSeconds: number, nowMs: number): string {
  const time = clock(unixSeconds)
  const day = dayOf(unixSeconds, nowMs)
  if (day === "earlier" || unixSeconds * 1000 >= new Date(nowMs).setHours(24, 0, 0, 0))
    return t("app.when.day", { date: shortDate(unixSeconds), time })
  return t(`app.when.${day}`, { time })
}
