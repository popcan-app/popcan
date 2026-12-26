import type { BackupPlace } from "../../api/api.gen"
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

const SUGGESTED = "popcan.suggested"

/** The suggested places the owner has looked at, so that Home reminds of them once. */
export function readSuggested(): readonly string[] {
  try {
    return (localStorage.getItem(SUGGESTED) ?? "").split(" ").filter(Boolean)
  } catch {
    return []
  }
}

export function writeSuggested(places: readonly Pick<BackupPlace, "id">[]): void {
  try {
    localStorage.setItem(SUGGESTED, places.map((p) => p.id).join(" "))
  } catch {
    return
  }
}
