import type {
  AppExit,
  ApplyStatus,
  ExitRoute,
  ExitView,
  SafetyInput,
  SafetyView,
  TrafficToday,
} from "../../api/api.gen"
import { type MessageKey, t } from "../../i18n"
import { bytes } from "../../lib/format"

export const DIRECT = "direct"
export const BLOCK = "block"
export const DEFAULT = "default"

export type ChoiceKind = "direct" | "block" | "vpn" | "machine" | "missing" | "default"
export type ChoiceTone = "neutral" | "primary" | "agent" | "ok" | "warn" | "danger"

export interface ExitChoice {
  id: string
  label: string
  tone: ChoiceTone
  kind: ChoiceKind
}

export interface Named {
  id: string
  name: string
  kind?: string
  state?: ExitView["state"]
}

/** An exit that is another server of the owner and not a VPN. */
export const isMachine = (e: Pick<Named, "kind">): boolean => e.kind === "machine"

/** The id an exit has for a server, which has one of its own. */
export const exitOfMachine = (machine: string): string => `m-${machine.replace(/^m_/, "")}`

export const machineAway = (e: Pick<Named, "kind" | "state">): boolean => isMachine(e) && e.state === "down"

const nameOf = (e: Named): string => e.name || e.id

export function exitChoices(exits: readonly Named[], referenced: readonly string[] = []): ExitChoice[] {
  const out: ExitChoice[] = [{ id: DIRECT, label: t("internet.routing.exit.direct"), tone: "ok", kind: "direct" }]
  const known = new Set([DIRECT, BLOCK])
  for (const e of exits) {
    if (known.has(e.id)) continue
    known.add(e.id)
    out.push(
      isMachine(e)
        ? {
            id: e.id,
            label: machineAway(e) ? t("internetp.exit.away", { name: nameOf(e) }) : nameOf(e),
            tone: machineAway(e) ? "warn" : "agent",
            kind: "machine",
          }
        : { id: e.id, label: nameOf(e), tone: "primary", kind: "vpn" },
    )
  }
  for (const id of referenced) {
    if (!id || id === DEFAULT || known.has(id)) continue
    known.add(id)
    out.push({ id, label: t("internetp.exit.removed"), tone: "warn", kind: "missing" })
  }
  out.push({ id: BLOCK, label: t("internet.routing.exit.block"), tone: "danger", kind: "block" })
  return out
}

export function appChoices(exits: readonly Named[], current: string, effective: string): ExitChoice[] {
  const base = exitChoices(exits, current === DEFAULT ? [] : [current])
  const inherited = current === DEFAULT ? effective : ""
  const target = base.find((c) => c.id === inherited)?.label ?? inherited
  return [
    {
      id: DEFAULT,
      label: inherited ? t("internetp.app.defaultExit", { exit: target }) : t("internetp.app.default"),
      tone: "neutral",
      kind: "default",
    },
    ...base,
  ]
}

export function firstVpn(exits: readonly Named[]): string {
  return exits[0]?.id ?? DIRECT
}

export type CardStatus = "online" | "connecting" | "offline" | "error"

export function cardStatus(e: Pick<ExitView, "state" | "enabled" | "error">): CardStatus {
  if (!e.enabled) return "offline"
  if (e.state === "up") return "online"
  if (e.state === "connecting" || (e.state === "off" && !e.error)) return "connecting"
  return "error"
}

const downKeys: Record<string, MessageKey> = {
  handshake: "internetp.vpn.status.down",
  resolve: "internetp.vpn.status.resolve",
  bind: "internetp.vpn.status.bind",
  setup: "internetp.vpn.status.setup",
  probe: "internetp.vpn.status.probe",
}

export function ago(iso: string | undefined, nowMs: number): string | undefined {
  if (!iso) return undefined
  const at = Date.parse(iso)
  if (!Number.isFinite(at) || at <= 0) return undefined
  const s = Math.max(0, Math.round((nowMs - at) / 1000))
  if (s < 60) return t("internetp.ago.seconds", { count: s })
  if (s < 3600) return t("internetp.ago.minutes", { count: Math.floor(s / 60) })
  if (s < 86400) return t("internetp.ago.hours", { count: Math.floor(s / 3600) })
  return t("internetp.ago.days", { count: Math.floor(s / 86400) })
}

export function statusText(e: ExitView, probing = false): string {
  const status = cardStatus(e)
  if (probing) return t("internetp.vpn.status.probing")
  if (status === "offline") return t("common.state.off")
  if (status === "connecting") return t("internetp.vpn.status.connecting")
  if (status === "online")
    return e.latencyMs > 0
      ? t("internetp.vpn.status.connectedMs", { ms: e.latencyMs })
      : t("internetp.vpn.status.connected")
  const code = e.error || "handshake"
  const key = Object.hasOwn(downKeys, code) ? downKeys[code] : undefined
  return key ? t(key) : t("internetp.vpn.status.downWith", { error: code })
}

