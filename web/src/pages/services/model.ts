import type {
  McpReadyTool,
  McpService,
  McpServiceDraft,
  McpServiceInput,
  McpServiceTool,
  McpServiceToolInput,
  SkillApply,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { locale, t, tOr, type MessageKey } from "../../i18n"
import { dayTime } from "../../lib/day-time"
import { needKeys, permissionsOf } from "../skills-model"
import { settingsPath } from "../settings/map"

export const MAX_SERVICES = 50
export const MAX_KEYS = 20

export type Part = "tools" | "ask"
export type Place =
  | { kind: "list" | "new" | "build" }
  | { kind: "draft"; name: string }
  | { kind: "service"; name: string; part?: Part }

/** The end of an address in Settings. A service cannot have "~" in its name, so what is not a service starts with it or has it inside. */
export function placeOf(item: string | undefined): Place {
  if (!item) return { kind: "list" }
  if (item === "~new") return { kind: "new" }
  if (item === "~build") return { kind: "build" }
  if (item.startsWith("~draft-")) return { kind: "draft", name: item.slice("~draft-".length) }
  const [name = "", part] = item.split("~")
  return { kind: "service", name, part: part === "tools" || part === "ask" ? part : undefined }
}

const LIST = settingsPath("agents/services")
export const servicesPath = LIST
export const newPath = `${LIST}/~new`
export const buildPath = `${LIST}/~build`
export const draftPath = (name: string): string => `${LIST}/~draft-${encodeURIComponent(name)}`
export const servicePath = (name: string, part?: Part): string =>
  `${LIST}/${encodeURIComponent(name)}${part ? `~${part}` : ""}`

/** The address a program connects to: at the address of the panel, or where the panel is open when none is set. */
export const addressOf = (path: string, origin: string): string => new URL(path, origin || location.origin).href

export const slugOf = (name: string): string =>
  name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^[^a-z]+/, "")
    .slice(0, 32)
    .replace(/-+$/, "")

export type ServiceState = "ok" | "off" | "waiting" | "owner" | "fails" | "away" | "slow" | "start"

/** The change of the service's code that waits for the owner. */
export const pendingOf = (service: McpService, applies: readonly SkillApply[]): SkillApply | undefined =>
  service.file ? applies.find((a) => a.status === "pending" && a.slug === service.name) : undefined

export function stateOf(service: McpService, pending?: SkillApply): ServiceState {
  if (!service.enabled) return "off"
  if (pending || service.tools.some((tool) => tool.state === "waiting")) return "waiting"
  const { check } = service
  if (!check || check.ok || check.at === undefined) return "ok"
  if (check.class === "away" || check.class === "slow" || check.class === "owner" || check.class === "start")
    return check.class
  return "fails"
}

export const DOTS = {
  ok: "ok",
  off: "off",
  waiting: "warn",
  owner: "warn",
  fails: "error",
  away: "off",
  slow: "off",
  start: "off",
} as const satisfies Record<ServiceState, string>

const listed = (words: readonly string[]): string => new Intl.ListFormat(locale, { type: "conjunction" }).format(words)

const of = <T>(tools: readonly McpServiceTool[], pick: (tool: McpServiceTool) => readonly T[]): T[] => [
  ...new Set(tools.flatMap(pick)),
]

export const readsOf = (tools: readonly McpServiceTool[]): string =>
  listed(of(tools, (tool) => tool.reads).map((x) => t(`services.read.${x}`)))

export const sendsOf = (tools: readonly McpServiceTool[]): string =>
  listed(of(tools, (tool) => tool.sends).map((x) => t(`services.send.${x}`)))

export const canSend = (tools: readonly McpServiceTool[]): boolean =>
  tools.some((tool) => tool.sends.length > 0 || tool.sendsTo?.length)

/** The only people a service that reads what others wrote can write to. */
export function onlyTo(service: McpService): string | undefined {
  if (service.readsAndSends || !service.tools.some((tool) => tool.reads.length > 0)) return undefined
  const to = of(service.tools, (tool) => tool.sendsTo ?? [])
  return to.length > 0 ? listed(to) : undefined
}

