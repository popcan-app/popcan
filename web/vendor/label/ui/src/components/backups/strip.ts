export type BackupAttemptStatus = "ok" | "failed" | "running"
export type BackupDayState = BackupAttemptStatus | "missing"

export interface BackupAttempt {
  day: number
  status: BackupAttemptStatus
  weekly?: boolean
}

export interface BackupDayCell {
  day: number
  daysAgo: number
  state: BackupDayState
  ok: number
  failed: number
  running: number
  weekly: boolean
}

export const maxStripDays = 90
const dayMs = 86_400_000

export function dayIndexOf(epochMs: number, offsetMinutes = 0): number {
  if (!Number.isFinite(epochMs)) return Number.NaN
  const offset = Number.isFinite(offsetMinutes) ? offsetMinutes : 0
  return Math.floor((epochMs + offset * 60_000) / dayMs)
}

export function clampDays(days: number): number {
  if (!Number.isFinite(days)) return 30
  return Math.min(maxStripDays, Math.max(1, Math.floor(days)))
}

function stateOf(cell: Pick<BackupDayCell, "ok" | "failed" | "running">): BackupDayState {
  if (cell.running > 0) return "running"
  if (cell.ok > 0) return "ok"
  if (cell.failed > 0) return "failed"
  return "missing"
}

export function backupDays(attempts: readonly BackupAttempt[], today: number, days = 30): BackupDayCell[] {
  const count = clampDays(days)
  if (!Number.isFinite(today)) return []
  const last = Math.floor(today)
  const first = last - count + 1
  const tallies = Array.from({ length: count }, (_, index) => ({ ok: 0, failed: 0, running: 0, weekly: false, index }))
  for (const attempt of attempts) {
    if (!Number.isFinite(attempt.day)) continue
    const day = Math.floor(attempt.day)
    if (day < first || day > last) continue
    const tally = tallies[day - first]
    if (!tally) continue
    if (attempt.status === "ok") {
      tally.ok += 1
      if (attempt.weekly === true) tally.weekly = true
    } else if (attempt.status === "failed") tally.failed += 1
    else if (attempt.status === "running") tally.running += 1
  }
  return tallies.map(({ ok, failed, running, weekly, index }) => ({
    day: first + index,
    daysAgo: count - 1 - index,
    state: stateOf({ ok, failed, running }),
    ok,
    failed,
    running,
    weekly,
  }))
}

export function stripSummary(cells: readonly BackupDayCell[]): Record<BackupDayState, number> {
  const summary = { ok: 0, failed: 0, running: 0, missing: 0 }
  for (const cell of cells) summary[cell.state] += 1
  return summary
}
