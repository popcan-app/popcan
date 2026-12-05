import type { RunStep, Schedule, TaskStatus } from "@popcan/ui"
import type { Chat, SkillRun } from "../api/api.gen"

const num = (s: string, lo: number, hi: number): number | undefined => {
  if (!/^\d{1,2}$/.test(s)) return undefined
  const n = Number(s)
  return n >= lo && n <= hi ? n : undefined
}

export function fromCron(expr: string): Schedule {
  const f = expr.trim().split(/\s+/)
  const fallback: Schedule = { kind: "cron", expression: expr.trim() }
  if (f.length !== 5) return fallback
  const [m = "", h = "", dom = "", mon = "", dow = ""] = f
  if (dom !== "*" || mon !== "*") return fallback
  const every = (s: string) => (s.startsWith("*/") ? num(s.slice(2), 1, 59) : undefined)
  if (h === "*" && dow === "*") {
    const n = every(m)
    if (n !== undefined) return { kind: "interval", every: n, unit: "minutes" }
    if (m === "0") return { kind: "interval", every: 1, unit: "hours" }
    return fallback
  }
  if (m === "0" && dow === "*") {
    const n = every(h)
    if (n !== undefined && n <= 23) return { kind: "interval", every: n, unit: "hours" }
  }
  const minute = num(m, 0, 59)
  const hour = num(h, 0, 23)
  if (minute === undefined || hour === undefined) return fallback
  const at = hour * 60 + minute
  if (dow === "*") return { kind: "daily", at }
  const days = dow.split(",").map((d) => num(d, 0, 7))
  if (days.some((d) => d === undefined)) return fallback
  const clean = [...new Set(days.map((d) => (d === 7 ? 0 : (d ?? 0))))].toSorted((a, b) => a - b)
  return { kind: "weekly", days: clean, at }
}

const statuses = new Set<string>(["queued", "running", "waiting", "done", "failed", "cancelled", "skipped"])

export function taskStatus(s: string | undefined): TaskStatus | undefined {
  return s && statuses.has(s) ? (s as TaskStatus) : undefined
}

export interface RunView {
  id: string
  status: TaskStatus
  startedAt: number
  finishedAt?: number
  error?: string
  input?: number
  output?: number
  steps: RunStep[]
}

export function runOfSkill(r: SkillRun): RunView {
  const last = r.steps.length - 1
  const steps: RunStep[] = r.steps.map((s, i) => {
    let status: RunStep["status"] = "done"
    if (i === last && r.status === "running") status = "current"
    if (i === last && r.status === "failed") status = "failed"
    return { id: String(i), label: s.label, status, startedAt: s.at * 1000 }
  })
  return {
    id: r.id,
    status: r.status,
    startedAt: r.startedAt ?? r.queuedAt,
    finishedAt: r.finishedAt,
    error: r.error,
    steps,
  }
}

export function runOfChat(c: Chat): RunView {
  const status: TaskStatus = c.status === "running" ? "running" : c.status === "failed" ? "failed" : "done"
  return {
    id: c.id,
    status,
    startedAt: c.createdAt,
    finishedAt: c.status === "running" ? undefined : c.updatedAt,
    error: c.error,
    input: c.inputTokens,
    output: c.outputTokens,
    steps: [],
  }
}

export function took(r: RunView, nowMs: number): number {
  const end = r.finishedAt ?? Math.floor(nowMs / 1000)
  return Math.max(0, end - r.startedAt) * 1000
}

export function parseParams(text: string): { ok: true; value: unknown } | { ok: false } {
  const s = text.trim()
  if (!s) return { ok: true, value: undefined }
  if (s.length > 8000) return { ok: false }
  try {
    const v: unknown = JSON.parse(s)
    return v !== null && typeof v === "object" && !Array.isArray(v) ? { ok: true, value: v } : { ok: false }
  } catch {
    return { ok: false }
  }
}
