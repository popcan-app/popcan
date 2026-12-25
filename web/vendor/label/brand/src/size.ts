export const BRAND_MAX_SIZE = 1024

export function brandSize(value: unknown, fallback: number): number {
  if (typeof value !== "number" || !Number.isFinite(value) || value <= 0) return fallback
  return Math.min(BRAND_MAX_SIZE, Math.max(1, Math.round(value)))
}
