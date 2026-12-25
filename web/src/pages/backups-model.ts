import { dayIndexOf, type BackupAttempt, type BackupKind, type BackupRestoreState } from "@popcan/ui"
import type {
  BackupContent,
  BackupItem,
  BackupKeyCheck,
  BackupRestoreState as ApiRestoreState,
  BackupStatus,
} from "../api/api.gen"

export const SERVER = "server"
export const PHONE = "phone"

export interface BackupRow {
  key: string
  name: string
  items: BackupItem[]
}

export function holds(b: BackupItem, key: string): boolean {
  if (key === SERVER) return !b.phoneOnly
  return Boolean(b.phoneOnly) || b.devices.length > 0
}

export function rowsOf(items: readonly BackupItem[], serverName: string, phoneName = "Phone"): BackupRow[] {
  const rows: BackupRow[] = [{ key: SERVER, name: serverName, items: items.filter((b) => holds(b, SERVER)) }]
  const phoneItems = items.filter((b) => holds(b, PHONE))
  if (phoneItems.length > 0) {
    const snapName = phoneItems.flatMap((b) => b.devices).find((d) => d.name)?.name
    rows.push({ key: PHONE, name: snapName || phoneName, items: phoneItems })
  }
  return rows
}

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

export function kindOf(b: BackupItem): BackupKind {
  if (b.trigger === "before-update") return "before-update"
  return b.trigger === "schedule" || b.trigger === "weekly" ? "scheduled" : "manual"
}

export function failureOf(b: BackupItem): "failed" | "damaged" | "newer" | "key" {
  return b.error === "damaged" || b.error === "newer" || b.error === "key" ? b.error : "failed"
}

/** Only a finished backup has something to bring back; the others are told apart so that none offers it. */
export function splitDone(items: readonly BackupItem[]): { done: BackupItem[]; broken: BackupItem[] } {
  return {
    done: items.filter((b) => b.status === "done"),
    broken: items.filter((b) => b.status === "failed"),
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

export type LabelText =
  | { key: "image" }
  | { key: "app"; app: string }
  | { key: "full" }
  | { key: "weekly" }
  | { key: "phone" }
  | { key: "server" }

export function labelOf(b: BackupItem, row: string): LabelText {
  if (b.label === "image") return { key: "image" }
  if (b.label?.startsWith("app:")) return { key: "app", app: b.label.slice(4) }
  if (row === SERVER) return { key: "server" }
  if (b.trigger === "weekly") return { key: "weekly" }
  return { key: b.phoneOnly ? "phone" : "full" }
}

export function sizeOf(b: BackupItem, row: string): number {
  if (row === SERVER) return b.size
  const size = b.devices.reduce((n, d) => n + (d.size ?? 0), 0)
  return size > 0 ? size : Number.NaN
}

export function newestServer(items: readonly BackupItem[]): BackupItem | undefined {
  return items.filter((b) => b.status === "done" && !b.phoneOnly).toSorted((a, b) => b.created - a.created)[0]
}

export function restoringFor(r: ApiRestoreState | undefined, key: string): BackupRestoreState | null {
  if (!r) return null
  const mine = key === SERVER ? !r.phoneOnly : Boolean(r.phoneOnly)
  return mine ? { id: r.id, progress: r.progress ?? null } : null
}

export function newestContents(items: readonly BackupItem[]): BackupItem | undefined {
  const newest = newestServer(items)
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
