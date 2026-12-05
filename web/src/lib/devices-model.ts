import type { DevicePrefs, Snapshot } from "../api/api.gen"

export type Driver = { driver: "you" | "agent"; agent?: string }

export function driverOf(s: Snapshot | undefined): Driver {
  if (!s || s.ownerPinned) return { driver: "you" }
  const lease = s.leases.find((l) => l.display === 0 && !l.revoked && !l.lost && l.holder.kind !== "owner")
  return lease ? { driver: "agent", agent: lease.holder.name } : { driver: "you" }
}

export function streamFps(mode: DevicePrefs["mode"] | undefined): number {
  return mode === "eco" ? 3 : 8
}

export function forwardsKeys(keyboard: DevicePrefs["keyboardMode"] | undefined): boolean {
  return keyboard === "passthrough"
}

export function storagePercent(used: number, total: number | undefined): number | undefined {
  if (!total || total <= 0 || !Number.isFinite(used) || used < 0) return undefined
  return Math.min(100, Math.round((used / total) * 100))
}

export const CAMERA_TYPES = ["image/jpeg", "image/png", "image/webp"] as const
export const MAX_CAMERA_FILE = 8 << 20

export function cameraFileProblem(f: { size: number; type: string }): "type" | "size" | undefined {
  if (!CAMERA_TYPES.some((t) => t === f.type)) return "type"
  if (f.size <= 0 || f.size > MAX_CAMERA_FILE) return "size"
  return undefined
}
