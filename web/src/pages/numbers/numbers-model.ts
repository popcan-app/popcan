import type {
  CallRoute,
  CallsOverview,
  ModelConnection,
  ModelRole,
  NumbersAccount,
  NumbersAccountInput,
  NumbersLine,
  NumbersMoney,
  NumbersOverview,
  NumbersUsage,
  SipTrunk,
  SmsThread,
  SmsThreadDetail,
} from "../../api/api.gen"
import type { MessageKey } from "../../i18n"

export type Provider = Exclude<NumbersAccount["provider"], "sip">

export const providers: readonly Provider[] = ["twilio", "telnyx", "vonage", "plivo", "zadarma"]

export type ProviderAccount = NumbersAccount & { provider: Provider }

export function isProviderAccount(a: NumbersAccount): a is ProviderAccount {
  return a.provider !== "sip"
}

export interface ProviderFields {
  account: boolean
  publicKey: boolean
  signatureSecret: boolean
}

export function fieldsOf(p: Provider): ProviderFields {
  if (p === "telnyx") return { account: false, publicKey: true, signatureSecret: false }
  return { account: true, publicKey: false, signatureSecret: p === "vonage" }
}

export interface ConnectForm {
  provider: Provider
  name: string
  account: string
  secret: string
  publicKey: string
  signatureSecret: string
}

export function emptyConnect(p: Provider, name: string): ConnectForm {
  return { provider: p, name, account: "", secret: "", publicKey: "", signatureSecret: "" }
}

export function connectProblem(
  f: ConnectForm,
  editing: boolean,
): "name" | "account" | "secret" | "publicKey" | "signatureSecret" | undefined {
  const need = fieldsOf(f.provider)
  if (!f.name.trim()) return "name"
  if (need.account && !f.account.trim()) return "account"
  if (!editing && !f.secret) return "secret"
  if (need.signatureSecret && !editing && !f.signatureSecret.trim()) return "signatureSecret"
  if (need.publicKey && !/^[A-Za-z0-9+/=_-]{32,64}$/.test(f.publicKey.trim())) return "publicKey"
  return undefined
}

export function connectInput(f: ConnectForm): NumbersAccountInput {
  const need = fieldsOf(f.provider)
  const out: NumbersAccountInput = { provider: f.provider, name: f.name.trim() }
  if (need.account) out.account = f.account.trim()
  if (need.publicKey) out.publicKey = f.publicKey.trim()
  if (need.signatureSecret && f.signatureSecret.trim()) out.signatureSecret = f.signatureSecret.trim()
  if (f.secret) out.secret = f.secret
  return out
}

export function canSms(l: Pick<NumbersLine, "caps" | "enabled" | "sms">): boolean {
  return l.enabled && l.sms && l.caps.includes("sms")
}

export function shortLabel(l: Pick<NumbersLine, "label" | "number">): string {
  const s = l.label.trim()
  if (s) return s.length > 14 ? `${s.slice(0, 13)}…` : s
  return l.number.slice(-4)
}

export function preview(t: Pick<SmsThread, "lastDir" | "lastText">, you: (text: string) => string): string {
  return t.lastDir === "out" ? you(t.lastText) : t.lastText
}

export function normalizePeer(s: string): string {
  const plus = s.trim().startsWith("+")
  const digits = s.replace(/\D/g, "")
  return digits ? (plus ? `+${digits}` : digits) : ""
}

export function validPeer(s: string): boolean {
  const n = normalizePeer(s).replace("+", "")
  return n.length >= 3 && n.length <= 15
}

export function hookURL(origin: string, path: string): string {
  return `${origin.replace(/\/+$/, "")}${path}`
}

export function hookBase(hookOrigin: string | undefined, panelOrigin: string): string {
  return hookOrigin?.trim() ? hookOrigin.trim() : panelOrigin
}

export function displayName(t: Pick<SmsThread, "name" | "peer">): string {
  return t.name?.trim() ? t.name : t.peer
}

export function formatMoney(m: NumbersMoney, locale: string): string {
  const value = m.micros / 1_000_000
  if (m.currency) {
    try {
      return new Intl.NumberFormat(locale, { style: "currency", currency: m.currency }).format(value)
    } catch {
      return `${value.toFixed(2)} ${m.currency}`
    }
  }
  return new Intl.NumberFormat(locale, { minimumFractionDigits: 2, maximumFractionDigits: 2 }).format(value)
}

/** What was spent this month in each currency: what the service says, else what Popcan has counted. */
export function monthMoney(u: Pick<NumbersUsage, "spend" | "accounts">): NumbersMoney[] {
  const byCurrency = new Map<string, number>()
  for (const a of u.accounts) {
    if (a.hasSpend)
      byCurrency.set(a.monthSpend.currency, (byCurrency.get(a.monthSpend.currency) ?? 0) + a.monthSpend.micros)
  }
  for (const m of u.spend) {
    if (!byCurrency.has(m.currency)) byCurrency.set(m.currency, m.micros)
  }
  return [...byCurrency]
    .toSorted(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0))
    .map(([currency, micros]) => ({ currency, micros }))
}

