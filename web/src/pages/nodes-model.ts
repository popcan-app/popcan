import type { Device, Self, Server, ServerDevices } from "../api/api.gen"
import { ApiError } from "../api/request"
import type { MessageKey } from "../i18n"

const REASONS = ["busy", "declined", "expired", "relay", "timeout", "unreachable"] as const

export function failureKey(reason: string | undefined): MessageKey {
  return `nodes.join.error.${REASONS.find((r) => r === reason) ?? "failed"}`
}

export function startProblemKey(e: unknown): MessageKey {
  if (e instanceof ApiError && e.status === 422) return "nodes.join.error.token"
  if (e instanceof ApiError && e.status === 429) return "nodes.join.error.many"
  return "nodes.join.error.failed"
}

export function relayKey(linkOn: boolean, ddns: boolean, state: Self["relay"] | undefined): MessageKey {
  if (!linkOn) return "nodes.relay.linkOff"
  if (state === "starting") return "nodes.relay.starting"
  if (state !== "on") return "nodes.relay.off"
  return ddns ? "nodes.relay.ddns" : "nodes.relay.on"
}

export function isMember(servers: readonly Server[]): boolean {
  return servers.some((s) => s.role === "main")
}

export function isRemote(id: string): boolean {
  return id.includes(".")
}

export interface ListedDevice {
  device: Device
  server?: string
}

export function allDevices(own: readonly Device[], servers: readonly ServerDevices[]): ListedDevice[] {
  return [
    ...own.map((device) => ({ device })),
    ...servers.flatMap((s) => s.devices.map((device) => ({ device, server: s.name }))),
  ]
}

export function pickDevice(list: readonly ListedDevice[], id: string | undefined): ListedDevice | undefined {
  const found = list.find((d) => d.device.id === id)
  if (found || (id && isRemote(id))) return found
  return list[0]
}