export function kindLabel(kind: string): string {
  if (kind === "wireguard") return t("internetp.vpn.kind.wireguard")
  if (kind === "openvpn") return t("internet.vpn.add.openvpn.title")
  return kind
}

export interface RouteNames {
  app: (pkg: string) => string
  rule: (id: string) => number | undefined
}

export function routeLabels(routes: readonly ExitRoute[], names: RouteNames): string[] {
  const out: string[] = []
  const seen = new Set<string>()
  const add = (s: string) => {
    if (s && !seen.has(s)) {
      seen.add(s)
      out.push(s)
    }
  }
  for (const r of routes) {
    if (r.kind === "default") add(t("internet.routing.fallback.label"))
    else if (r.kind === "rule" && r.rule) {
      const n = names.rule(r.rule)
      add(n === undefined ? r.rule : t("internetp.vpn.route.rule", { number: n }))
    } else if (r.kind === "app" && r.package) {
      add(names.app(r.package))
    }
  }
  return out
}

export type ShareTone = "primary" | "agent" | "ok" | "warn" | "brand" | "danger" | "muted"

export interface ShareItem {
  id: string
  label: string
  value: number
  tone: ShareTone
}

const vpnTones: readonly ShareTone[] = ["primary", "agent", "brand", "warn", "muted"]

export function trafficShare(today: TrafficToday | undefined, exits: readonly Named[]): ShareItem[] {
  if (!today) return []
  const names = new Map(exits.map((e) => [e.id, e.name]))
  let k = 0
  const spent = today.items.filter((it) => it.exit !== BLOCK || it.bytes > 0)
  const items = spent.map((it): ShareItem => {
    if (it.exit === DIRECT)
      return { id: it.exit, label: t("internet.routing.share.direct"), value: it.bytes, tone: "ok" }
    if (it.exit === BLOCK)
      return { id: it.exit, label: t("internet.routing.share.blocked"), value: it.bytes, tone: "danger" }
    const tone = vpnTones[k++ % vpnTones.length] ?? "primary"
    return { id: it.exit, label: names.get(it.exit) || t("internetp.exit.removed"), value: it.bytes, tone }
  })
  return items.toSorted((a, b) => b.value - a.value || a.id.localeCompare(b.id))
}

export function blockedText(today: TrafficToday | undefined): string | undefined {
  const count = today?.items.find((it) => it.exit === BLOCK)?.connections ?? 0
  return count > 0 ? t("internetp.traffic.blockedConnections", { count }) : undefined
}

export function trafficTotal(today: TrafficToday | undefined): string {
  return bytes(today?.total ?? 0)
}

export const RECONNECT: readonly number[] = [5, 10, 30, 0]

export function reconnectLabel(seconds: number): string {
  return seconds === 0
    ? t("internet.vpn.safety.reconnect.never")
    : t("internet.vpn.safety.reconnect.seconds", { seconds })
}

export function reconnectOptions(current: number): number[] {
  return RECONNECT.includes(current) ? [...RECONNECT] : [...RECONNECT, current]
}

export function reconnectValue(label: string, list: readonly number[] = RECONNECT): number | undefined {
  return list.find((s) => reconnectLabel(s) === label)
}

export function safetyInput({
  killSwitch,
  reconnect,
  version,
  vpnDns,
  lan,
  lanSubnets,
}: SafetyView): Required<SafetyInput> {
  return { killSwitch, reconnect, version, vpnDns, lan: lan ?? "auto", lanSubnets: lanSubnets ?? [] }
}

/** How many VPNs are connected. */
export function connectedCount(exits: readonly Pick<ExitView, "kind" | "state" | "enabled" | "error">[]): number {
  return exits.filter((e) => !isMachine(e) && cardStatus(e) === "online").length
}

export type Warning =
  | "no-dns-steering"
  | "routed-lookups-direct"
  | "udp-blocked-for-routed"
  | "blocklist-unavailable"
  | "exit-no-dns"

const warningKeys: Record<Warning, MessageKey> = {
  "no-dns-steering": "internetp.warn.noDnsSteering",
  "routed-lookups-direct": "internetp.warn.routedLookupsDirect",
  "udp-blocked-for-routed": "internetp.warn.udpBlockedForRouted",
  "blocklist-unavailable": "internetp.warn.blocklistUnavailable",
  "exit-no-dns": "internetp.warn.exitNoDns",
}

export function warningText(code: string): string {
  const key = warningKeys[code as Warning]
  return key ? t(key) : t("internetp.warn.unknown", { code })
}

