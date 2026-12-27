import type { BackupItem, BackupStatus, Device, PhoneWork } from "../../api/api.gen"
import { weeklyMiss } from "../backups-model"
import { comesBack } from "../machines/model"

export type CopiesState =
  | "waiting"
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
  if (st.waiting) return "waiting"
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

const CUT_SECONDS = 60

/** Whether a restore ended only because the line to the phone's server broke. The phone keeps its order and goes on with it. */
export function cutOff(st: Pick<BackupStatus, "lastRestore">, away: Device["away"]): boolean {
  const { error, finished = 0 } = st.lastRestore ?? {}
  return away !== undefined && comesBack(away) && error === "failed" && finished >= away.since - CUT_SECONDS
}
