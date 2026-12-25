import type { GitState } from "../../api/api.gen"
import { ApiError } from "../../api/request"

export type GitKeyProblem = "exists" | "full" | "invalid" | "failed"

export function gitKeyProblem(err: unknown): GitKeyProblem {
  if (!(err instanceof ApiError)) return "failed"
  if (err.status === 422) return "invalid"
  if (err.status === 409) return err.message.includes("too many") ? "full" : "exists"
  return "failed"
}

export function gitPort(text: string): number | undefined {
  const s = text.trim()
  if (!/^\d{4,5}$/.test(s)) return undefined
  const n = Number(s)
  return n >= 1024 && n <= 65535 ? n : undefined
}

export function cloneCommand(st: Pick<GitState, "user" | "port" | "path">, host: string): string {
  return `git clone ssh://${st.user}@${host}:${st.port}${st.path} popcan-skills`
}

/** The port opens and closes a moment after the switch. */
export function gitSettling(st: Pick<GitState, "enabled" | "listening" | "error">): boolean {
  return st.enabled !== st.listening && !st.error
}
