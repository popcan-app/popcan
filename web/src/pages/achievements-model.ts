import type { LinkAchievement } from "../api/api.gen"

export const ALL = "all"
export const SECRET = "secret"

const ORDER = ["devices", "agents", "skills", "data"]

export function categoryTabs(items: readonly LinkAchievement[]): string[] {
  const cats = [...new Set(items.map((a) => a.category).filter((c) => c !== SECRET))]
  cats.sort((a, b) => {
    const ia = ORDER.indexOf(a)
    const ib = ORDER.indexOf(b)
    return (ia < 0 ? ORDER.length : ia) - (ib < 0 ? ORDER.length : ib) || a.localeCompare(b)
  })
  const secret = items.some((a) => a.secret || a.category === SECRET)
  return [ALL, ...cats, ...(secret ? [SECRET] : [])]
}

export function inTab(a: LinkAchievement, tab: string): boolean {
  if (tab === ALL) return true
  if (tab === SECRET) return a.secret || a.category === SECRET
  return a.category === tab
}

const STEPS = [0, 0.05, 0.15, 0.3, 0.5, 0.7, 0.9, 1] as const

export interface Level {
  level: number
  next: number
  toNext: number
}

function whole(n: number): number {
  return Number.isFinite(n) ? Math.max(0, Math.floor(n)) : 0
}

export function levelOf(points: number, maxPoints: number): Level {
  const max = whole(maxPoints)
  const p = Math.min(whole(points), max)
  const marks = STEPS.map((f) => Math.ceil(max * f))
  let level = 1
  for (let i = 1; i < marks.length; i++) if (max > 0 && p >= (marks[i] ?? Infinity)) level = i + 1
  const next = marks[level] ?? max
  return { level, next: Math.max(next, p, 1), toNext: Math.max(0, next - p) }
}

export const LEVELS = STEPS.length

const FRESH_DAYS = 3

export function unlockedMs(a: LinkAchievement): number | undefined {
  if (!a.unlockedAt) return undefined
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(a.unlockedAt)
  if (!m) return undefined
  const ms = Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3]))
  return Number.isFinite(ms) ? ms : undefined
}

export function freshOnes(items: readonly LinkAchievement[], nowMs: number, max = 3): LinkAchievement[] {
  return items
    .filter((a) => {
      const at = a.unlocked ? unlockedMs(a) : undefined
      return at !== undefined && at <= nowMs && nowMs - at < FRESH_DAYS * 86_400_000
    })
    .toSorted((a, b) => (unlockedMs(b) ?? 0) - (unlockedMs(a) ?? 0) || a.slug.localeCompare(b.slug))
    .slice(0, max)
}
