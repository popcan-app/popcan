import type { DeviceAppPermissions, DeviceAppSize } from "../api/api.gen"

export type Level = "allow" | "use" | "ask" | "deny"
export type Group = DeviceAppPermissions["permissions"][number]["group"]
export type Battery = "unrestricted" | "optimized" | "restricted"

export const LEVELS: readonly Level[] = ["allow", "use", "ask", "deny"]
export const BATTERY: readonly Battery[] = ["unrestricted", "optimized", "restricted"]

/** Names a copy in a request; the main app is named without a user. */
export function copyOf(a: { user?: number }): { user?: number } {
  return a.user ? { user: a.user } : {}
}

/** Android keeps unrestricted battery use for the app as a whole, so only the main app can change to it. */
export function batteryChoices(user: number, current: string | undefined): Battery[] {
  return BATTERY.filter((b) => user === 0 || b !== "unrestricted" || b === current)
}

export function isLevel(v: string): v is Level {
  return LEVELS.some((l) => l === v)
}

export function isBattery(v: string): v is Battery {
  return BATTERY.some((b) => b === v)
}

export function allowedLevels(levels: readonly string[]): Level[] {
  return LEVELS.filter((l) => levels.includes(l))
}

export function sizeTotal(s: DeviceAppSize | undefined): number {
  if (!s) return 0
  return [s.app, s.data, s.cache].reduce((a, b) => a + (Number.isFinite(b) && b > 0 ? b : 0), 0)
}

export function toMiB(bytes: number): number {
  return Math.round((bytes / (1 << 20)) * 10) / 10
}

export const GROUPS: readonly Group[] = [
  "contacts",
  "phone",
  "sms",
  "calendar",
  "camera",
  "mic",
  "location",
  "files",
  "notifications",
  "nearby",
  "activity",
  "sensors",
]
export const SPECIALS = ["exactAlarm", "noHibernation", "battery"] as const

export function listOf(value: string, allowed: readonly string[]): string[] {
  const items = new Set(value.split(",").map((s) => s.trim()))
  return allowed.filter((a) => items.has(a))
}

export function toggled(value: string, item: string, on: boolean, allowed: readonly string[]): string {
  const items = new Set(listOf(value, allowed))
  return allowed.filter((a) => (a === item ? on : items.has(a))).join(",")
}
