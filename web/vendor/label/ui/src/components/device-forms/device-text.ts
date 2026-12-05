export type DeviceMode = "eco" | "always-on" | "on-demand"

export type DeviceControl = "you" | "agent"

export interface DeviceRetry {
  attempts: number
  reason: string
  nextAttemptAt: number
}

export const defaultIdleChoices: readonly number[] = [0, 300, 900, 1800, 3600]

const maxIdleOptions = 12

export function idleLabel(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds <= 0) return "Never"
  const minutes = Math.max(1, Math.round(seconds / 60))
  if (minutes % 60 === 0) return minutes === 60 ? "1 hour" : `${minutes / 60} hours`
  return `${minutes} min`
}

export function idleOptions(current: number | undefined, choices: readonly number[] = defaultIdleChoices): number[] {
  const clean = choices
    .filter((value) => Number.isFinite(value) && value >= 0)
    .slice(0, maxIdleOptions - 1)
    .map((value) => Math.floor(value))
  if (current !== undefined && Number.isFinite(current) && current >= 0) clean.push(Math.floor(current))
  return [...new Set(clean)].toSorted((a, b) => a - b)
}

export function formatUtcTime(ms: number): string {
  if (!Number.isFinite(ms)) return "--:--"
  const day = 86_400_000
  const ofDay = ((Math.floor(ms) % day) + day) % day
  const hours = Math.floor(ofDay / 3_600_000)
  const minutes = Math.floor((ofDay % 3_600_000) / 60_000)
  return `${String(hours).padStart(2, "0")}:${String(minutes).padStart(2, "0")}`
}

const maxReason = 200

export function clampText(text: string, max = maxReason): string {
  const chars = Array.from(text.slice(0, max * 2 + 2))
  return chars.length > max ? `${chars.slice(0, max).join("")}…` : chars.join("")
}

export function retryNote(retry: DeviceRetry): string {
  const attempts = Number.isFinite(retry.attempts) ? Math.max(0, Math.floor(retry.attempts)) : 0
  const tries = attempts === 1 ? "1 try" : `${attempts} tries`
  const reason = clampText(retry.reason.trim())
  const lead = reason ? `Didn't come back after ${tries}: ${reason}.` : `Didn't come back after ${tries}.`
  return `${lead} Next try at ${formatUtcTime(retry.nextAttemptAt)} UTC`
}
