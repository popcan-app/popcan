import type {
  NumbersAccount,
  NumbersAccountInput,
  NumbersLine,
  NumbersMoney,
  NumbersUsage,
  SmsThread,
  SmsThreadDetail,
} from "../api/api.gen"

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

export function monthSpend(u: Pick<NumbersUsage, "spend" | "accounts">, locale: string): string | undefined {
  const byCurrency = new Map<string, number>()
  for (const a of u.accounts) {
    if (a.hasSpend)
      byCurrency.set(a.monthSpend.currency, (byCurrency.get(a.monthSpend.currency) ?? 0) + a.monthSpend.micros)
  }
  for (const m of u.spend) {
    if (!byCurrency.has(m.currency)) byCurrency.set(m.currency, m.micros)
  }
  if (byCurrency.size === 0) return undefined
  return [...byCurrency.entries()]
    .toSorted(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0))
    .map(([currency, micros]) => formatMoney({ currency, micros }, locale))
    .join(" · ")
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

export type ReadPolicy = "nothing" | "codes" | "everything"
export type SendPolicy = "never" | "auto" | "ask" | "replies"

export function policyValue<T extends string>(value: string | undefined, allowed: readonly T[], fallback: T): T {
  return allowed.find((v) => v === value) ?? fallback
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
