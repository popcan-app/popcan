import type { ExternalServer, ExternalTool } from "../../api/api.gen"

export type ServerAuth = ExternalServer["auth"]
export type ServerReach = ExternalServer["reach"]

export const SERVER_AUTHS: readonly ServerAuth[] = ["none", "bearer", "oauth"]
export const SERVER_REACHES: readonly ServerReach[] = ["chat", "runtime", "both"]

export interface ServerDraft {
  name: string
  url: string
  auth: ServerAuth
  token: string
  private: boolean
  reach: ServerReach
}

export const EMPTY_DRAFT: ServerDraft = {
  name: "",
  url: "",
  auth: "none",
  token: "",
  private: false,
  reach: "chat",
}

export function serverNameOk(name: string): boolean {
  return /^[a-z][a-z0-9-]{0,11}$/.test(name)
}

export function serverUrlOk(raw: string, home: boolean): boolean {
  const text = raw.trim()
  if (!text || text.length > 512) return false
  let u: URL
  try {
    u = new URL(text)
  } catch {
    return false
  }
  if (u.username || u.password || u.hash || !u.hostname) return false
  return u.protocol === "https:" || (home && u.protocol === "http:")
}

export function draftOk(d: ServerDraft): boolean {
  return serverNameOk(d.name) && serverUrlOk(d.url, d.private) && (d.auth !== "bearer" || d.token.length > 0)
}

export type ServerStatus = "off" | "never" | "error" | "waiting" | "ok"

export function serverStatus(s: Pick<ExternalServer, "enabled" | "checkedAt" | "error" | "tools">): ServerStatus {
  if (!s.enabled) return "off"
  if (s.error) return "error"
  if (!s.checkedAt) return "never"
  return s.tools.some((t) => t.state !== "ok") ? "waiting" : "ok"
}

export const STATUS_DOT: Record<ServerStatus, "ok" | "warn" | "error" | "off"> = {
  off: "off",
  never: "warn",
  error: "error",
  waiting: "warn",
  ok: "ok",
}

const FAILURES = {
  address: "address",
  url: "url",
  reach: "reach",
  auth: "auth",
  "sign-in": "signIn",
  scope: "scope",
  "too-large": "tooLarge",
  answer: "answer",
  timeout: "timeout",
  failed: "failed",
} as const

type Failure = (typeof FAILURES)[keyof typeof FAILURES]

export type FailureKey = `agentp.mcpServers.failure.${Failure}`

export const isFailure = (code: string): code is keyof typeof FAILURES => Object.hasOwn(FAILURES, code)

export function failureKey(code: ExternalServer["error"]): FailureKey {
  return `agentp.mcpServers.failure.${code ? FAILURES[code] : "failed"}`
}

export function overLimit(s: Pick<ExternalServer, "enabled" | "reach">, tool: ExternalTool): boolean {
  return s.enabled && s.reach !== "runtime" && tool.enabled && tool.state === "ok" && !tool.offered
}

export function schemaText(schema: unknown): string {
  return JSON.stringify(schema ?? {}, null, 2)
}

export type ToolUse = "off" | "ask" | "free"

/** What agents may do with a tool, in one word. */
export const toolUse = (tool: Pick<ExternalTool, "enabled" | "ask">): ToolUse =>
  tool.enabled ? (tool.ask ? "ask" : "free") : "off"

export const toolPatch = (use: ToolUse): { enabled: boolean; ask?: boolean } =>
  use === "off" ? { enabled: false } : { enabled: true, ask: use === "ask" }
