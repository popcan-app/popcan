import { dayIndexOf, type BackupAttempt, type BackupKind, type BackupRestoreState } from "@popcan/ui"
import type { BackupItem, BackupRestoreState as ApiRestoreState } from "../api/api.gen"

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
  return b.trigger === "schedule" ? "scheduled" : "manual"
}

export type LabelText = { key: "image" } | { key: "app"; app: string } | { key: "full" } | { key: "server" }

export function labelOf(b: BackupItem, row: string): LabelText {
  if (b.label === "image") return { key: "image" }
  if (b.label?.startsWith("app:")) return { key: "app", app: b.label.slice(4) }
  return row === SERVER ? { key: "server" } : { key: "full" }
}

export function restoringFor(r: ApiRestoreState | undefined, key: string): BackupRestoreState | null {
  if (!r) return null
  const mine = key === SERVER ? !r.phoneOnly : Boolean(r.phoneOnly)
  return mine ? { id: r.id, progress: r.progress ?? null } : null
}
