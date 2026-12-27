import type { MachinePhoneMove } from "../../api/api.gen"
import { t } from "../../i18n"
import { said } from "./model"
import type { Phase } from "./progress"

const DAY = 86_400
const LAST_LIMIT = 30 * 60

/** The steps during which what moves is off, up to the one that opens it again. */
const OFF: ReadonlySet<string> = new Set(["stop", "last", "compare", "fit", "trial", "switch", "confirm", "start"])
const MOVED: ReadonlySet<string> = new Set(["switch", "confirm", "sweep"])

export const isOff = (step: string): boolean => OFF.has(step)

/** The new side is the true one from here on, so nothing can be undone. */
export const hasMoved = (step: string): boolean => MOVED.has(step)

/** A length of time as it is said: rounded, and never less than a second. */
export function lasting(seconds: number): string {
  const s = Math.max(1, Math.round(seconds))
  if (s < 60) return t("machines.lasting.seconds", { count: s })
  const minutes = Math.round(s / 60)
  if (minutes < 60) return t("machines.lasting.minutes", { count: minutes })
  const hours = Math.round(s / 3600)
  return hours < 48
    ? t("machines.lasting.hours", { count: hours })
    : t("machines.lasting.days", { count: Math.round(s / DAY) })
}

/** What Popcan would give up halfway: the copy takes more than a day, or the last part more than half an hour. */
export function tooLong(target: { seconds: number; pause: number }): "slow" | "closed" | undefined {
  if (target.seconds > DAY) return "slow"
  return target.pause > LAST_LIMIT ? "closed" : undefined
}

export const phonePhases = (to: string): Phase[] => [
  { label: t("machines.phone.move.phase.ready", { name: to }), steps: ["check", "pull", "prepare"] },
  { label: t("machines.phone.move.phase.warm"), steps: ["warm"], counts: true },
  { label: t("machines.phone.move.phase.off"), steps: ["stop", "last", "compare"], counts: true },
  { label: t("machines.phone.move.phase.fit"), steps: ["fit"] },
  { label: t("machines.phone.move.phase.start", { name: to }), steps: ["trial", "start"] },
  { label: t("machines.phone.move.phase.look"), steps: ["switch", "confirm", "sweep"] },
]

export const phoneMoves = (job: MachinePhoneMove | undefined): job is MachinePhoneMove => job?.status === "running"

export const canStopPhone = (job: MachinePhoneMove): boolean => !job.stopping && !hasMoved(job.step)

/** On the way back it is first the server the phone was on that has to be off, and only later the one it goes to. */
export const leftSilent = (job: Pick<MachinePhoneMove, "kind" | "step">): boolean =>
  job.kind === "reclaim" && job.step === "check"

const WHY = {
  apps: "machines.phone.move.why.apps",
  away: "machines.phone.move.why.away",
  broken: "machines.phone.move.why.broken",
  busy: "machines.phone.move.why.busy",
  compare: "machines.phone.move.why.differs",
  differs: "machines.phone.move.why.differs",
  disk: "machines.phone.move.why.disk",
  gone: "machines.phone.move.why.gone",
  interrupted: "machines.phone.move.why.interrupted",
  line: "machines.phone.move.why.line",
  newer: "machines.phone.move.why.newer",
  "not-built": "machines.phone.move.why.notBuilt",
  returned: "machines.phone.move.why.returned",
  stopped: "machines.phone.move.why.stopped",
  taken: "machines.phone.move.why.taken",
  trial: "machines.phone.move.why.trial",
  unfinished: "machines.phone.move.why.unfinished",
  unhealthy: "machines.phone.move.why.trial",
} as const

export const phoneWhy = (code: string): string =>
  t(Object.hasOwn(WHY, code) ? WHY[code as keyof typeof WHY] : "machines.phone.move.why.other")

/** The last move is said for a day when it did not end where it should. */
export const undoneLately = (job: MachinePhoneMove | undefined, now: number): job is MachinePhoneMove =>
  (job?.status === "failed" || job?.status === "back") && now / 1000 - job.ended < DAY

/** Of a move the server refuses a phone that is not there, not one that is. */
export const saidMove = <T>(run: () => Promise<T>): Promise<T> => said(run, { phone: "machines.phone.move.error.none" })
