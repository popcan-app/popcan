import type { Restored } from "../backups-model"

const KEY = "popcan.restored"

export function readRestored(): Restored | undefined {
  try {
    const kept: unknown = JSON.parse(localStorage.getItem(KEY) ?? "null")
    return typeof kept === "object" && kept !== null && "id" in kept && "started" in kept && "created" in kept
      ? (kept as Restored)
      : undefined
  } catch {
    return undefined
  }
}

export function writeRestored(r: Restored | undefined): void {
  try {
    if (r) localStorage.setItem(KEY, JSON.stringify(r))
    else localStorage.removeItem(KEY)
  } catch {
    return
  }
}

const READ = "popcan.restored.read"

/** When the failed restore the owner has read about ended. */
export function readFailed(): number {
  try {
    return Number(localStorage.getItem(READ)) || 0
  } catch {
    return 0
  }
}

export function writeFailed(at: number): void {
  try {
    localStorage.setItem(READ, String(at))
  } catch {
    return
  }
}
