import type { BackendStatus, ChatMessage } from "@popcan/ui"
import type { AgentStatus, ChatItem, ModelConnection, Setting } from "../api/api.gen"

export type Problem = "disabled" | "consent" | "key" | "budget" | "other"

export function problemOf(s: AgentStatus): Problem | undefined {
  if (s.ready) return undefined
  if (!s.enabled) return "disabled"
  if (!s.consent) return "consent"
  if (s.connections === 0 || !s.connection) return "key"
  if (s.dailyBudget > 0 && s.tokensToday >= s.dailyBudget) return "budget"
  return "other"
}

export function connStatus(c: ModelConnection): BackendStatus {
  if (!c.keySet) return "error"
  if (c.testedAt && !c.testOk) return "error"
  return "connected"
}

export type Ask = "inbox" | "push" | "never"

export function askOf(value: string | undefined): Ask {
  return value === "push" || value === "never" ? value : "inbox"
}

export function ruleCount(text: string): number {
  return text.split("\n").filter((l) => l.trim()).length
}

export interface ConnectionDraft {
  name: string
  model: string
  apiKey: string
  baseUrl: string
}

export const emptyDraft: ConnectionDraft = { name: "", model: "claude-sonnet-5-5", apiKey: "", baseUrl: "" }

export function draftProblem(d: ConnectionDraft): "name" | "model" | "key" | "baseUrl" | undefined {
  if (!d.name.trim()) return "name"
  if (!/^[A-Za-z0-9._:/@-]{1,128}$/.test(d.model.trim())) return "model"
  const key = d.apiKey.trim()
  if (!/^[!-~]{1,4096}$/.test(key)) return "key"
  const base = d.baseUrl.trim()
  if (base) {
    let u: URL
    try {
      u = new URL(base)
    } catch {
      return "baseUrl"
    }
    if ((u.protocol !== "https:" && u.protocol !== "http:") || u.username || u.password || u.search || u.hash)
      return "baseUrl"
  }
  return undefined
}

export function chatPick(
  connections: readonly ModelConnection[] | undefined,
  picked: string | undefined,
): ModelConnection | undefined {
  const list = connections ?? []
  return list.find((c) => c.id === picked) ?? list.find((c) => c.default)
}

export function toMessages(items: readonly ChatItem[], time: (at: number) => string): ChatMessage[] {
  return items.map((it) => {
    if (it.role === "tool" && it.tool) {
      return {
        id: it.id,
        role: "tool",
        time: time(it.at),
        tool: { name: it.tool.name, status: it.tool.status, summary: it.tool.summary, args: it.tool.args },
      }
    }
    return { id: it.id, role: it.role === "you" ? "you" : "agent", text: it.text ?? "", time: time(it.at) }
  })
}

export function settingMap(list: readonly Setting[] | undefined): Map<string, Setting> {
  return new Map((list ?? []).map((s) => [s.key, s]))
}

export const MCP_SCOPE = "mcp.use"

export function mcpTokenScopes(picked: readonly string[]): string[] {
  return [MCP_SCOPE, ...new Set(picked.filter((s) => s !== MCP_SCOPE && (MCP_SCOPES as readonly string[]).includes(s)))]
}

export const MCP_SCOPES = [
  "skills.read",
  "skills.run",
  "skills.draft",
  "devices.read",
  "devices.control",
  "net.fetch",
  "widgets.read",
  "widgets.write",
  "data.read",
  "data.write",
  "inbox.write",
] as const

export function parseBudget(text: string): number | undefined {
  const s = text.trim()
  if (!/^\d{1,10}$/.test(s)) return undefined
  const n = Number(s)
  return n <= 2 ** 30 ? n : undefined
}
