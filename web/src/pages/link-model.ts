import type { AsyncStatus } from "@popcan/ui"
import type { LinkStatus } from "../api/api.gen"

const ASSET = /^\/api\/v1\/link\/assets\/[0-9a-f]{64}$/

export function assetSrc(path: string | undefined): string | undefined {
  return path && ASSET.test(path) ? path : undefined
}

export function viewStatus(opts: { error: unknown; hasData: boolean; empty: boolean }): AsyncStatus {
  if (!opts.hasData) return opts.error ? "error" : "loading"
  return opts.empty ? "empty" : "ready"
}

export type Why = "unpinned" | "no-service" | "portal" | "waiting"

export function emptyReason(status: LinkStatus | undefined): Why {
  if (status && !status.pinned) return "unpinned"
  if (status?.lastError === "no-service") return "no-service"
  if (status?.lastError) return "portal"
  return "waiting"
}

const STEPS: readonly [Intl.RelativeTimeFormatUnit, number][] = [
  ["second", 60],
  ["minute", 60],
  ["hour", 24],
  ["day", 30],
  ["month", 12],
  ["year", Number.POSITIVE_INFINITY],
]

export function ago(unixSeconds: number, nowMs: number, locale: string): string {
  let v = Math.max(0, Math.round(nowMs / 1000 - unixSeconds))
  const fmt = new Intl.RelativeTimeFormat(locale, { numeric: "auto", style: "narrow" })
  for (const [unit, size] of STEPS) {
    if (v < size) return fmt.format(-v, unit)
    v = Math.floor(v / size)
  }
  return fmt.format(-v, "year")
}

export function money(minor: number, currency: string, locale: string): string {
  try {
    return new Intl.NumberFormat(locale, { style: "currency", currency }).format(minor / 100)
  } catch {
    return `${(minor / 100).toFixed(2)} ${currency}`
  }
}

export function humanize(slug: string): string {
  const s = slug.replace(/[-_]+/g, " ").trim()
  return s ? s.charAt(0).toUpperCase() + s.slice(1) : slug
}
