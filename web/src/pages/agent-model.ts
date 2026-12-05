import type { BackendStatus, ChatMessage } from "@popcan/ui"
import type { AgentStatus, ChatItem, Setting } from "../api/api.gen"

export type Problem = "disabled" | "consent" | "key" | "budget" | "provider" | "other"

export function problemOf(s: AgentStatus): Problem | undefined {
  if (s.ready) return undefined
  if (!s.enabled) return "disabled"
  if (!s.consent) return "consent"
  if (s.provider !== "anthropic") return "provider"
  if (!s.keySet) return "key"
  if (s.dailyBudget > 0 && s.tokensToday >= s.dailyBudget) return "budget"
  return "other"
}

export function backendStatus(s: AgentStatus | undefined): BackendStatus {
  if (!s || !s.enabled || s.provider === "none") return "off"
  if (s.ready) return "connected"
  return problemOf(s) === "key" ? "signin" : "error"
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
