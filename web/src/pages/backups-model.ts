import { dayIndexOf, type BackupAttempt, type BackupKind, type BackupRestoreState } from "@popcan/ui"
import type { BackupItem, BackupRestoreState as ApiRestoreState } from "../api/api.gen"

export const SERVER = "server"

export interface BackupRow {
  key: string
  name: string
  items: BackupItem[]
}

export function holds(b: BackupItem, key: string): boolean {
  if (key === SERVER) return !b.device
  return b.device === key || b.devices.some((d) => d.device === key)
}

export function rowsOf(items: readonly BackupItem[], serverName: string, max = 50): BackupRow[] {
  const names = new Map<string, string>()
  for (const b of items) {
    if (b.device && !names.has(b.device)) names.set(b.device, b.device)
    for (const d of b.devices) {
      if (d.name) names.set(d.device, d.name)
      else if (!names.has(d.device)) names.set(d.device, d.device)
    }
  }
  const devices = [...names.entries()]
    .toSorted((a, b) => a[1].localeCompare(b[1]) || a[0].localeCompare(b[0]))
    .slice(0, max)
    .map(([key, name]) => ({ key, name, items: items.filter((b) => holds(b, key)) }))
  return [{ key: SERVER, name: serverName, items: items.filter((b) => holds(b, SERVER)) }, ...devices]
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
  const mine = key === SERVER ? !r.device : r.device === key
  return mine ? { id: r.id, progress: r.progress ?? null } : null
}
