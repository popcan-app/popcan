import type { BackendStatus, ChatMessage, ToolCallProps } from "@popcan/ui"
import type { ReactNode } from "react"
import type {
  AgentStatus,
  Chat,
  ChatCard,
  ChatItem,
  ChatToolCall,
  ChatView,
  ExternalAgent,
  ModelConnection,
  ModelRole,
  Setting,
} from "../api/api.gen"
import type { MessageKey } from "../i18n"
import type { TokenMode } from "./settings-model"

export type Problem = "disabled" | "consent" | "key" | "budget" | "external" | "other"

export function problemOf(s: AgentStatus, fallback?: ModelConnection): Problem | undefined {
  if (s.ready) return undefined
  if (!s.enabled) return "disabled"
  if (!s.consent) return "consent"
  if (s.connections === 0 || !s.connection) return "key"
  if (s.dailyBudget > 0 && s.tokensToday >= s.dailyBudget) return "budget"
  if (fallback?.kind === "external" && fallback.state !== "ready") return "external"
  return "other"
}

export function connStatus(c: ModelConnection): BackendStatus {
  if (c.kind === "external") {
    if (c.state === "installing") return "signing"
    if (c.state === "sign-in") return "signin"
    if (c.state === "off") return "off"
    return c.state === "ready" && (!c.testedAt || c.testOk) ? "connected" : "error"
  }
  if (!c.keySet && c.provider !== "compatible") return "error"
  if (c.testedAt && !c.testOk) return "error"
  return "connected"
}

export type RiskyMode = "auto" | "ask" | "block"

export const riskyLabel: Record<RiskyMode, MessageKey> = {
  auto: "approvals.mode.auto",
  ask: "approvals.mode.ask",
  block: "approvals.mode.block",
}

export function riskyMode(settings: ReadonlyMap<string, Setting>): RiskyMode {
  if (settings.get("agent.blockRisky")?.value === "true") return "block"
  return settings.get("approvals.auto")?.value === "true" ? "auto" : "ask"
}

const MAX_LIMIT = 1_000_000

export function parseLimit(text: string): string | undefined {
  const s = text.trim()
  return /^\d{1,7}$/.test(s) && Number(s) <= MAX_LIMIT ? String(Number(s)) : undefined
}

export function currencyCode(text: string): string | undefined {
  const s = text.trim().toUpperCase()
  return /^[A-Z]{3}$/.test(s) ? s : undefined
}

export function ruleCount(text: string): number {
  return text.split("\n").filter((l) => l.trim()).length
}

export const PROVIDERS = ["anthropic", "openai", "gemini", "compatible"] as const

export type Provider = (typeof PROVIDERS)[number]

export function providerKey(provider: string): MessageKey | undefined {
  return (PROVIDERS as readonly string[]).includes(provider) ? `agentp.provider.${provider as Provider}` : undefined
}

export type Role = ModelRole["role"]

// The server refuses the rest; this only keeps them out of the list.
export function connectionsFor(role: Role, list: readonly ModelConnection[]): ModelConnection[] {
  const words = role === "agent" || role === "fast" || role === "vision"
  return list.filter((c) => (c.kind === "external" ? role === "agent" : words || c.provider !== "anthropic"))
}

// The role the agent has is the default connection, which something always is; two others may borrow it.
export function emptyPick(role: Role): MessageKey | undefined {
  if (role === "agent") return undefined
  return role === "fast" || role === "vision" ? "agentp.role.sameAsAgent" : "agentp.role.none"
}

export interface ConnectionDraft {
  provider: Provider
  name: string
  model: string
  apiKey: string
  baseUrl: string
}

export const emptyDraft: ConnectionDraft = {
  provider: "anthropic",
  name: "",
  model: "claude-sonnet-5-5",
  apiKey: "",
  baseUrl: "",
}

export function withProvider(d: ConnectionDraft, provider: Provider): ConnectionDraft {
  if (provider === d.provider) return d
  return { ...d, provider, model: provider === emptyDraft.provider ? emptyDraft.model : "" }
}

export function draftProblem(d: ConnectionDraft): "name" | "model" | "key" | "baseUrl" | "address" | undefined {
  if (!d.name.trim()) return "name"
  if (!/^[A-Za-z0-9._:/@-]{1,128}$/.test(d.model.trim())) return "model"
  const key = d.apiKey.trim()
  const own = d.provider === "compatible"
  if (!/^[!-~]{0,4096}$/.test(key) || (!key && !own)) return "key"
  const base = d.baseUrl.trim()
  if (own && !base) return "address"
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
  return list.find((c) => c.id === picked) ?? (removedExternal(picked, list) ? undefined : list.find((c) => c.default))
}

