import type {
  AdminToken,
  CleanupItem as ApiCleanupItem,
  StoragePart,
  TokensCreateRequest,
  Webhook,
} from "../../api/api.gen"

export const MCP_SCOPE = "mcp.use"
export const MAX_HOSTS = 100
export const TOKEN_DAYS = [7, 30, 90] as const

export type Tone = "primary" | "agent" | "ok" | "warn" | "danger" | "muted"

export interface Part {
  id: string
  bytes: number
  tone: Tone
}

const PART_TONES: Record<string, Tone> = {
  database: "primary",
  artifacts: "danger",
  backups: "ok",
  skills: "agent",
  agentdata: "agent",
  calls: "warn",
  traces: "warn",
  other: "muted",
}

export function storageParts(parts: readonly StoragePart[]): Part[] {
  return parts.filter((p) => p.bytes > 0).map((p) => ({ id: p.id, bytes: p.bytes, tone: PART_TONES[p.id] ?? "muted" }))
}

export function usedPercent(total: number, free: number): number {
  if (total <= 0 || free < 0 || free > total) return 0
  return Math.round(((total - free) * 100) / total)
}

export type CleanupKind = "snapshots" | "logs" | "caches" | "artifacts" | "recordings" | "traffic" | "other"

const KINDS = new Set<string>(["snapshots", "logs", "caches", "artifacts", "recordings", "traffic", "other"])

export function cleanupKind(kind: string): CleanupKind {
  return KINDS.has(kind) ? (kind as CleanupKind) : "other"
}

export function cleanable(items: readonly ApiCleanupItem[]): ApiCleanupItem[] {
  return items.filter((it) => it.count > 0)
}

export function splitTokens(tokens: readonly AdminToken[]): {
  mcp: AdminToken[]
  api: AdminToken[]
  pictures: AdminToken[]
} {
  const all = tokens.filter((x) => !x.revoked)
  const live = all.filter((x) => !x.widget)
  return {
    pictures: all.filter((x) => x.widget),
    mcp: live.filter((x) => x.scopes.includes(MCP_SCOPE)),
    api: live.filter((x) => !x.scopes.includes(MCP_SCOPE)),
  }
}

const holds = (x: AdminToken, scope: string) =>
  x.scopes.some((s) => s === scope || s === "*" || s === `${scope.split(".")[0]}.*`)

export const servesMcp = (x: AdminToken): boolean => holds(x, MCP_SCOPE)

export function chatsWithAgent(x: AdminToken): boolean {
  return x.mode === "lite" && servesMcp(x) && holds(x, "agent.chat")
}

export type TokenMode = AdminToken["mode"]

export const NEW_TOKEN_MODE: TokenMode = "lite"

export function newTokenRequest(
  v: { name: string; capabilities: readonly string[]; expiry: string },
  mode: TokenMode,
  maxDays: number,
): TokensCreateRequest {
  return { name: v.name, mode, scopes: [...v.capabilities], days: Number(v.expiry) || maxDays }
}

export function expiryDays(maxDays: number): number[] {
  return TOKEN_DAYS.filter((d) => d <= maxDays)
}

export function actorOf(
  actor: string,
  tokens: readonly AdminToken[],
): { kind: "owner" | "token" | "other"; name: string } {
  if (actor === "owner") return { kind: "owner", name: "" }
  if (actor.startsWith("token:")) {
    const id = actor.slice("token:".length)
    return { kind: "token", name: tokens.find((x) => x.id === id)?.name ?? id }
  }
  return { kind: "other", name: actor }
}

const HOST = /^(\*\.)?[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$/

export function parseHosts(text: string): { hosts: string[]; invalid: string[] } {
  const hosts: string[] = []
  const invalid: string[] = []
  for (const raw of text.split(/[\s,]+/)) {
    const h = raw.trim().toLowerCase().replace(/\.$/, "")
    if (!h) continue
    if (h !== "*" && (h.length > 253 || !HOST.test(h))) invalid.push(raw.slice(0, 80))
    else if (!hosts.includes(h) && hosts.length < MAX_HOSTS) hosts.push(h)
  }
  return { hosts, invalid }
}

export function formatHosts(value: string): string {
  return parseHosts(value).hosts.join("\n")
}

export function timeZones(current: string, supported: readonly string[]): string[] {
  const out = [...supported]
  if (current && !out.includes(current)) out.unshift(current)
  return out
}

export function supportedZones(): string[] {
  try {
    return Intl.supportedValuesOf("timeZone")
  } catch {
    return ["UTC"]
  }
}

export const WEBHOOK_EVENTS = ["task.failed", "backup.finished", "backup.failed", "call.transcribed"] as const
export type WebhookEvent = (typeof WEBHOOK_EVENTS)[number]

export function toggleEvent(list: readonly WebhookEvent[], e: WebhookEvent, on: boolean): WebhookEvent[] {
  return WEBHOOK_EVENTS.filter((x) => (x === e ? on : list.includes(x)))
}

export function webhookTone(w: Webhook): "neutral" | "warn" | "ok" {
  if (!w.enabled) return "neutral"
  return w.failures > 0 ? "warn" : "ok"
}

export function hookProblem(
  name: string,
  url: string,
  events: readonly WebhookEvent[],
  existing: boolean,
): "name" | "url" | "events" | undefined {
  if (!name.trim()) return "name"
  const text = url.trim()
  if (text || !existing) {
    let u: URL
    try {
      u = new URL(text)
    } catch {
      return "url"
    }
    if ((u.protocol !== "https:" && u.protocol !== "http:") || u.username || u.password || u.hash || /\s/.test(text))
      return "url"
  }
  return events.length > 0 ? undefined : "events"
}

export const SETTINGS_TABS = [
  "general",
  "appearance",
  "accessibility",
  "voice",
  "agents",
  "security",
  "access",
  "claude",
  "network",
  "notify",
  "storage",
  "upkeep",
  "privacy",
  "integrations",
  "link",
  "danger",
  "about",
] as const
export type SettingsTab = (typeof SETTINGS_TABS)[number]

export const AGENT_PARTS = ["connections", "models", "policy", "rules", "servers", "clients"] as const
export type AgentPart = (typeof AGENT_PARTS)[number]

export const agentPartPath = (part?: AgentPart): string => (part ? `/settings/agents/${part}` : "/settings/agents")

export const agentPartOf = (param: string | undefined): AgentPart | undefined => AGENT_PARTS.find((p) => p === param)
