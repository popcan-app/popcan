import type { BackupItem, BackupStatus, PhoneWork } from "../../api/api.gen"
import { weeklyMiss } from "../backups-model"

export type CopiesState =
  | "copying"
  | "bringing"
  | "back"
  | "restoreFailed"
  | "noRoom"
  | "failed"
  | "skipped"
  | "slow"
  | "empty"
  | "ok"

/** What the page of the phone's copies speaks about first. A restore that ended by since is old news. */
export function copiesState({
  st,
  items,
  work,
  since,
}: {
  st: BackupStatus
  items: readonly BackupItem[]
  work?: PhoneWork["kind"]
  since: number
}): CopiesState {
  if (work === "restore" || st.restoring) return "bringing"
  if (work === "copy" || items.some((b) => b.status === "running")) return "copying"
  const back = st.lastRestore
  if (back?.half) return "restoreFailed"
  if (back && (back.finished ?? 0) > since) return back.error ? "restoreFailed" : "back"
  const last = items.toSorted((a, b) => b.created - a.created)[0]
  if (last?.status === "failed") return last.error === "no-space" ? "noRoom" : "failed"
  const miss = weeklyMiss(st)
  if (miss) return miss
  if (!st.phoneCopy) return "empty"
  return st.weekly?.code === "slow-start" && last?.trigger === "weekly" ? "slow" : "ok"
}