// The server never moves a chat from a removed external agent to another connection by itself.
function removedExternal(picked: string | undefined, list: readonly ModelConnection[]): boolean {
  return !!picked?.startsWith("ext_") && !list.some((c) => c.id === picked)
}

export function modelNameOk(model: string): boolean {
  return /^([A-Za-z0-9][A-Za-z0-9._:/@-]{0,127})?$/.test(model.trim())
}

export function hostList(hosts: readonly string[], locale: string): string {
  const names = hosts.map((h) => (h.startsWith(".") ? `*${h}` : h))
  return new Intl.ListFormat(locale, { type: "conjunction" }).format(names)
}

export function agentsToAdd(agents: readonly ExternalAgent[] | undefined): ExternalAgent[] {
  return (agents ?? []).filter((a) => !a.connected)
}

export function toolOutput(tool: ChatToolCall, cutNote: string): { result?: string; error?: string } {
  const text = [tool.cut ? cutNote : "", tool.output ?? ""].filter(Boolean).join("\n")
  if (!text) return {}
  return tool.status === "error" ? { error: text } : { result: text }
}

export type CardOf = (item: string, card: ChatCard) => ReactNode

export type ImagesOf = (item: string, tool: ChatToolCall) => ReactNode

type ToolMessage = ChatMessage["tool"] & Pick<ToolCallProps, "footer">

// ChatThread hands the whole tool object to ToolCall, so the card and the images go in as its footer.
function cardCall(tool: ChatToolCall, card: ReactNode): ChatMessage["tool"] {
  const call: ToolMessage = { name: tool.name, status: tool.status, defaultOpen: true, footer: card }
  return call
}

export function toMessage(
  it: ChatItem,
  time: (at: number) => string,
  cutNote: string,
  cardOf?: CardOf,
  imagesOf?: ImagesOf,
): ChatMessage {
  if (it.role === "tool" && it.tool) {
    const card = it.tool.card && cardOf?.(it.id, it.tool.card)
    // Another key than the running call had, so the row opens when its card arrives.
    if (card) return { id: `${it.id}:card`, role: "tool", time: time(it.at), tool: cardCall(it.tool, card) }
    const call: ToolMessage = {
      name: it.tool.name,
      status: it.tool.status,
      summary: it.tool.summary,
      args: it.tool.args,
      ...toolOutput(it.tool, cutNote),
      footer: it.tool.images ? imagesOf?.(it.id, it.tool) : undefined,
    }
    return { id: it.id, role: "tool", time: time(it.at), tool: call }
  }
  return {
    id: it.id,
    role: it.role === "you" || it.role === "client" ? "you" : "agent",
    text: it.text ?? "",
    time: time(it.at),
  }
}

/** Draws the messages of a chat and keeps each as long as its item stays the same object. */
export function messageKeeper(draw: (item: ChatItem) => ChatMessage): (items: readonly ChatItem[]) => ChatMessage[] {
  const kept = new WeakMap<ChatItem, ChatMessage>()
  return (items) =>
    items.map((it) => {
      const message = kept.get(it) ?? draw(it)
      kept.set(it, message)
      return message
    })
}

/** The messages with the text the agent is writing, which is not one of them yet. */
export function withWriting(messages: ChatMessage[], writing: string | undefined): ChatMessage[] {
  return writing ? [...messages, { id: "writing", role: "agent", text: writing }] : messages
}

// The server sends the cards of the latest ten calls; with a part of a chat it cannot count those before it.
const MAX_CARDS = 10

function latestCards(items: ChatItem[]): ChatItem[] {
  let left = items.filter((it) => it.tool?.card).length - MAX_CARDS
  if (left <= 0) return items
  return items.map((it) => {
    if (!it.tool?.card || left-- <= 0) return it
    const { card: _, ...tool } = it.tool
    return { ...it, tool }
  })
}

const messageOf = (it: ChatItem) => Number(it.id.split(".", 1)[0])

/** The chat after an answer to a question from held.next. The list stays the same object when nothing in it changed. */
export function mergeChat(held: ChatView | undefined, got: ChatView): ChatView {
  if (!held || held.chat.id !== got.chat.id || got.from === 0) return got
  const at = held.items.findIndex((it) => messageOf(it) >= got.from)
  const kept = at < 0 ? held.items.length : at
  const before = held.items.slice(kept)
  const items = got.items.map((it, i) =>
    JSON.stringify(before[i]) === JSON.stringify(it) ? (before[i] as ChatItem) : it,
  )
  const same = items.length === before.length && items.every((it, i) => it === before[i])
  return {
    ...got,
    from: 0,
    items: same ? held.items : latestCards([...held.items.slice(0, kept), ...items]),
    display: got.display ?? held.display,
  }
}

