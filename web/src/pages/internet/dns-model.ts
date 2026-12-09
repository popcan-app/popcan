import type { Blocklist, DNSInput, DNSLogEntry, DNSSettings, DNSStats, Resolver } from "../../api/api.gen"
import { t } from "../../i18n"
import { clock, shortDate } from "../../lib/format"

export const MAX_CUSTOM = 4
export const MAX_ALLOW = 500
export const MAX_DOMAINS = 500

export function dnsInput(s: DNSSettings): DNSInput {
  return {
    all: s.all,
    allow: [...s.allow],
    blocks: { ...s.blocks },
    custom: [...s.custom],
    devices: { ...s.devices },
    fallback: s.fallback,
    protocol: s.protocol,
    resolver: s.resolver,
  }
}

export type TagTone = "primary" | "ok" | "warn" | "agent"

const tagOf: Record<string, readonly [string, TagTone]> = {
  fast: ["internet.dns.resolver.tag.fast", "primary"],
  "no-logs": ["internet.dns.resolver.tag.noLogs", "ok"],
  malware: ["internet.dns.resolver.tag.blocksMalware", "warn"],
  ads: ["internet.dns.resolver.tag.blocksAds", "agent"],
  trackers: ["internet.dns.resolver.tag.blocksTrackers", "agent"],
}

export function resolverTags(r: Pick<Resolver, "tags">): { text: string; tone: TagTone }[] {
  return r.tags.flatMap((tag) => {
    const known = tagOf[tag]
    return known ? [{ text: t(known[0]), tone: known[1] }] : []
  })
}

export function resolverName(r: Pick<Resolver, "id" | "name">): string {
  if (r.id === "default") return t("internet.dns.resolver.default.name")
  if (r.id === "custom") return t("internet.dns.resolver.custom.name")
  return r.name
}

export function resolverAddress(r: Pick<Resolver, "id" | "servers">): string {
  if (r.id === "default") return t("internet.dns.resolver.default.address")
  if (r.id === "custom") return t("internet.dns.resolver.custom.address")
  return r.servers.join(" · ")
}

export interface DomainRow {
  domain: string
  count: number
  blocked?: boolean
}

export function pagedDomains(stats: DNSStats | undefined, max = MAX_DOMAINS): DomainRow[] {
  if (!stats) return []
  const total = Math.min(Math.max(stats.domainsTotal, stats.domains.length), max)
  const offset = Math.max(0, (stats.page - 1) * stats.pageSize)
  const out: DomainRow[] = []
  for (let i = 0; i < total; i++) {
    const d = i >= offset ? stats.domains[i - offset] : undefined
    out.push(d ? { domain: d.domain, count: d.queries, blocked: d.blocked > 0 } : { domain: "", count: 0 })
  }
  return out
}

export function listsSummary(lists: readonly Blocklist[]): { lists: number; domains: number } {
  const on = lists.filter((l) => l.enabled)
  return { lists: on.length, domains: on.reduce((n, l) => n + l.domains, 0) }
}

export function listDescription(list: Blocklist | undefined, nowMs: number): string {
  if (!list || !list.enabled) return t("internet.dns.blocking.adult.description")
  if (list.error) return t("internetp.dns.list.failed")
  const at = Date.parse(list.updatedAt)
  if (!Number.isFinite(at) || at <= 0 || new Date(at).getUTCFullYear() < 2000) return t("internetp.dns.list.pending")
  const day = new Date(nowMs)
  day.setHours(0, 0, 0, 0)
  if (at >= day.getTime()) return t("internet.dns.blocking.updated", { time: clock(at / 1000) })
  return t("internetp.dns.list.updatedOn", { date: shortDate(at / 1000) })
}

const ipv4 = /^(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}$/

function ipv6(s: string): boolean {
  if (!/^[0-9a-fA-F:.]+$/.test(s) || !s.includes(":")) return false
  const parts = s.split("::")
  if (parts.length > 2) return false
  const groups = parts.flatMap((p) => (p === "" ? [] : p.split(":")))
  if (groups.some((g) => g === "" || (g.length > 4 && !ipv4.test(g)))) return false
  return parts.length === 2 ? groups.length < 8 : groups.length === 8
}

export function validServer(raw: string): boolean {
  const s = raw.trim()
  if (s === "" || s.length > 255) return false
  if (ipv4.test(s) || ipv6(s)) return true
  try {
    const u = new URL(s)
    return u.protocol === "https:" && u.hostname !== "" && u.username === "" && u.password === ""
  } catch {
    return false
  }
}

export function customServers(rows: readonly string[]): string[] {
  return rows
    .map((r) => r.trim())
    .filter((r) => r !== "")
    .slice(0, MAX_CUSTOM)
}

export function customRows(custom: readonly string[]): string[] {
  const rows = [...custom]
  while (rows.length < 2) rows.push("")
  return rows.slice(0, MAX_CUSTOM)
}

export function canSaveCustom(rows: readonly string[]): boolean {
  const list = customServers(rows)
  return list.length > 0 && list.every(validServer)
}

export function withDeviceResolver(devices: Readonly<Record<string, string>>, device: string, resolver: string) {
  const next: Record<string, string> = { ...devices }
  if (resolver === "" || resolver === "default") delete next[device]
  else next[device] = resolver
  return next
}

const label = /^[a-z0-9-]+$/

export function validDomain(raw: string): boolean {
  const s = raw.trim().toLowerCase()
  if (s.length === 0 || s.length > 253) return false
  const rest = s.startsWith("*.") ? s.slice(2) : s
  return rest.split(".").every((l) => label.test(l))
}

export function addAllow(allow: readonly string[], domain: string): string[] {
  const d = domain.trim().toLowerCase()
  if (!validDomain(d) || allow.includes(d)) return [...allow]
  return [...allow, d].slice(0, MAX_ALLOW)
}

export function parseAllowList(text: string): { domains: string[]; invalid: string[] } {
  const domains: string[] = []
  const invalid: string[] = []
  for (const line of text.split(/[\s,]+/)) {
    const d = line.trim().toLowerCase()
    if (d === "") continue
    if (!validDomain(d)) invalid.push(d)
    else if (!domains.includes(d)) domains.push(d)
  }
  return { domains: domains.slice(0, MAX_ALLOW), invalid }
}

export interface LogNames {
  device: (id: string) => string
  app: (pkg: string) => string
}

export function logDetail(e: DNSLogEntry, names: LogNames): { app: string; device: string; time: string } {
  const at = Date.parse(e.time)
  return {
    app: e.package ? names.app(e.package) : t("internetp.dns.log.system"),
    device: names.device(e.device),
    time: Number.isFinite(at) ? clock(at / 1000) : "",
  }
}
