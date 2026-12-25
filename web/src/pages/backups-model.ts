import { dayIndexOf, type BackupAttempt } from "@popcan/ui"
import type { BackupContent, BackupItem, BackupKeyCheck, BackupRestore, BackupStatus } from "../api/api.gen"

export function attemptsOf(items: readonly BackupItem[]): BackupAttempt[] {
  const byDay = new Map<number, BackupAttempt>()
  for (const b of items) {
    if (b.status === "running") continue
    const day = dayIndexOf(b.created * 1000, -new Date(b.created * 1000).getTimezoneOffset())
    const prev = byDay.get(day)
    if (b.status === "done") byDay.set(day, { day, status: "ok" })
    else if (!prev) byDay.set(day, { day, status: "failed" })
  }
  return [...byDay.values()].toSorted((a, b) => a.day - b.day)
}

const FAILURES = {
  "no-space": "noSpace",
  "too-large": "tooLarge",
  key: "key",
  interrupted: "interrupted",
  damaged: "damaged",
  newer: "newer",
} as const

export function failureOf(b: Pick<BackupItem, "error">) {
  const { error } = b
  return error !== undefined && Object.hasOwn(FAILURES, error) ? FAILURES[error as keyof typeof FAILURES] : "failed"
}

/** Only a finished backup has something to bring back; the others are told apart so that none offers it. The newest first. */
export function splitDone(items: readonly BackupItem[]): { done: BackupItem[]; broken: BackupItem[] } {
  const sorted = items.toSorted((a, b) => b.created - a.created)
  return {
    done: sorted.filter((b) => b.status === "done"),
    broken: sorted.filter((b) => b.status === "failed"),
  }
}

export function shortKey(id: string): string {
  return id.slice(0, 8)
}

export function keyFile(id: string): string {
  return `popcan-backup-key-${shortKey(id)}.txt`
}

export function checkedKey(c: BackupKeyCheck): "incomplete" | "current" | "older" | "none" {
  if (!c.valid) return "incomplete"
  if (c.current) return "current"
  return c.backups > 0 ? "older" : "none"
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

/** The newest finished backup of the server whose skills asked for something. */
export function newestContents(items: readonly BackupItem[]): BackupItem | undefined {
  const newest = splitDone(items.filter((b) => !b.phoneOnly)).done[0]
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

/** The key in use, when the owner has not said yet that this very key is saved. */
export function keyToSave(b: Pick<BackupStatus, "keys"> | undefined, savedKey: string | undefined): string | undefined {
  const key = b?.keys.find((k) => k.current)
  return key?.onServer && savedKey !== undefined && savedKey !== key.id ? key.id : undefined
}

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
  foreign: boolean
  /** When Popcan had started as the restore was asked for. */
  started: number
  ready?: boolean
  seen?: boolean
}

/** Follows a restore asked for in this browser: it counts once it waited for the restart, and no more when it was given up. */
export function followed(
  r: Restored | undefined,
  pending: string | undefined,
  started: number | undefined,
  /** Whether the start was read after what is pending: the two answers of a restart come one by one. */
  later: boolean,
) {
  if (!r || r.seen || started === undefined) return r
  if (pending === r.id) return r.ready ? r : { ...r, ready: true }
  return r.ready && later && !pending && started === r.started ? undefined : r
}

export type HeroKind =
  | "copyFirst"
  | "preparing"
  | "ready"
  | "restored"
  | "running"
  | "restoreFailed"
  | "stopped"
  | "failed"
  | "once"
  | "foreign"
  | "empty"
  | "unsaved"
  | "newKey"
  | "off"
  | "noPhone"
  | "ok"

export interface HeroInput {
  st: BackupStatus
  /** Backups of the server alone. */
  items: readonly BackupItem[]
  restored?: Restored
  started?: number
  /** When the failed restore the owner has read about ended. */
  read: number
}

export const badRestore = (last: BackupRestore | undefined, read: number): BackupRestore | undefined =>
  last?.error && !last.phoneOnly && (last.finished ?? 0) > read ? last : undefined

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
export function heroOf({ st, items, restored, started, read }: HeroInput): HeroKind {
  if (st.restoring && !st.restoring.phoneOnly) return st.restoring.step === "copy" ? "copyFirst" : "preparing"
  if (st.pendingRestore) return "ready"
  if (restored?.ready && !restored.seen && started !== undefined && started !== restored.started) return "restored"
  if (items.some((b) => b.status === "running")) return "running"
  if (badRestore(st.lastRestore, read)) return "restoreFailed"
  if (st.keyBroken) return "stopped"
  const { done } = splitDone(items)
  const last = items.toSorted((a, b) => b.created - a.created)[0]
  if (last?.status === "failed" && last.error !== "damaged" && last.error !== "newer") return "failed"
  if (done.length === 0) return "empty"
  const known = new Set(st.keys.map((k) => k.id))
  const key = st.keys.find((k) => k.current)
  if (done.every((b) => !b.keyHere && !(b.keyId && known.has(b.keyId))))
    return restored?.foreign && restored.seen ? "once" : "foreign"
  if (key?.onServer && !key.saved) return "unsaved"
  if (key && done.every((b) => b.keyId !== key.id)) return "newKey"
  if (!st.scheduleValid) return "off"
  if (weeklyMiss(st) === "noRoom") return "noPhone"
  return "ok"
}