/** The first moment of the month after the one that began at this time. */
export function nextMonth(since: number): number {
  const d = new Date(since * 1000)
  return Date.UTC(d.getUTCFullYear(), d.getUTCMonth() + 1, 1) / 1000
}

export type Sending = "on" | "limit" | "price"

/** Whether SMS go out now, or what holds them. */
export function sendingNow(paused: boolean, u: Pick<NumbersUsage, "stopAtCents" | "accounts"> | undefined): Sending {
  if (paused) return "limit"
  return u && u.stopAtCents > 0 && u.accounts.some((a) => a.priceUnknown) ? "price" : "on"
}

export function centsFromInput(s: string): number | undefined {
  const v = s.trim().replace(",", ".")
  if (v === "") return 0
  if (!/^\d{1,6}(\.\d{0,2})?$/.test(v)) return undefined
  const [whole = "0", frac = ""] = v.split(".")
  return Number(whole) * 100 + Number(frac.padEnd(2, "0"))
}

export function centsToInput(cents: number): string {
  if (cents <= 0) return ""
  return `${Math.floor(cents / 100)}.${String(cents % 100).padStart(2, "0")}`
}

export function releaseMatches(typed: string, number: string): boolean {
  const a = normalizePeer(typed)
  return a !== "" && a === normalizePeer(number)
}

export function labelProblem(label: string): "nameRequired" | undefined {
  return label.trim() === "" ? "nameRequired" : undefined
}

export function priceUnknownNames(
  u: Pick<NumbersUsage, "accounts"> | undefined,
  accounts: readonly Pick<NumbersAccount, "id" | "name">[],
): string[] {
  if (!u) return []
  return u.accounts
    .filter((a) => a.priceUnknown)
    .map((a) => accounts.find((x) => x.id === a.account)?.name.trim() ?? "")
    .filter((n) => n !== "")
}

export interface LineUsageView {
  sent: number
  cost?: string
}

export function lineUsage(u: Pick<NumbersUsage, "lines"> | undefined, line: string, locale: string): LineUsageView {
  const l = u?.lines.find((x) => x.line === line)
  if (!l) return { sent: 0 }
  const cost = l.cost.length > 0 ? l.cost.map((m) => formatMoney(m, locale)).join(" · ") : undefined
  return cost ? { sent: l.sent, cost } : { sent: l.sent }
}

export function messagesFromInput(s: string): number | undefined {
  const v = s.trim()
  if (v === "") return 0
  return /^\d{1,7}$/.test(v) ? Number(v) : undefined
}

/** The limits to store: only those that were changed. undefined while the stored ones are not known or a field is wrong. */
export function limitChanges(
  stored: Pick<NumbersUsage, "stopAtCents" | "stopAtMessages"> | undefined,
  cents: string | undefined,
  messages: string | undefined,
): (readonly [string, string])[] | undefined {
  if (!stored) return undefined
  const c = cents === undefined ? stored.stopAtCents : centsFromInput(cents)
  const m = messages === undefined ? stored.stopAtMessages : messagesFromInput(messages)
  if (c === undefined || m === undefined) return undefined
  const out: (readonly [string, string])[] = []
  if (c !== stored.stopAtCents) out.push(["numbers.stopAtCents", String(c)])
  if (m !== stored.stopAtMessages) out.push(["numbers.stopAtMessages", String(m)])
  return out
}

/** Which messages a conversation shows; one that comes late may stand above the newest. */
export function shownMessages(thread: Pick<SmsThreadDetail, "messages">): string {
  return thread.messages.map((m) => m.id).join(" ")
}

/** Whether the conversation on screen is to be marked read: it is unread and shows a message that was not there before. */
export function readsNow(thread: Pick<SmsThreadDetail, "messages" | "unread">, before: string | undefined): boolean {
  return thread.unread > 0 && shownMessages(thread) !== before
}

export type Link = "on" | "connecting" | "off" | "failed"

export type Trouble =
  | NonNullable<SipTrunk["error"]>
  | "serviceAuth"
  | "serviceConnect"
  | "serviceProvider"
  | "serviceSecret"

const serviceTroubles = {
  auth: "serviceAuth",
  connect: "serviceConnect",
  provider: "serviceProvider",
  secret: "serviceSecret",
} as const satisfies Record<NonNullable<NumbersAccount["error"]>, Trouble>

export interface AccountState {
  link: Link
  trouble?: Trouble
}

export function accountState(a: NumbersAccount, trunk: SipTrunk | undefined): AccountState {
  if (isProviderAccount(a)) {
    if (a.error) return { link: "failed", trouble: serviceTroubles[a.error] }
    return { link: a.checkedAt > 0 ? "on" : "connecting" }
  }
  if (trunk?.state === "registered") return { link: "on" }
  if (trunk?.state === "registering") return { link: "connecting" }
  if (trunk?.state === "failed") return { link: "failed", trouble: trunk.error ?? "provider" }
  return { link: "off" }
}

