import { dayIndexOf, type BackupAttempt } from "@popcan/ui"
import type {
  BackupContent,
  BackupItem,
  BackupPlace,
  BackupPlan,
  BackupRules,
  BackupStatus,
  OwnBackup,
  OwnBackupStatus,
  OwnRestore,
} from "../api/api.gen"

type Dated = Pick<OwnBackup, "status" | "created">

export function attemptsOf(items: readonly Dated[]): BackupAttempt[] {
  const byDay = new Map<number, BackupAttempt>()
  for (const b of items) {
    if (b.status !== "done" && b.status !== "failed") continue
    const day = dayIndexOf(b.created * 1000, -new Date(b.created * 1000).getTimezoneOffset())
    if (b.status === "done") byDay.set(day, { day, status: "ok" })
    else if (!byDay.has(day)) byDay.set(day, { day, status: "failed" })
  }
  return [...byDay.values()].toSorted((a, b) => a.day - b.day)
}

/** Why there is no copy of the phone. */
export function failureOf({ error }: Pick<BackupItem, "error">) {
  return error === "no-space" ? "noSpace" : error === "interrupted" ? "interrupted" : "failed"
}

/** Only a finished backup has something to bring back; the others are told apart so that none offers it. The newest first. */
export function splitDone<T extends { status: string; created: number }>(items: readonly T[]) {
  const sorted = items.toSorted((a, b) => b.created - a.created)
  return {
    done: sorted.filter((b) => b.status === "done"),
    broken: sorted.filter((b) => b.status === "failed"),
  }
}

export function keyFile(id: string): string {
  return `popcan-backup-key-${id.slice(0, 8)}.txt`
}

export type Why = "weekly" | "manual" | "image" | "server" | { app: string }

/** What a copy of the phone was made for. */
export function whyOf(b: Pick<BackupItem, "label" | "trigger" | "phoneOnly">): Why {
  if (b.label === "image") return "image"
  if (b.label?.startsWith("app:")) return { app: b.label.slice(4) }
  if (b.trigger === "weekly") return "weekly"
  return b.phoneOnly ? "manual" : "server"
}

/** Bytes of the phone's copy, or undefined when nobody knows them. */
export function copySize(b: Pick<BackupItem, "devices">): number | undefined {
  const size = b.devices.reduce((n, d) => n + (d.size ?? 0), 0)
  return size > 0 ? size : undefined
}

/** The newest finished backup whose skills asked for something. */
export function newestContents(items: readonly OwnBackup[]): OwnBackup | undefined {
  const newest = splitDone(items).done[0]
  return newest && newest.contents.length > 0 ? newest : undefined
}

export function contentId(c: BackupContent): string {
  return [c.kind, c.owner, c.app ?? "", c.path].join("\n")
}

export function contentName(c: Pick<BackupContent, "owner" | "app" | "path">): string {
  return [c.owner.replace(/^skill:/, ""), c.app, c.path].filter(Boolean).join(" · ")
}

const reasons = {
  missing: "notFound",
  "phone-off": "phoneOff",
  "app-missing": "appMissing",
  "too-large": "tooLarge",
  "newer-image": "newerImage",
  failed: "failed",
} as const

export function contentReason(m: NonNullable<BackupContent["missing"]>) {
  return reasons[m]
}

/** The owner has not said yet that the key in use is saved. A key that cannot be read has no such question. */
export const keyUnsaved = (st: Pick<OwnBackupStatus, "keySaved" | "blocked">): boolean =>
  !st.keySaved && st.blocked !== "key"

export type NextDay = "today" | "tomorrow" | "other"

export function nextDay(at: number, now: number): NextDay {
  const start = new Date(now)
  start.setHours(0, 0, 0, 0)
  start.setDate(start.getDate() + 1)
  if (at * 1000 < start.getTime()) return "today"
  start.setDate(start.getDate() + 1)
  return at * 1000 < start.getTime() ? "tomorrow" : "other"
}

/** What this browser knows about a restore, because the panel starts anew in the middle of it. */
export interface Restored {
  id: string
  created: number
  /** When Popcan had started as the restore was asked for. */
  started: number
  ready?: boolean
}