const errorKeys: Record<string, MessageKey> = {
  sidecar: "internetp.applyError.sidecar",
  egress: "internetp.applyError.egress",
  guard: "internetp.applyError.guard",
  compile: "internetp.applyError.compile",
  blocklist: "internetp.applyError.blocklist",
  unsupported: "internetp.applyError.unsupported",
  "sidecar-state": "internetp.applyError.sidecar",
  "sidecar-stale": "internetp.applyError.sidecar",
  internal: "internetp.applyError.internal",
  "net.apps.set:partial": "internetp.applyError.partial",
  "net.state:rules": "internetp.applyError.notFollowed",
  "net.state:apps": "internetp.applyError.notFollowed",
  "net.state:default": "internetp.applyError.notFollowed",
  "net.state:newApps": "internetp.applyError.notFollowed",
  "listener:tcp": "internetp.applyError.listenerTcp",
  "listener:dns": "internetp.applyError.listenerDns",
  "listener:dns-route": "internetp.applyError.listenerDnsRoute",
  "listener:mitm": "internetp.applyError.listenerMitm",
}

export function applyErrorText(code: string): string {
  if (!code) return ""
  const key = errorKeys[code]
  return key ? t(key) : t("internetp.applyError.device", { code })
}

export interface DownloadsText {
  title: string
  why: string
  shared?: string
  fix: string
}

const DOWNLOADS = "com.android.providers.downloads"

export function downloadsText(d: ApplyStatus["downloads"], app: (target: string) => string): DownloadsText | undefined {
  if (!d) return undefined
  const title = d.state === "waiting" ? t("internetp.downloads.waitTitle") : t("internetp.downloads.refusedTitle")
  const shared = t("internetp.downloads.shared")
  const apps = d.apps.map(app).join(", ")
  switch (d.why) {
    case "apps":
      return {
        title,
        shared,
        why: t("internetp.downloads.why.apps", { apps }),
        fix: t("internetp.downloads.fix.apps", { package: DOWNLOADS }),
      }
    case "missing":
      return {
        title,
        shared,
        why: t("internetp.downloads.why.missing", { apps }),
        fix: t("internetp.downloads.fix.missing"),
      }
    case "mixed":
      return {
        title,
        shared,
        why: t("internetp.downloads.why.mixed", { apps }),
        fix: t("internetp.downloads.fix.mixed"),
      }
    case "blocked":
      return apps
        ? {
            title,
            shared,
            why: t("internetp.downloads.why.blocked", { apps }),
            fix: t("internetp.downloads.fix.blocked"),
          }
        : { title, why: t("internetp.downloads.why.all"), fix: t("internetp.downloads.fix.all") }
    default:
      return { title, why: t("internetp.downloads.why.unknown"), fix: t("internetp.downloads.fix.unknown") }
  }
}

export function appTrafficNote(
  current: Pick<AppExit, "steered" | "waits"> | undefined,
  status: Pick<ApplyStatus, "error"> | undefined,
): { error: boolean; text: string } | undefined {
  if (status?.error) return { error: true, text: applyErrorText(status.error) }
  if (current?.waits) return { error: false, text: t("internetp.servers.later") }
  return current?.steered ? { error: false, text: t("internetp.route.udpNote") } : undefined
}

export const MAX_NAME_BYTES = 80
const encoder = new TextEncoder()

export function nameTooLong(name: string): boolean {
  return encoder.encode(name.trim()).length > MAX_NAME_BYTES
}

export function fitName(name: string): string {
  let out = ""
  let size = 0
  for (const c of name) {
    size += encoder.encode(c).length
    if (size > MAX_NAME_BYTES) break
    out += c
  }
  return out
}

export const MAX_CONFIG = 16 * 1024

export async function readConfig(file: { size: number; text: () => Promise<string> }): Promise<string> {
  if (file.size > MAX_CONFIG) throw new Error(t("internetp.vpn.import.tooBig"))
  try {
    return await file.text()
  } catch {
    throw new Error(t("internetp.vpn.import.unreadable"))
  }
}

const MAX_TAGS = 8
const TAG = /^[a-z0-9][a-z0-9-]{0,31}$/

export interface ExitPlace {
  country: string
  countryOk: boolean
  tags: string[]
  tagsOk: boolean
}

export function exitPlace(country: string, tags: string): ExitPlace {
  const code = country.trim().toUpperCase()
  const list = [
    ...new Set(
      tags
        .split(/[\s,]+/)
        .map((x) => x.toLowerCase())
        .filter(Boolean),
    ),
  ].toSorted()
  return {
    country: code,
    countryOk: code === "" || /^[A-Z]{2}$/.test(code),
    tags: list,
    tagsOk: list.length <= MAX_TAGS && list.every((x) => TAG.test(x)),
  }
}
