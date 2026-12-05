import type { ReactNode } from "react"
import type { ExitTagTone } from "./exit-tag"

export interface RouteExit {
  id: string
  label: string
  tone?: ExitTagTone
  icon?: ReactNode
}

export type RoutingConditionKind = "app" | "device" | "domain" | "geo" | "net" | "time"

export interface RoutingCondition {
  id: string
  kind?: RoutingConditionKind
  label: string
  value: string
  icon?: ReactNode
}

export interface RoutingRule {
  id: string
  enabled: boolean
  conditions: readonly RoutingCondition[]
  exitId: string
  note?: string
  hits?: string
}

export function moveItem<T>(items: readonly T[], index: number, delta: number): T[] {
  const next = [...items]
  const target = index + delta
  if (!Number.isInteger(index) || !Number.isInteger(delta)) return next
  if (index < 0 || index >= next.length || target < 0 || target >= next.length) return next
  const [item] = next.splice(index, 1)
  if (item !== undefined) next.splice(target, 0, item)
  return next
}

export function findExit(exits: readonly RouteExit[], id: string): RouteExit {
  return exits.find((exit) => exit.id === id) ?? { id, label: id, tone: "neutral" }
}

export function replaceRule(rules: readonly RoutingRule[], changed: RoutingRule): RoutingRule[] {
  return rules.map((rule) => (rule.id === changed.id ? changed : rule))
}

export function blockedShare(total: number, blocked: number): number {
  if (!Number.isFinite(total) || !Number.isFinite(blocked) || total <= 0 || blocked <= 0) return 0
  return Math.round((Math.min(blocked, total) / total) * 1000) / 10
}

const shareFormat = new Intl.NumberFormat("en-US", { maximumFractionDigits: 1 })

export function formatShare(value: number): string {
  return Number.isFinite(value) ? shareFormat.format(value) : "0"
}