/** Follows a restore asked for in this browser: it counts once it waited for the restart, and no more when it was given up. */
export function followed(
  r: Restored | undefined,
  pending: string | undefined,
  started: number | undefined,
  /** Whether the start was read after what is pending: the two answers of a restart come one by one. */
  later: boolean,
) {
  if (!r || started === undefined) return r
  if (pending === r.id) return r.ready ? r : { ...r, ready: true }
  return r.ready && later && !pending && started === r.started ? undefined : r
}

export type HeroKind =
  | "restoring"
  | "ready"
  | "restored"
  | "running"
  | "restoreFailed"
  | "blocked"
  | "placesBroken"
  | "failed"
  | "empty"
  | "unsaved"
  | "place"
  | "off"
  | "unread"
  | "oneDisk"
  | "noPhone"
  | "ok"

export interface HeroInput {
  st: OwnBackupStatus
  items: readonly OwnBackup[]
  places: readonly BackupPlace[]
  /** The list of places cannot be read. */
  placesBroken?: boolean
  plan: Pick<BackupPlan, "preset"> | undefined
  phone: Pick<BackupStatus, "weekly" | "phoneCopy"> | undefined
  restored?: Restored
  started?: number
  /** When the failed restore the owner has read about ended. */
  read: number
}

export const badRestore = (last: OwnRestore | undefined, read: number): OwnRestore | undefined =>
  last?.error && (last.finished ?? 0) > read ? last : undefined

/** The first place new backups should go to and something is wrong with. */
export const badPlace = (places: readonly BackupPlace[]): BackupPlace | undefined =>
  places.find((p) => p.used && p.error)

/** Why there is no newer copy of the phone than the last one, when the weekly one was tried since. */
export function weeklyMiss(
  st: Pick<BackupStatus, "weekly" | "phoneCopy">,
): "noRoom" | "failed" | "skipped" | undefined {
  const { weekly, phoneCopy = 0 } = st
  if (!weekly || weekly.at < phoneCopy) return undefined
  if (weekly.code === "no-space") return "noRoom"
  return weekly.status === "failed" || weekly.status === "skipped" ? weekly.status : undefined
}

/** The one thing the page speaks about first. */
export function heroOf({ st, items, places, placesBroken, plan, phone, restored, started, read }: HeroInput): HeroKind {
  if (st.restoring) return "restoring"
  if (st.pendingRestore) return "ready"
  if (restored?.ready && started !== undefined && started !== restored.started) return "restored"
  if (st.work?.kind === "backup" || items.some((b) => b.status === "running")) return "running"
  if (badRestore(st.lastRestore, read)) return "restoreFailed"
  if (st.blocked) return "blocked"
  const { done, broken } = splitDone(items)
  const [good] = done
  if (broken[0] && broken[0].created > (good?.created ?? 0)) return "failed"
  if (!good) return "empty"
  if (keyUnsaved(st)) return "unsaved"
  if (placesBroken) return "placesBroken"
  if (badPlace(places)) return "place"
  if (plan?.preset === "off") return "off"
  if (good.unread) return "unread"
  if (st.oneDisk) return "oneDisk"
  return phone && weeklyMiss(phone) === "noRoom" ? "noPhone" : "ok"
}

/** The places that have a backup whole, the only ones it can be restored from. */
export const wholeIn = (b: Pick<OwnBackup, "places">): string[] =>
  b.places.filter((s) => s.state === "done").map((s) => s.place)

/** When something of a place was last read back, whichever way. */
export function readBack(places: readonly BackupPlace[]): number | undefined {
  const at = places.flatMap((p) => [p.checked ?? 0, p.whole ?? 0, p.trial && !p.trial.error ? p.trial.at : 0])
  return Math.max(0, ...at) || undefined
}

export const keepsNothing = ({ keep }: Pick<BackupRules, "keep">): boolean =>
  keep.last + keep.daily + keep.weekly + keep.monthly === 0

export const partsFor = (every: BackupRules["checkEvery"]): number | undefined =>
  every === "week" ? 8 : every === "month" ? 4 : undefined
