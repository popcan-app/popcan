import type { Status } from "@popcan/ui"
import type {
  ServerAppAway,
  ServerAppAwayDetail,
  ServerAppAwayLook,
  ServerAppCopy,
  ServerJob,
  ServerAppSecret,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { bytes, shortDate } from "../../lib/format"
import { dayOptions } from "../settings/quiet"

export type WayOut = "away" | "keep" | "gone"

/** What is chosen at first: away only when the copy would outlive this server. */
export const firstWay = (look: ServerAppAwayLook | undefined): WayOut =>
  look && !look.problem && !look.onlyHere ? "away" : "keep"

const PROBLEM = {
  off: "serverapps.away.problem.off",
  place: "serverapps.away.problem.place",
  room: "serverapps.away.problem.room",
  machine: "serverapps.away.problem.machine",
  "no-data": "serverapps.away.problem.noData",
} as const

export function awayHint(look: ServerAppAwayLook | undefined, failed: boolean, last: string): string {
  if (!look) return t(failed ? "serverapps.away.problem.other" : "serverapps.away.optionHint")
  if (look.problem) return t(PROBLEM[look.problem])
  if (look.noNew) return t("serverapps.away.optionHintOld", { when: last })
  const size = bytes(look.size)
  const frees = bytes(look.frees)
  if (look.onlyHere)
    return look.size > 0
      ? t("serverapps.away.optionHintHereFrees", { frees, size })
      : t("serverapps.away.optionHintHere")
  return look.frees > 0 ? t("serverapps.away.optionHintFrees", { size: frees }) : t("serverapps.away.optionHint")
}

const DAYS = [30, 90, 365] as const

export function daysOptions(now: number): { value: string; label: string }[] {
  const days = [...new Set([...DAYS, ...(now > 0 ? [now] : [])])].toSorted((a, b) => a - b)
  return [
    ...dayOptions(days).map(([value, label]) => ({ value, label })),
    { value: "0", label: t("serverapps.away.days.forever") },
  ]
}

/** A job that did not bring it back. */
export function missedJob(a: Pick<ServerAppAway, "job" | "way">): ServerJob | undefined {
  const job = a.job
  if (a.way !== "" || !job) return undefined
  return ["done", "running"].includes(job.status) || job.code === "stopped" ? undefined : job
}

export const awayDot = (a: ServerAppAway): Status => (a.going || a.way !== "" ? "busy" : missedJob(a) ? "warn" : "off")

export function awayText(a: ServerAppAway): string {
  if (a.going) return t("serverapps.away.going")
  if (a.way === "out") return t("serverapps.working.putaway")
  if (a.way === "back") return t("serverapps.working.restore")
  return t("serverapps.away.on", { date: shortDate(a.put) })
}

export const lastCopy = (a: ServerAppAwayDetail): ServerAppCopy | undefined => a.copies.find((c) => c.id === a.copy)

/** The passwords somebody has to give again before it can come back. */
export const askedAgain = (secrets: readonly ServerAppSecret[]) =>
  secrets.filter((s) => s.gone === true || (s.ask !== "" && !s.given))
