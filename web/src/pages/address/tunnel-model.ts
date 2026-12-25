import type { TunnelOverview } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import type { MessageKey } from "../../i18n"

const ERRORS = ["busy", "helper", "names", "rights", "settings", "taken", "token", "unreachable", "zone"] as const

export function tunnelError(e: unknown): MessageKey {
  const body = e instanceof ApiError ? e.body : undefined
  const code = typeof body === "object" && body !== null && "code" in body ? body.code : undefined
  return `settings.network.tunnel.error.${ERRORS.find((x) => x === code) ?? "other"}`
}

export function tunnelSummary(s: TunnelOverview): { key: MessageKey; bad: boolean } | undefined {
  switch (s.state) {
    case "off":
      return undefined
    case "connecting":
      return s.problem
        ? { key: "settings.network.tunnel.state.helper", bad: true }
        : { key: "settings.network.tunnel.state.connecting", bad: false }
    case "unavailable":
      return { key: "settings.network.tunnel.unavailable", bad: false }
    default:
      return { key: `settings.network.tunnel.state.${s.state}`, bad: s.state === "unfinished" }
  }
}

const LABEL = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/

export const tidy = (name: string): string => name.trim().toLowerCase()

export function namesOk(panel: string, pages: string): boolean {
  return LABEL.test(panel) && (pages === "" || LABEL.test(pages)) && panel !== pages
}
