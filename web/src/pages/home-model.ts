import type { HomeWidget, InboxItem, Self, ServerStats } from "../api/api.gen"

export const MAX_PROMPT = 2000
export const STORAGE_PATH = "/settings/storage"
export const DISK_WARN = 0.75
const GB = 1024 ** 3

export const WIDGET_ICONS = [
  "bell",
  "bot",
  "calendar",
  "camera",
  "cart",
  "chart",
  "clock",
  "code",
  "globe",
  "hard-drive",
  "heart",
  "key-round",
  "layout-grid",
  "list-checks",
  "mail",
  "newspaper",
  "package",
  "play",
  "smartphone",
  "sparkles",
  "star",
  "trophy",
  "wallet",
  "zap",
] as const

export type WidgetIcon = (typeof WIDGET_ICONS)[number]

export function serverCount(self: Self | undefined): number {
  return 1 + (self?.servers ?? []).filter((s) => s.id !== self?.id).length
}

const slugRe = /^[a-z](?:[a-z0-9-]{0,38}[a-z0-9])?$/
const fnRe = /^[A-Za-z_][A-Za-z0-9_]{0,63}$/

export interface Ref {
  slug: string
  fn: string
}

export function refOf(ref: string | undefined): Ref | undefined {
  if (!ref) return undefined
  const at = ref.indexOf("#")
  if (at < 0) return undefined
  const slug = ref.slice(0, at)
  const fn = ref.slice(at + 1)
  if (!slugRe.test(slug) || slug === "types" || !fnRe.test(fn) || fn === "meta") return undefined
  return { slug, fn }
}

export function agentPath(prompt: string): string {
  const text = prompt.trim().slice(0, MAX_PROMPT)
  return text ? `/agent?prompt=${encodeURIComponent(text)}` : "/agent"
}

export function promptOf(query: URLSearchParams): string | undefined {
  const p = query.get("prompt")?.trim()
  return p ? p.slice(0, MAX_PROMPT) : undefined
}

export function skillPath(slug: string | undefined): string | undefined {
  return slug && slugRe.test(slug) && slug !== "types" ? `/skills/${encodeURIComponent(slug)}` : undefined
}

export function skillOf(rest: string | undefined): string | undefined {
  const slug = rest?.split("/")[0]
  return slug && slugRe.test(slug) ? slug : undefined
}

export interface WidgetActions {
  ask: boolean
  openSkill?: string
}

export function actionsOf(w: HomeWidget): WidgetActions {
  return { ask: !w.builtin, openSkill: w.builtin ? undefined : skillPath(w.skill) }
}

export type NeedsTone = "neutral" | "primary" | "agent" | "ok" | "warn" | "danger"
export type NeedsIcon = "shield" | "key" | "chat" | "bell"

export function needsLook(item: Pick<InboxItem, "kind">): { tone: NeedsTone; icon: NeedsIcon } {
  switch (item.kind) {
    case "approval":
      return { tone: "agent", icon: "shield" }
    case "question":
      return { tone: "primary", icon: "key" }
    case "message":
      return { tone: "ok", icon: "chat" }
    default:
      return { tone: "neutral", icon: "bell" }
  }
}

export interface ServerView {
  cpu: number[]
  cpuNow: number
  memory: { used: number; total: number }
  disk: { used: number; total: number }
  diskPercent: number
  diskWarn: boolean
  uptimeDays?: number
  uptimeHours?: number
  temperature?: number
}

function gb(n: number): number {
  return Number.isFinite(n) && n > 0 ? Math.round((n / GB) * 10) / 10 : 0
}

export function serverView(s: ServerStats): ServerView | undefined {
  if (!s.available) return undefined
  const ratio = s.diskTotal > 0 ? s.diskUsed / s.diskTotal : 0
  const days = Math.floor(s.uptimeSec / 86_400)
  return {
    cpu: s.cpu.filter(Number.isFinite),
    cpuNow: Number.isFinite(s.cpuNow) ? s.cpuNow : 0,
    memory: { used: gb(s.memoryUsed), total: gb(s.memoryTotal) },
    disk: { used: gb(s.diskUsed), total: gb(s.diskTotal) },
    diskPercent: Math.round(ratio * 100),
    diskWarn: ratio >= DISK_WARN,
    uptimeDays: s.uptimeSec > 0 && days >= 1 ? days : undefined,
    uptimeHours: s.uptimeSec > 0 && days < 1 ? Math.floor(s.uptimeSec / 3600) : undefined,
    temperature: s.tempC && s.tempC > 0 ? Math.round(s.tempC) : undefined,
  }
}
