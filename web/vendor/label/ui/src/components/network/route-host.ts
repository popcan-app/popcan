import { checkHostname, checkIpAddress } from "./rules"

export type RouteHostCheck = { ok: true; host: string } | { ok: false }

export function checkRouteHost(input: string): RouteHostCheck {
  const ip = checkIpAddress(input)
  if (ip.ok) return { ok: true, host: ip.value }
  const name = checkHostname(input)
  if (name.ok) return { ok: true, host: name.value }
  const single = input.trim().toLowerCase()
  if (single === "localhost") return { ok: true, host: single }
  return { ok: false }
}
