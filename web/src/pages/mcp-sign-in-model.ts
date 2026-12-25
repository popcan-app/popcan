import type { McpServerSignInFinishRequest, ServerSignIn } from "../api/api.gen"
import { ApiError } from "../api/request"
import { failureKey, isFailure, type FailureKey } from "./settings/agent-mcp-servers-model"

export const MCP_SIGN_IN_PATH = "/oauth/mcp"

const PROBLEMS = {
  "panel-address": "panelAddress",
  metadata: "metadata",
  issuer: "issuer",
  pkce: "pkce",
  client: "client",
  register: "register",
  redirect: "redirect",
  "issuer-changed": "issuerChanged",
  state: "state",
  "mix-up": "mixUp",
  denied: "denied",
  refused: "refused",
} as const

type Problem = (typeof PROBLEMS)[keyof typeof PROBLEMS]
export type SignInProblemKey = `agentp.mcpServers.oauth.problem.${Problem}` | FailureKey

const isProblem = (code: string): code is keyof typeof PROBLEMS => Object.hasOwn(PROBLEMS, code)

/** The panel's words for why a sign-in failed; the provider's own words are never shown. */
export function problemKey(err: unknown): SignInProblemKey | undefined {
  if (!(err instanceof ApiError) || typeof err.body !== "object" || err.body === null) return undefined
  const { code } = err.body as { code?: unknown }
  if (typeof code !== "string") return undefined
  if (isProblem(code)) return `agentp.mcpServers.oauth.problem.${PROBLEMS[code]}`
  return isFailure(code) ? failureKey(code) : undefined
}

/** What the provider sent the browser back with. Its description of an error is left out. */
export function answerOf(search: string): McpServerSignInFinishRequest | undefined {
  const q = new URLSearchParams(search)
  const one = (name: string, most: number) => {
    const all = q.getAll(name)
    return all.length === 1 && all[0] && all[0].length <= most ? all[0] : undefined
  }
  const state = one("state", 128)
  const code = one("code", 4096)
  const error = one("error", 128)
  const iss = one("iss", 2048)
  if (!state || (!code && !error) || (q.has("iss") && !iss)) return undefined
  return { state, code, error, iss }
}

/** Whether providers send anybody back to this address: https, or http on the computer the browser runs on. */
export function returnsHere(page: Pick<Location, "protocol" | "hostname">): boolean {
  if (page.protocol === "https:") return true
  return page.protocol === "http:" && /^(localhost|127(\.\d{1,3}){3}|\[::1\])$/.test(page.hostname)
}

export function mayOpen(raw: string): boolean {
  try {
    return ["https:", "http:"].includes(new URL(raw).protocol)
  } catch {
    return false
  }
}

export function signInStateKey(
  s: Pick<ServerSignIn, "state">,
): `agentp.mcpServers.oauth.state.${ServerSignIn["state"]}` {
  return `agentp.mcpServers.oauth.state.${s.state}`
}

/** The question about the provider an MCP server names, before anything goes there. */
export function confirmKey(
  s: Pick<ServerSignIn, "hasSecret">,
): `agentp.mcpServers.oauth.confirm.${"text" | "withSecret"}` {
  return s.hasSecret ? "agentp.mcpServers.oauth.confirm.withSecret" : "agentp.mcpServers.oauth.confirm.text"
}
