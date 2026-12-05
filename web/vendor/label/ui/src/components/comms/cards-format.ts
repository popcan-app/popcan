export function formatCountdown(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds <= 0) return "0:00"
  const whole = Math.ceil(seconds)
  const hours = Math.floor(whole / 3600)
  const minutes = Math.floor((whole % 3600) / 60)
  const rest = String(whole % 60).padStart(2, "0")
  return hours > 0 ? `${hours}:${String(minutes).padStart(2, "0")}:${rest}` : `${minutes}:${rest}`
}

export function clampStep(step: number, count: number): number {
  if (count <= 0 || !Number.isFinite(step)) return -1
  return Math.min(count - 1, Math.max(0, Math.floor(step)))
}

export type AliasDraftError = "empty" | "invalid" | "duplicate" | "limit"

export function checkAliasDraft(
  draft: string,
  existing: readonly string[],
  limit: number,
  isValid: (value: string) => boolean,
): { ok: true; value: string } | { ok: false; code: AliasDraftError } {
  const value = draft.trim().toLowerCase()
  if (existing.length >= limit) return { ok: false, code: "limit" }
  if (value === "") return { ok: false, code: "empty" }
  if (!isValid(value)) return { ok: false, code: "invalid" }
  if (existing.some((item) => item.toLowerCase() === value)) return { ok: false, code: "duplicate" }
  return { ok: true, value }
}