/** One mail tool whose receiver the panel can fix. The code of a service from the workspace fixes its own. */
export const fixableSend = (service: McpService): McpServiceTool | undefined =>
  service.file ? undefined : service.tools.find((tool) => tool.ready === "mail_send")

const READY = {
  calendar_list: { title: "services.tool.calendarList", about: "services.tool.calendarListAbout", uses: "calendar" },
  calendar_save: { title: "services.tool.calendarSave", about: "services.tool.calendarSaveAbout", uses: "calendar" },
  mail_search: { title: "services.tool.mailSearch", about: "services.tool.mailSearchAbout", uses: "mail" },
  mail_read: { title: "services.tool.mailRead", about: "services.tool.mailReadAbout", uses: "mail" },
  mail_send: { title: "services.tool.mailSend", about: "services.tool.mailSendAbout", uses: "mail" },
  contacts_list: { title: "services.tool.contactsList", about: "services.tool.contactsListAbout", uses: "contacts" },
  wallet_list: { title: "services.tool.walletList", about: "services.tool.walletListAbout", uses: "wallet" },
} as const

const readyOf = (name: string | undefined) =>
  name !== undefined && Object.hasOwn(READY, name) ? READY[name as keyof typeof READY] : undefined

export function readyWords(tool: Pick<McpReadyTool, "name" | "description">): { title: string; about: string } {
  const known = readyOf(tool.name)
  return known ? { title: t(known.title), about: t(known.about) } : { title: tool.name, about: tool.description }
}

export const GROUPS = [
  { id: "calendar", tools: ["calendar_list", "calendar_save"] },
  { id: "mail", tools: ["mail_search", "mail_read", "mail_send"] },
  { id: "people", tools: ["contacts_list", "wallet_list"] },
] as const

/** The ready tools of this server in the order of the form. One the panel does not know yet comes last. */
export function grouped(
  ready: readonly McpReadyTool[],
): { id: "calendar" | "mail" | "people" | "more"; tools: McpReadyTool[] }[] {
  const known = GROUPS.map(({ id, tools }) => ({
    id,
    tools: tools.flatMap((name) => ready.find((r) => r.name === name) ?? []),
  }))
  const more = ready.filter((r) => !readyOf(r.name))
  return [...known, { id: "more" as const, tools: more }].filter((g) => g.tools.length > 0)
}

export const toolTitle = (tool: McpServiceTool): string => {
  const known = readyOf(tool.ready)
  return known ? t(known.title) : tool.name
}

export function usesOf(tool: McpServiceTool): string {
  const known = readyOf(tool.ready)
  if (known) return t(`services.uses.${known.uses}`)
  const none: string[] = []
  const { unchanged } = permissionsOf(
    { added: none, removed: none, unchanged: tool.rights.needs },
    { added: none, removed: none, unchanged: tool.rights.hosts },
  )
  return unchanged.map((p) => p.label).join(", ")
}

export interface Names {
  boxes: ReadonlyMap<string, string>
}

const FIXES = {
  calendar: "services.fix.calendar",
  mailbox: "services.fix.mailbox",
  query: "services.fix.query",
  to: "services.fix.to",
  subject: "services.fix.subject",
  favorites: "services.fix.favorites",
  kind: "services.fix.kind",
} as const

export function fixLabel(tool: string | undefined, name: string): string {
  if (tool === "mail_send" && name === "mailbox") return t("services.fix.from")
  return Object.hasOwn(FIXES, name) ? t(FIXES[name as keyof typeof FIXES]) : name
}

function fixValue(name: string, value: unknown, { boxes }: Names): string {
  if (name === "mailbox" && typeof value === "string") return boxes.get(value) ?? value
  if (name === "favorites" && value === true) return t("services.fix.favoritesOnly")
  if (name === "kind" && typeof value === "string") return tOr(`wallet.kind.${value}`, value)
  if (Array.isArray(value)) return value.map(String).join(", ")
  return typeof value === "string" ? value : JSON.stringify(value)
}

export const fixedOf = (tool: McpServiceTool, names: Names): { name: string; value: string }[] =>
  Object.entries(tool.fixed ?? {}).map(([name, value]) => ({
    name: fixLabel(tool.ready, name),
    value: fixValue(name, value, names),
  }))

