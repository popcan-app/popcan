import { formatMoney, type SpendTone } from "@popcan/ui"
import type { Price, UsageDay, UsageRow } from "../api/api.gen"

const tones: readonly SpendTone[] = ["primary", "agent", "ok", "warn", "brand", "danger"]

export type Metric = "cost" | "tokens"
export type PriceState = "priced" | "free" | "unpriced" | "plan"

export function tokens(v: number): string {
  if (v >= 1_000_000) return `${(v / 1_000_000).toFixed(1)}M`
  if (v >= 1000) return `${(v / 1000).toFixed(v >= 10_000 ? 0 : 1)}K`
  return String(Math.max(0, Math.round(v)))
}

export function money(micro: number): string {
  return formatMoney(micro / 1_000_000)
}

export function hitRate(input: number, cached: number): number {
  const all = input + cached
  return all > 0 ? (cached / all) * 100 : 0
}

export interface ModelTotal {
  id: string
  provider: string
  model: string
  name: string
  requests: number
  input: number
  output: number
  cached: number
  written: number
  cost: number
  saved: number
  worth: number
  price: PriceState
  tone: SpendTone
}

export function priceState(prices: readonly Price[], model: string): PriceState {
  const p = prices.find((x) => x.model === model)
  if (!p) return "unpriced"
  return p.input + p.output + p.cacheRead + p.cacheWrite5m + p.cacheWrite1h === 0 ? "free" : "priced"
}

export function modelTotals(rows: readonly UsageRow[], prices: readonly Price[] = []): ModelTotal[] {
  const out = rows
    .filter((r) => r.kind === "model")
    .map((r): ModelTotal => {
      const model = r.model ?? ""
      return {
        id: `${r.subject}/${model}`,
        provider: r.subject,
        model,
        name: prices.find((p) => p.model === model)?.name || model,
        requests: r.requests,
        input: r.input,
        output: r.output,
        cached: r.cached,
        written: r.written,
        cost: r.cost,
        saved: r.saved,
        worth: r.worth ?? 0,
        price: r.plan > 0 ? "plan" : priceState(prices, model),
        tone: "muted",
      }
    })
    .toSorted((a, b) => b.cost - a.cost || b.input + b.output - (a.input + a.output) || a.id.localeCompare(b.id))
  for (const [i, m] of out.entries()) m.tone = m.price === "free" ? "muted" : (tones[i % tones.length] ?? "muted")
  return out
}

export function metricOf(models: readonly ModelTotal[]): Metric {
  return models.some((m) => m.cost > 0) ? "cost" : "tokens"
}

export function valueOf(m: { input: number; output: number; cost: number }, metric: Metric): number {
  return metric === "cost" ? m.cost : m.input + m.output
}

export function dailySeries(
  daily: readonly UsageDay[],
  models: readonly ModelTotal[],
  days: string[],
  metric: Metric = "tokens",
): number[][] {
  const index = new Map(models.flatMap((m, i) => (m.price === "plan" ? [] : [[m.model, i] as const])))
  const plans = new Map(models.flatMap((m, i) => (m.price === "plan" ? [[m.model, i] as const] : [])))
  const byDay = new Map(days.map((d) => [d, models.map(() => 0)]))
  for (const d of daily) {
    const slot = byDay.get(d.day)
    if (!slot) continue
    const add = (i: number | undefined, v: number) => {
      if (i !== undefined) slot[i] = (slot[i] ?? 0) + v
    }
    const plan = metric === "tokens" ? d.plan : 0
    add(plans.get(d.model), plan)
    add(index.get(d.model), Math.max(0, valueOf(d, metric) - plan))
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

export function perRun(cost: number, runs: number): number | undefined {
  return cost > 0 && runs > 0 ? cost / runs : undefined
}

export function cachedPerRequest(models: readonly ModelTotal[]): number {
  const requests = models.reduce((n, m) => n + m.requests, 0)
  const cached = models.reduce((n, m) => n + m.cached + m.written, 0)
  return requests > 0 ? Math.round(cached / requests) : 0
}

export function cacheWarning(setting: string, hit: number, input: number, cached: number): number | undefined {
  const threshold = Number(setting)
  if (!Number.isFinite(threshold) || threshold <= 0 || input + cached === 0) return undefined
  return hit < threshold ? threshold : undefined
}

export function budgetPercent(spent: number, budget: number): number {
  return budget > 0 ? Math.min(100, Math.round((Math.max(0, spent) / budget) * 100)) : 0
}
