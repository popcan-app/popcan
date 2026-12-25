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

const READ = { own: "popcan.restored.own", phone: "popcan.restored.read" } as const

/** When the failed restore the owner has read about ended. */
export function readFailed(of: keyof typeof READ): number {
  try {
    return Number(localStorage.getItem(READ[of])) || 0
  } catch {
    return 0
  }
}

export function writeFailed(of: keyof typeof READ, at: number): void {
  try {
    localStorage.setItem(READ[of], String(at))
  } catch {
    return
  }
}