export function toolLine(tool: McpServiceTool, names: Names): string {
  const uses = usesOf(tool)
  const about = tool.ready ? (uses ? t("services.row.uses", { what: lower(uses) }) : "") : tool.description
  return [about, ...fixedOf(tool, names).map((f) => t("services.row.fixed", f))].filter(Boolean).join(". ")
}

const lower = (words: string): string => words.charAt(0).toLowerCase() + words.slice(1)

/** The arguments a program gives. */
export function argsOf(tool: McpServiceTool): string[] {
  const { input } = tool
  if (typeof input !== "object" || input === null || !("properties" in input)) return []
  const { properties } = input
  return typeof properties === "object" && properties !== null ? Object.keys(properties) : []
}

/** Popcan asks the owner each time a function pays, deletes or signs in. Sending has its limit instead. */
export const asksEvery = (tool: McpServiceTool): boolean => tool.rights.risk.some((r) => r !== "sends")

const isHost = (name: string): boolean => name.includes(".") && !name.includes(":") && !Object.hasOwn(needKeys, name)

const risks = {
  pays: "services.may.pays",
  sends: "services.may.sends",
  deletes: "services.may.deletes",
  signsIn: "services.may.signsIn",
} as const satisfies Record<string, MessageKey>

/** What a tool may do now and was not accepted, in words. */
export function newWords(tool: McpServiceTool): string[] {
  const none: string[] = []
  const may = tool.new.flatMap((n) => (Object.hasOwn(risks, n) ? [t(risks[n as keyof typeof risks])] : []))
  const names = tool.new.filter((n) => n !== "mutates" && !Object.hasOwn(risks, n))
  const { added } = permissionsOf(
    { added: names.filter((n) => !isHost(n)), removed: none, unchanged: none },
    { added: names.filter(isHost), removed: none, unchanged: none },
  )
  return [...added.map((p) => p.label), ...may, ...(tool.new.includes("mutates") ? [t("services.one.changes")] : [])]
}

/** What the change of a service's code asks for. */
export function addedWords(apply: SkillApply): string[] {
  const none: string[] = []
  const names = [...new Set(apply.added.map((r) => r.name))]
  const hosts = names.flatMap((n) => (n.startsWith("host:") ? [n.slice(5)] : []))
  const needs = names.flatMap((n) => (n.startsWith("host:") ? [] : [n.startsWith("app:") ? `apps:${n.slice(4)}` : n]))
  return permissionsOf(
    { added: needs, removed: none, unchanged: none },
    { added: hosts, removed: none, unchanged: none },
  ).added.map((p) => p.label)
}

const asInput = ({ name, description, fixed, ready, function: fn }: McpServiceTool): McpServiceToolInput => ({
  name,
  description,
  fixed,
  ready,
  function: fn,
})

/** The whole service as a change sends it. The tools of a service from code stay with its code. */
export const inputOf = (service: McpService, change: Partial<McpServiceInput> = {}): McpServiceInput => ({
  title: service.title,
  description: service.description,
  enabled: service.enabled,
  limits: service.limits,
  tools: service.file ? [] : service.tools.map(asInput),
  ...change,
})

/** The service with all a tool may do now accepted, as the owner was shown it. */
export const withRights = (service: McpService, tool: McpServiceTool): McpServiceInput =>
  inputOf(service, {
    tools: service.tools.map((x) => (x.name === tool.name ? { ...asInput(x), rights: tool.asks } : asInput(x))),
  })

export const withReceiver = (service: McpService, to: string): McpServiceInput =>
  inputOf(service, {
    tools: service.tools.map((tool) =>
      tool.ready === "mail_send" ? { ...asInput(tool), fixed: { ...tool.fixed, to: [to] } } : asInput(tool),
    ),
  })

export type Values = Readonly<Record<string, Readonly<Record<string, string>>>>

