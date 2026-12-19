import type { OutputLine } from "@popcan/ui"
import type { DeviceLocation, DeviceLogEntry, DevicePrefs, Snapshot } from "../api/api.gen"

export type Driver = { driver: "you" | "agent"; agent?: string }

/** Who uses a display; the owner holds it when nobody else does. */
export function driverOf(s: Snapshot | undefined, display = 0): Driver {
  if (!s || (display === 0 && s.ownerPinned)) return { driver: "you" }
  const lease = s.leases.find(
    (l) => l.display === display && !l.revoked && !l.lost && !l.paused && l.holder.kind !== "owner",
  )
  return lease ? { driver: "agent", agent: lease.holder.name } : { driver: "you" }
}

/** The owner took the display from somebody who still waits for it. */
export function canGiveBack(s: Snapshot | undefined, display = 0): boolean {
  if (!s) return false
  return (display === 0 && s.ownerPinned) || s.leases.some((l) => l.display === display && l.paused && !l.revoked)
}

const PLACE = /^\s*(-?\d{1,3}(?:\.\d{1,12})?)\s*[,;\s]\s*(-?\d{1,3}(?:\.\d{1,12})?)\s*$/

export function readPlace(text: string): DeviceLocation | undefined {
  const m = PLACE.exec(text)
  const latitude = Number(m?.[1])
  const longitude = Number(m?.[2])
  return m && Math.abs(latitude) <= 90 && Math.abs(longitude) <= 180 ? { latitude, longitude } : undefined
}

export function streamFps(mode: DevicePrefs["mode"] | undefined): number {
  return mode === "eco" ? 3 : 8
}

export const VIEWER_FPS = [15, 24, 30] as const
export const AGENT_FPS = [5, 10, 15] as const

export function fpsChoices(list: readonly number[], current: string): number[] {
  const n = Number(current)
  const all = Number.isInteger(n) && n > 0 && !list.includes(n) ? [...list, n] : [...list]
  return all.toSorted((a, b) => a - b)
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

export const LOG_LEVELS = ["V", "D", "I", "W", "E", "F"] as const
export type LogLevel = (typeof LOG_LEVELS)[number]

export function isLogLevel(v: string): v is LogLevel {
  return LOG_LEVELS.some((l) => l === v)
}

export function logPackage(raw: string): string | undefined | null {
  const v = raw.trim()
  if (v === "") return undefined
  if (v.length > 255) return null
  const parts = v.split(".")
  if (parts.length < 2) return null
  const ok = parts.every((p, i) => (i === 0 ? /^[A-Za-z][A-Za-z0-9_]*$/ : /^[A-Za-z0-9_]+$/).test(p))
  return ok ? v : null
}

function unsafe(c: number): boolean {
  return (
    (c < 0x20 && c !== 0x09 && c !== 0x0a) ||
    c === 0x7f ||
    c === 0x200e ||
    c === 0x200f ||
    (c >= 0x202a && c <= 0x202e) ||
    (c >= 0x2066 && c <= 0x2069)
  )
}

export function displayText(s: string): string {
  let out = ""
  for (const ch of s) if (!unsafe(ch.codePointAt(0) ?? 0)) out += ch
  return out
}

export function logLines(entries: readonly DeviceLogEntry[], time: (ms: number) => string): OutputLine[] {
  return entries.map((e, i) => ({
    id: `${i}:${e.time}:${e.pid}:${e.tid}`,
    time: time(e.time),
    level: e.level === "W" ? "warn" : e.level === "E" || e.level === "F" ? "error" : "info",
    text: `${e.level} ${displayText(e.tag)}: ${displayText(e.message)}`,
  }))
}

export function browserURL(raw: string): string | null {
  const v = raw.trim()
  if (v === "" || v.length > 2048) return null
  for (const ch of v) {
    const c = ch.codePointAt(0) ?? 0
    if (c <= 0x20 || c >= 0x7f || ch === "\\") return null
  }
  let u: URL
  try {
    u = new URL(v)
  } catch {
    return null
  }
  if ((u.protocol !== "http:" && u.protocol !== "https:") || u.hostname === "" || u.username || u.password) return null
  return v.toLowerCase().startsWith(`${u.protocol}//`) ? v : null
}
