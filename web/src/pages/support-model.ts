import type { LinkSupportRegion } from "../api/api.gen"

export type Frequency = "month" | "once"

export function regionFor(regions: readonly LinkSupportRegion[]): LinkSupportRegion | undefined {
  return regions.find((r) => r.region === "*") ?? regions[0]
}

export function firstAmount(amounts: readonly number[]): number {
  return amounts[1] ?? amounts[0] ?? 500
}