/** The values of the form from a service's tools. */
export function valuesOf(service: McpService): Values {
  return Object.fromEntries(
    service.tools.flatMap((tool) =>
      tool.ready
        ? [
            [
              tool.ready,
              Object.fromEntries(
                Object.entries(tool.fixed ?? {}).map(([k, v]) => [
                  k,
                  Array.isArray(v) ? v.map(String).join(", ") : String(v),
                ]),
              ),
            ] as const,
          ]
        : [],
    ),
  )
}

export const isMail = (text: string): boolean => /^[^\s@,;]+@[^\s@,;]+\.[^\s@,;]+$/.test(text)

const receivers = (text: string): string[] =>
  text
    .split(",")
    .map((x) => x.trim())
    .filter(Boolean)

export const goodReceivers = (text: string): boolean => receivers(text).every(isMail)

/** Reading a mail follows the one mailbox fixed for the search. Without that it keeps its own. */
export const readFollows = (chosen: readonly string[], values: Values): boolean =>
  chosen.includes("mail_search") && Boolean(values["mail_search"]?.["mailbox"])

/** The tools the form asks for. */
export function chosenTools(
  chosen: readonly string[],
  values: Values,
  before: readonly McpServiceTool[] = [],
): McpServiceToolInput[] {
  const kept = before.filter((tool) => !tool.ready).map(asInput)
  const ready = chosen.map((name): McpServiceToolInput => {
    const fixed: Record<string, unknown> = {}
    for (const [key, raw] of Object.entries(values[name] ?? {})) {
      const value = raw.trim()
      if (!value || (name === "mail_read" && key === "mailbox" && readFollows(chosen, values))) continue
      fixed[key] = key === "favorites" ? true : key === "to" ? receivers(value) : value
    }
    const old = before.find((tool) => tool.ready === name)
    return {
      name: old?.name ?? name,
      ready: name,
      description: old?.description,
      fixed: Object.keys(fixed).length > 0 ? fixed : undefined,
    }
  })
  return [...kept, ...ready]
}

const READS: Readonly<Record<string, "events" | "mail" | "wallet">> = {
  calendar_list: "events",
  mail_search: "mail",
  mail_read: "mail",
  wallet_list: "wallet",
}

/** What the chosen tools would read from others while they can also write to anybody. */
export function riskOf(chosen: readonly string[], values: Values): string | undefined {
  if (!chosen.includes("mail_send") || values["mail_send"]?.["to"]?.trim()) return undefined
  const reads = [...new Set(chosen.flatMap((name) => READS[name] ?? []))]
  return reads.length > 0 ? listed(reads.map((x) => t(`services.read.${x}`))) : undefined
}

export const LIMITS = {
  perMinute: [1, 600],
  perDay: [1, 100_000],
  sendsPerDay: [0, 1000],
} as const

export function limitOf(id: keyof typeof LIMITS, text: string): number | undefined {
  const [min, max] = LIMITS[id]
  const value = /^\d+$/.test(text.trim()) ? Number(text) : Number.NaN
  return value >= min && value <= max ? value : undefined
}

export function checkLine(service: McpService, now: number): string {
  const { check } = service
  if (!service.enabled) return t("services.upkeep.paused")
  if (!check) return t("services.upkeep.none")
  const { tool } = check
  if (check.at === undefined) return t("services.upkeep.first", { tool, time: dayTime(check.next, now) })
  const time = dayTime(check.at, now)
  if (check.ok) return t("services.upkeep.ok", { tool, time })
  if (check.class === "away" || check.class === "slow" || check.class === "start" || check.class === "owner")
    return t(`services.upkeep.${check.class}`, { tool, time })
  return t("services.upkeep.failed", { tool, time })
}

export function draftTitle(draft: McpServiceDraft): string {
  return draft.title || (draft.state === "writing" ? t("services.draft.unnamed") : draft.name)
}

export function codeOf(e: unknown): string | undefined {
  if (!(e instanceof ApiError) || typeof e.body !== "object" || e.body === null || !("code" in e.body)) return undefined
  return typeof e.body.code === "string" ? e.body.code : undefined
}

export const configOf = (name: string, url: string): string =>
  JSON.stringify(
    { mcpServers: { [name]: { type: "http", url, headers: { Authorization: "Bearer YOUR-KEY" } } } },
    null,
    2,
  )
