import { ApiError } from "../../api/request"
import { type MessageKey, t } from "../../i18n"

const known: Record<string, MessageKey> = {
  stale: "internetp.error.stale",
  "duplicate-key": "internetp.error.duplicateKey",
  "exit-unavailable": "internetp.error.exitUnavailable",
  "no such connection": "internetp.error.noExit",
  "routing: invalid WireGuard config": "internetp.error.config",
  "routing: invalid DNS settings": "internetp.error.dns",
  "network: invalid name": "internetp.error.name",
  "network: invalid exit": "internetp.error.noExit",
  "network: limit reached": "internetp.error.limit",
  "invalid rules": "internetp.error.rules",
  "internal error": "internetp.error.generic",
  "speed-busy": "internetp.error.generic",
  "speed-target": "internetp.error.generic",
  "speed-resolve": "internetp.error.generic",
  "speed-failed": "internetp.error.generic",
}

export function isStale(e: unknown): boolean {
  return e instanceof ApiError && e.status === 409 && e.message === "stale"
}

export function errText(e: unknown): string {
  if (e instanceof ApiError) {
    const key = Object.hasOwn(known, e.message) ? known[e.message] : undefined
    if (key) return t(key)
  }
  if (e instanceof TypeError || e instanceof DOMException) return t("internetp.error.generic")
  return e instanceof Error && e.message ? e.message : t("internetp.error.generic")
}

export interface RuleProblems {
  conditions: number[]
  text: string
}

const location = /^body\.rules\[(\d{1,4})\](?:\.conditions\[(\d{1,4})\])?/

export function ruleProblems(e: unknown, index: number): RuleProblems {
  const conditions = new Set<number>()
  let other: number | undefined
  for (const f of e instanceof ApiError ? e.errors : []) {
    const m = location.exec(f.location)
    if (!m) continue
    if (Number(m[1]) !== index) other ??= Number(m[1])
    else if (m[2] !== undefined) conditions.add(Number(m[2]))
  }
  const text =
    conditions.size > 0
      ? t("internetp.rule.refused")
      : other !== undefined
        ? t("internetp.rule.otherRefused", { number: other + 1 })
        : errText(e)
  return { conditions: [...conditions].toSorted((a, b) => a - b), text }
}
