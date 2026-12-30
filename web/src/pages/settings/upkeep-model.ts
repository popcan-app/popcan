import type { MessageKey } from "../../i18n"

export interface UpkeepEntry {
  job: string
  status: string
  count?: number
  code?: string
}

export const UPKEEP_DAYS = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"] as const

export const UPKEEP_HOURS = [1, 2, 3, 4, 6] as const

export const dayLabel: Record<(typeof UPKEEP_DAYS)[number], MessageKey> = {
  mon: "settings.upkeep.day.mon",
  tue: "settings.upkeep.day.tue",
  wed: "settings.upkeep.day.wed",
  thu: "settings.upkeep.day.thu",
  fri: "settings.upkeep.day.fri",
  sat: "settings.upkeep.day.sat",
  sun: "settings.upkeep.day.sun",
}

const jobLabel: Record<string, MessageKey> = {
  apps: "settings.upkeep.job.apps",
  dexopt: "settings.upkeep.job.dexopt",
  cleanup: "settings.upkeep.job.cleanup",
  blocklists: "settings.upkeep.job.blocklists",
  phoneImage: "settings.upkeep.job.phoneImage",
  phoneCopy: "settings.upkeep.job.phoneCopy",
  machines: "settings.upkeep.job.machines",
}

const doneLabel: Record<string, MessageKey> = {
  apps: "settings.upkeep.result.apps",
  dexopt: "settings.upkeep.result.dexopt",
  cleanup: "settings.upkeep.result.cleanup",
  blocklists: "settings.upkeep.result.blocklists",
  phoneImage: "settings.upkeep.result.phoneImage",
  phoneCopy: "settings.upkeep.result.phoneCopy",
  machines: "settings.upkeep.result.machines",
}

const codeLabel: Record<string, MessageKey> = {
  error: "settings.upkeep.result.error",
  timeout: "settings.upkeep.result.timeout",
  "rolled-back": "settings.upkeep.result.rolledBack",
  signature: "settings.upkeep.result.signature",
  off: "settings.upkeep.result.off",
  unsupported: "settings.upkeep.result.unsupported",
  "phone-off": "settings.upkeep.result.phoneOff",
  busy: "settings.upkeep.result.busy",
  downloaded: "settings.upkeep.result.downloaded",
  "no-space": "settings.upkeep.result.noSpace",
  "slow-start": "settings.upkeep.result.slowStart",
}

export const statusLabel: Record<"done" | "nothing" | "skipped" | "failed" | "late", MessageKey> = {
  done: "settings.upkeep.status.done",
  nothing: "settings.upkeep.status.nothing",
  skipped: "settings.upkeep.status.skipped",
  failed: "settings.upkeep.status.failed",
  late: "settings.upkeep.status.late",
}

/** The job did not do its work: failed, late, or skipped for want of space. */
export const noSpace = (e: Pick<UpkeepEntry, "code">): boolean => e.code === "no-space"

export const notDone = (e: UpkeepEntry): boolean => e.status === "failed" || e.status === "late" || noSpace(e)

export function failedFirst<T extends { last?: UpkeepEntry }>(jobs: readonly T[]): T[] {
  const bad = (j: T) => (j.last && notDone(j.last) ? 0 : 1)
  return jobs.toSorted((a, b) => bad(a) - bad(b))
}

function pick(map: Record<string, MessageKey>, k: string): MessageKey | undefined {
  return Object.hasOwn(map, k) ? map[k] : undefined
}

export function jobKey(job: string): MessageKey | undefined {
  return pick(jobLabel, job)
}

const machinesFailed: ReadonlySet<string> = new Set([
  "offline",
  "unwell",
  "disk-full",
  "boot-full",
  "no-kernel",
  "failed",
  "went-back",
  "cut-off",
  "no-way-back",
  "lost",
])

/** What a log line says beside the job's name, and whether its count is bytes. */
export function resultKey(e: UpkeepEntry): { key: MessageKey; bytes: boolean } | undefined {
  if (e.job === "machines" && e.code && machinesFailed.has(e.code))
    return { key: "settings.upkeep.result.machinesFailed", bytes: false }
  const code = e.code ? pick(codeLabel, e.code) : undefined
  if (code) return { key: code, bytes: false }
  if (e.status === "late") return { key: "settings.upkeep.result.late", bytes: false }
  if (e.status === "failed") return { key: "settings.upkeep.result.error", bytes: false }
  if (e.status === "nothing") return { key: "settings.upkeep.result.nothing", bytes: false }
  const done = e.status === "done" ? pick(doneLabel, e.job) : undefined
  if (done) return { key: done, bytes: e.job === "cleanup" }
  return undefined
}

/** Every half hour of the day as HH:MM, the form `upkeep.start` takes, with the current start in its place. */
export function startTimes(current?: string): string[] {
  const out: string[] = []
  for (let m = 0; m < 24 * 60; m += 30) {
    out.push(`${String(Math.floor(m / 60)).padStart(2, "0")}:${String(m % 60).padStart(2, "0")}`)
  }
  if (current && /^\d{2}:\d{2}$/.test(current) && !out.includes(current)) {
    out.push(current)
    out.sort()
  }
  return out
}

/** What the panel says when Run now is refused: already running (409) or anything else. */
export function runError(status: number | undefined): MessageKey {
  return status === 409 ? "settings.upkeep.run.busy" : "settings.upkeep.run.failed"
}
