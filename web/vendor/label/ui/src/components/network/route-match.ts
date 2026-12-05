import type { RoutingCondition, RoutingRule } from "./routing"
import { checkHostname, checkHostPattern, checkIpAddress, matchesHostPattern } from "./rules"

export interface RouteRequest {
  device: string
  app: string
  host: string
  country?: string
  local?: boolean
  minuteOfDay?: number
}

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

function ipv4Bytes(value: string): number[] | null {
  const parts = value.split(".")
  if (parts.length !== 4 || !checkIpAddress(value).ok) return null
  return parts.map(Number)
}

export function ipBytes(input: string): number[] | null {
  const value = input.trim().toLowerCase()
  if (!value.includes(":")) return ipv4Bytes(value)
  if (!checkIpAddress(value).ok) return null
  const halves = value.split("::")
  const expand = (half: string | undefined): number[] => {
    if (!half) return []
    const words: number[] = []
    for (const group of half.split(":")) {
      if (group.includes(".")) {
        const v4 = ipv4Bytes(group) ?? [0, 0, 0, 0]
        words.push(((v4[0] ?? 0) << 8) | (v4[1] ?? 0), ((v4[2] ?? 0) << 8) | (v4[3] ?? 0))
      } else words.push(Number.parseInt(group, 16))
    }
    return words
  }
  const head = expand(halves[0])
  const tail = halves.length === 2 ? expand(halves[1]) : []
  const words = [...head, ...Array.from({ length: 8 - head.length - tail.length }, () => 0), ...tail]
  return words.flatMap((word) => [word >> 8, word & 0xff])
}

function unmapped(bytes: number[]): number[] {
  const mapped =
    bytes.length === 16 && bytes.slice(0, 10).every((byte) => byte === 0) && bytes[10] === 0xff && bytes[11] === 0xff
  return mapped ? bytes.slice(12) : bytes
}

export function isLocalHost(host: string): boolean {
  const value = host.trim().toLowerCase()
  if (value === "localhost" || value.endsWith(".local") || value.endsWith(".localhost")) return true
  const parsed = ipBytes(value)
  if (!parsed) return false
  const bytes = unmapped(parsed)
  const [a = 0, b = 0] = bytes
  if (bytes.length === 4) {
    return (
      a === 10 || a === 127 || (a === 172 && b >= 16 && b <= 31) || (a === 192 && b === 168) || (a === 169 && b === 254)
    )
  }
  const loopback = bytes.slice(0, 15).every((byte) => byte === 0) && bytes[15] === 1
  return loopback || (a & 0xfe) === 0xfc || (a === 0xfe && (b & 0xc0) === 0x80)
}

export interface IpRange {
  bytes: number[]
  prefix: number
}

export function parseIpRange(input: string): IpRange | null {
  if (input.length > 64) return null
  const [address = "", prefixText, extra] = input.trim().split("/")
  if (extra !== undefined) return null
  const parsed = ipBytes(address)
  if (!parsed) return null
  const bytes = unmapped(parsed)
  const bits = bytes.length * 8
  if (prefixText === undefined) return { bytes, prefix: bits }
  if (!/^\d{1,3}$/.test(prefixText)) return null
  const prefix = Number(prefixText)
  return prefix <= bits ? { bytes, prefix } : null
}

export function inIpRange(range: IpRange, host: string): boolean {
  const parsed = ipBytes(host)
  if (!parsed) return false
  const bytes = unmapped(parsed)
  if (bytes.length !== range.bytes.length) return false
  for (let bit = 0; bit < range.prefix; bit += 1) {
    const index = bit >> 3
    const mask = 0x80 >> (bit & 7)
    if (((bytes[index] ?? 0) & mask) !== ((range.bytes[index] ?? 0) & mask)) return false
  }
  return true
}

const localNetworkValues = new Set(["local", "local network", "lan"])

function netMatches(value: string, request: RouteRequest): boolean {
  if (localNetworkValues.has(value.trim().toLowerCase())) return request.local ?? isLocalHost(request.host)
  const range = parseIpRange(value)
  return range !== null && inIpRange(range, request.host)
}

function parseClock(value: string): number | null {
  const match = /^(\d{1,2}):(\d{2})$/.exec(value.trim())
  if (!match) return null
  const hours = Number(match[1])
  const minutes = Number(match[2])
  if (hours > 24 || minutes > 59 || (hours === 24 && minutes > 0)) return null
  return hours * 60 + minutes
}

export function parseTimeWindow(value: string): { from: number; to: number } | null {
  if (value.length > 32) return null
  const parts = value.split(/[-–—]/)
  if (parts.length !== 2) return null
  const from = parseClock(parts[0] ?? "")
  const to = parseClock(parts[1] ?? "")
  if (from === null || to === null || from === to) return null
  return { from, to }
}

export function inTimeWindow(value: string, minuteOfDay: number): boolean {
  const window = parseTimeWindow(value)
  if (!window || !Number.isFinite(minuteOfDay)) return false
  const minute = ((Math.floor(minuteOfDay) % 1440) + 1440) % 1440
  return window.from < window.to
    ? minute >= window.from && minute < window.to
    : minute >= window.from || minute < window.to
}

export function conditionMatches(condition: RoutingCondition, request: RouteRequest): boolean {
  switch (condition.kind) {
    case "app":
      return condition.value === request.app
    case "device":
      return condition.value === request.device
    case "domain": {
      const pattern = checkHostPattern(condition.value)
      const host = checkRouteHost(request.host)
      return pattern.ok && host.ok && matchesHostPattern(host.host, pattern.value)
    }
    case "geo":
      return (
        request.country !== undefined &&
        request.country.trim() !== "" &&
        condition.value.trim().toLowerCase() === request.country.trim().toLowerCase()
      )
    case "net":
      return netMatches(condition.value, request)
    case "time":
      return request.minuteOfDay !== undefined && inTimeWindow(condition.value, request.minuteOfDay)
    default:
      return false
  }
}

export function matchRule(rules: readonly RoutingRule[], request: RouteRequest): number {
  return rules.findIndex(
    (rule) =>
      rule.enabled &&
      rule.conditions.length > 0 &&
      rule.conditions.every((condition) => conditionMatches(condition, request)),
  )
}
