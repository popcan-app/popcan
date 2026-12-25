import type { LAN, SafetyView } from "../../api/api.gen"
import { t } from "../../i18n"

export type LanMode = NonNullable<SafetyView["lan"]>

export const MAX_LAN = 16

export const lanModes: readonly LanMode[] = ["auto", "off", "custom"]

export function lanMode(s: Pick<SafetyView, "lan">): LanMode {
  return s.lan ?? "auto"
}

export function lanModeLabel(mode: LanMode): string {
  if (mode === "off") return t("internetp.lan.mode.off")
  if (mode === "custom") return t("internetp.lan.mode.custom")
  return t("internetp.lan.mode.auto")
}

function ipv4(addr: string): boolean {
  const parts = addr.split(".")
  return parts.length === 4 && parts.every((p) => /^[0-9]{1,3}$/.test(p) && Number(p) <= 255)
}

function ipv6(addr: string): boolean {
  if (addr.length < 2 || addr.length > 39 || !addr.includes(":") || addr.includes(":::")) return false
  const hex = /^[0-9a-f:]+$/.test(addr)
  const doubles = addr.split("::").length - 1
  const groups = addr.split(":").filter((g) => g !== "")
  return (
    hex &&
    doubles <= 1 &&
    groups.every((g) => g.length <= 4) &&
    (doubles === 1 ? groups.length < 8 : groups.length === 8)
  )
}

export function subnetValid(value: string): boolean {
  const v = value.trim().toLowerCase()
  const slash = v.indexOf("/")
  if (slash <= 0 || slash !== v.lastIndexOf("/")) return false
  const addr = v.slice(0, slash)
  const bitsText = v.slice(slash + 1)
  if (!/^[0-9]{1,3}$/.test(bitsText)) return false
  const bits = Number(bitsText)
  if (ipv4(addr)) return bits >= 8 && bits <= 32 && !addr.startsWith("127.") && !addr.startsWith("0.")
  if (ipv6(addr))
    return (
      bits >= (/^f[cd][0-9a-f]{2}:/.test(addr) ? 7 : 16) &&
      bits <= 128 &&
      addr !== "::1" &&
      addr !== "::" &&
      !addr.startsWith("ff")
    )
  return false
}

export interface ParsedSubnets {
  subnets: string[]
  invalid: string | undefined
  tooMany: boolean
}

export function parseSubnets(text: string): ParsedSubnets {
  const items = text
    .split(/[\s,]+/)
    .map((s) => s.trim())
    .filter((s) => s !== "")
  const subnets: string[] = []
  for (const item of items) {
    if (!subnetValid(item)) return { subnets: [], invalid: item.slice(0, 64), tooMany: false }
    if (!subnets.includes(item)) subnets.push(item)
  }
  return { subnets, invalid: undefined, tooMany: subnets.length > MAX_LAN }
}

export function subnetsText(list: readonly string[]): string {
  return list.join(", ")
}

export function lanDescription(mode: LanMode, view: LAN | undefined): string {
  if (mode === "off") return t("internetp.lan.description.off")
  if (mode === "custom") return t("internetp.lan.description.custom")
  if (!view) return t("internetp.lan.description.autoLoading")
  if (view.applied.length > 0) return t("internetp.lan.description.auto", { subnets: subnetsText(view.applied) })
  if (view.container) return t("internetp.lan.description.container")
  return t("internetp.lan.description.none")
}

export function customStart(current: readonly string[], view: LAN | undefined): string[] {
  if (current.length > 0) return [...current]
  return [...(view?.detected ?? [])].slice(0, MAX_LAN)
}
