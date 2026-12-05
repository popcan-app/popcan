import type { SpendTone } from "@popcan/ui"
import type { UsageDay, UsageRow } from "../api/api.gen"

const tones: readonly SpendTone[] = ["primary", "agent", "ok", "warn", "brand", "danger"]

export function tokens(v: number): string {
  if (v >= 1_000_000) return `${(v / 1_000_000).toFixed(1)}M`
  if (v >= 1000) return `${(v / 1000).toFixed(v >= 10_000 ? 0 : 1)}K`
  return String(Math.max(0, Math.round(v)))
}

export function hitRate(input: number, cached: number): number {
  const all = input + cached
  return all > 0 ? (cached / all) * 100 : 0
}

export interface ModelTotal {
  id: string
  provider: string
  model: string
  requests: number
  input: number
  output: number
  cached: number
  tone: SpendTone
}

export function modelTotals(rows: readonly UsageRow[]): ModelTotal[] {
  const out = rows
    .filter((r) => r.kind === "model")
    .map((r) => ({
      id: `${r.subject}/${r.model ?? ""}`,
      provider: r.subject,
      model: r.model ?? "",
      requests: r.requests,
      input: r.input,
      output: r.output,
      cached: r.cached,
      tone: "muted" as SpendTone,
    }))
    .toSorted((a, b) => b.input + b.output - (a.input + a.output) || a.id.localeCompare(b.id))
  for (const [i, m] of out.entries()) m.tone = tones[i % tones.length] ?? "muted"
  return out
}

export function dailySeries(daily: readonly UsageDay[], models: readonly ModelTotal[], days: string[]): number[][] {
  const index = new Map(models.map((m, i) => [m.model, i]))
  const byDay = new Map(days.map((d) => [d, models.map(() => 0)]))
  for (const d of daily) {
    const slot = byDay.get(d.day)
    const i = index.get(d.model)
    if (slot && i !== undefined) slot[i] = (slot[i] ?? 0) + d.input + d.output
  }
  return days.map((d) => byDay.get(d) ?? [])
}

export function dayRange(from: string, today: string): string[] {
  const out: string[] = []
  const end = Date.parse(`${today}T00:00:00Z`)
  for (let at = Date.parse(`${from}T00:00:00Z`); at <= end && out.length < 400; at += 86_400_000) {
    out.push(new Date(at).toISOString().slice(0, 10))
  }
  return out
}