export type ChatReader = (id: string) => Promise<ChatView>

/** Reads chats and asks only for what may have changed since the last answer about the same one. */
export function chatReader(get: (params: { id: string; from?: number }) => Promise<ChatView>): ChatReader {
  let held: ChatView | undefined
  return async (id) => {
    // An answer is laid over the view it was asked for, never over one that came meanwhile.
    const before = held?.chat.id === id ? held : undefined
    const view = mergeChat(before, await get(before ? { id, from: before.next } : { id }))
    held = view
    return view
  }
}

export function settingMap(list: readonly Setting[] | undefined): Map<string, Setting> {
  return new Map((list ?? []).map((s) => [s.key, s]))
}

export const MCP_SCOPE = "mcp.use"

export function mcpScopes(mode: TokenMode): readonly string[] {
  return mode === "lite" ? [...new Set([...LITE_SCOPES, ...MCP_SCOPES])] : MCP_SCOPES
}

export function mcpTokenScopes(picked: readonly string[], mode: TokenMode): string[] {
  return [MCP_SCOPE, ...new Set(picked.filter((s) => s !== MCP_SCOPE && mcpScopes(mode).includes(s)))]
}

export const LITE_SCOPES = [
  "skills.run",
  "agent.chat",
  "wallet.read",
  "wallet.write",
  "calendar.read",
  "calendar.write",
  "contacts.read",
  "contacts.write",
  "tasks.read",
  "tasks.write",
  "inbox.read",
  "inbox.write",
] as const

export const MCP_SCOPES = [
  "skills.read",
  "skills.run",
  "skills.draft",
  "devices.read",
  "devices.control",
  "net.fetch",
  "models.use",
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

const NEW_CHAT = "new"

export function chatRoute(param: string | undefined): string | undefined {
  if (!param) return undefined
  return param === NEW_CHAT ? "" : param
}

export function chatPath(id: string | undefined): string {
  if (id === undefined) return "/agent"
  return `/agent/${id === "" ? NEW_CHAT : encodeURIComponent(id)}`
}

/** The chat to open when the address names none, and after the open one is deleted. */
export function firstChat(chats: readonly Pick<Chat, "id">[], without?: string): string {
  return chats.find((c) => c.id !== without)?.id ?? ""
}

/** What is typed in each chat and not sent, by its id; a new chat's is under "". */
export type ChatDrafts = Readonly<Record<string, string>>

export function withDraft(drafts: ChatDrafts, chat: string, text: string): ChatDrafts {
  const { [chat]: _, ...others } = drafts
  return text ? { ...others, [chat]: text } : others
}

export function addToDraft(drafts: ChatDrafts, chat: string, text: string): ChatDrafts {
  const before = drafts[chat] ?? ""
  return withDraft(drafts, chat, before.trim() ? `${before.trimEnd()} ${text}` : text)
}

/** A message that did not go returns to its chat, before what was typed since. */
export function unsent(drafts: ChatDrafts, chat: string, text: string): ChatDrafts {
  const since = drafts[chat] ?? ""
  return withDraft(drafts, chat, since.trim() ? `${text}\n${since}` : text)
}

/** What was typed for a new chat while its first message was on the way goes on in that chat. */
export function startedDraft(drafts: ChatDrafts, chat: string): ChatDrafts {
  const since = drafts[""] ?? ""
  return since ? withDraft(withDraft(drafts, "", ""), chat, since) : drafts
}

export type ChatSaid = "working" | "waits" | "failed" | "replied"

/** What a screen reader hears about a chat: whether the agent works, waits for the owner, failed or is done. */
export function chatSaid(status: Chat["status"], pending: number): ChatSaid {
  if (pending > 0) return "waits"
  if (status === "running") return "working"
  return status === "failed" ? "failed" : "replied"
}

/** The agent's latest reply with words in it, which voice reads aloud when it is new. */
export function lastReply(items: readonly ChatItem[]): { id: string; text: string } | undefined {
  for (let i = items.length - 1; i >= 0; i--) {
    const it = items[i]
    if (it?.role === "agent" && it.text?.trim()) return { id: it.id, text: it.text }
  }
  return undefined
}

const POLL_RUNNING = 1500
const POLL_WAITING = 5000
const POLL_SAFETY = 15_000

/** How often the open chat is read again: while it runs or waits, often without a stream of its events and rarely with one. */
export function chatPollMs(running: boolean, waiting: boolean, live: boolean): number {
  if (!running && !waiting) return 0
  if (live) return POLL_SAFETY
  return running ? POLL_RUNNING : POLL_WAITING
}