/** The SIP account that carries the calls of a line. */
export function trunkOf(l: Pick<NumbersLine, "id" | "account">, trunks: readonly SipTrunk[]): SipTrunk | undefined {
  return trunks.find((x) => x.line === l.id) ?? trunks.find((x) => x.id === l.account)
}

export type Does = "off" | "both" | "bothPaused" | "calls" | "callsSmsOff" | "sms" | "smsPaused" | "nothing"

export function lineDoes(
  l: Pick<NumbersLine, "caps" | "enabled" | "sms">,
  route: Pick<CallRoute, "voice"> | undefined,
  paused: boolean,
): Does {
  if (!l.enabled) return "off"
  const has = l.caps.includes("sms")
  const sms = has && l.sms
  if (route?.voice) {
    if (sms) return paused ? "bothPaused" : "both"
    return has ? "callsSmsOff" : "calls"
  }
  if (!sms) return "nothing"
  return paused ? "smsPaused" : "sms"
}

export type Broken = { what: "both" } | { what: "calls" | "callsOnly" | "sms" | "smsOnly"; why: Trouble | "off" }

function whyNot(a: NumbersAccount | undefined, trunk?: SipTrunk): Trouble | "off" | undefined {
  const s = a && accountState(a, trunk)
  return s?.link === "off" ? "off" : s?.trouble
}

/** What does not get through on a line now, and why. */
export function lineBroken(
  l: NumbersLine,
  o: Pick<NumbersOverview, "accounts">,
  c: Pick<CallsOverview, "routes" | "trunks">,
): Broken | undefined {
  if (!l.enabled) return undefined
  const voice = c.routes.some((r) => r.line === l.id && r.voice)
  const hasSms = canSms(l)
  const trunk = voice ? trunkOf(l, c.trunks) : undefined
  const calls =
    trunk &&
    whyNot(
      o.accounts.find((a) => a.id === trunk.id),
      trunk,
    )
  const sms = hasSms ? whyNot(o.accounts.find((a) => a.id === l.account)) : undefined
  if (calls && sms) return { what: "both" }
  if (calls) return { what: hasSms ? "callsOnly" : "calls", why: calls }
  return sms ? { what: voice ? "smsOnly" : "sms", why: sms } : undefined
}

/** The accounts whose only purpose is the calls of this provider's numbers. */
export function trunksFor(account: string, lines: readonly NumbersLine[], trunks: readonly SipTrunk[]): SipTrunk[] {
  const mine = new Set(lines.filter((l) => l.account === account).map((l) => l.id))
  return trunks.filter((x) => x.line !== undefined && mine.has(x.line))
}

export type HookState = "set" | "late" | "none"

export function hookState(a: Pick<NumbersAccount, "hookAt" | "polls">): HookState {
  if (a.hookAt) return "set"
  return a.polls ? "late" : "none"
}

export type Listener = "off" | "home" | "key"

export interface Listening {
  who: Listener
  /** Why nothing is turned into text although the owner agreed. */
  trouble?: "none" | "moved"
  model: string
  host: string
}

export function listeningOf(mode: string | undefined, role: ModelRole | undefined): Listening {
  const model = role?.usedModel || role?.model || role?.connectionName || ""
  const host = role?.address ?? ""
  if (mode !== "local" && mode !== "any") return { who: "off", model, host }
  const none = role !== undefined && (!role.address || role.problem !== undefined)
  if (mode === "local") {
    const moved = role !== undefined && !none && !role.local
    return { who: "home", trouble: none ? "none" : moved ? "moved" : undefined, model, host }
  }
  return { who: role?.local ? "home" : "key", trouble: none ? "none" : undefined, model, host }
}

const hosts: Partial<Record<string, string>> = {
  openai: "api.openai.com",
  gemini: "generativelanguage.googleapis.com",
}

/** The host a connection sends sound to; empty when it is not known here. */
export function connectionHost(c: Pick<ModelConnection, "baseUrl" | "provider">): string {
  if (c.baseUrl) {
    try {
      return new URL(c.baseUrl).host
    } catch {
      return ""
    }
  }
  return hosts[c.provider] ?? ""
}

export const accents = [
  "primary",
  "ok",
  "warn",
  "agent",
  "danger",
  "brand",
] as const satisfies readonly NumbersLine["accent"][]

export const accountFields: Record<Provider, MessageKey | undefined> = {
  plivo: "numbersp.account.field.account.plivo",
  telnyx: undefined,
  twilio: "numbersp.account.field.account.twilio",
  vonage: "numbersp.account.field.account.vonage",
  zadarma: "numbersp.account.field.account.zadarma",
}

/** What the secret of a service is called when it is missing. */
export const secretKinds: Record<Provider, "key" | "secret" | "token"> = {
  plivo: "token",
  telnyx: "key",
  twilio: "token",
  vonage: "secret",
  zadarma: "secret",
}
