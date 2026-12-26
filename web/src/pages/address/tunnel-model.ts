import type { TunnelOverview } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { needsReauth } from "../../shell/reauth"

const ERRORS = ["busy", "helper", "names", "rights", "settings", "taken", "token", "unreachable", "zone"] as const
export type TunnelError = (typeof ERRORS)[number] | "other"

export const errorOf = (code: unknown): TunnelError => ERRORS.find((x) => x === code) ?? "other"

/** The server's own reason. Undefined when no answer of Popcan came, as when the way to it is gone. */
export function tunnelError(e: unknown): { code: TunnelError; field?: "panel" | "pages" } | undefined {
  const body = e instanceof ApiError ? e.body : undefined
  if (typeof body !== "object" || body === null || !("code" in body)) return undefined
  const code = errorOf(body.code)
  if (code !== "taken") return { code }
  const at = "errors" in body && JSON.stringify(body.errors).includes("body.pages") ? "pages" : "panel"
  return { code, field: at }
}

/** The same failure in words for the owner. One that asks for a new sign-in stays as it is. */
export function saidByTunnel(e: unknown): unknown {
  const known = needsReauth(e) ? undefined : tunnelError(e)
  return known ? new Error(t(`settings.address.cf.error.${known.code}`)) : e
}

/** Whether no answer of Popcan came: the browser got none, or one of those Cloudflare gives for a server it does not reach. */
export const noAnswer = (e: unknown): boolean => !(e instanceof ApiError) || e.status >= 502

export type TunnelView = "off" | "making" | "removing" | "connected" | "connecting" | "slow" | "helper" | "unfinished"

const SLOW_S = 180

export function tunnelView(s: TunnelOverview, nowMs: number): TunnelView {
  switch (s.state) {
    case "off":
    case "unavailable":
      return "off"
    case "working":
      return s.doing === "disconnect" ? "removing" : "making"
    case "connecting":
      if (s.problem) return "helper"
      return s.since && nowMs / 1000 - s.since > SLOW_S ? "slow" : "connecting"
    default:
      return s.state
  }
}

const LABEL = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/

export const tidy = (name: string): string => name.trim().toLowerCase()

export function namesProblem(panel: string, pages: string): { field: "panel" | "pages"; same: boolean } | undefined {
  if (!LABEL.test(panel)) return { field: "panel", same: false }
  if (pages && !LABEL.test(pages)) return { field: "pages", same: false }
  return panel === pages ? { field: "pages", same: true } : undefined
}
