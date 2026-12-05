import type { NumbersAccount, NumbersAccountInput, NumbersCall, NumbersLine, SmsThread } from "../api/api.gen"

export type Provider = NumbersAccount["provider"]

export const providers: readonly Provider[] = ["zadarma", "twilio", "telnyx"]

export interface ProviderFields {
  account: boolean
  publicKey: boolean
}

export function fieldsOf(p: Provider): ProviderFields {
  return p === "telnyx" ? { account: false, publicKey: true } : { account: true, publicKey: false }
}

export interface ConnectForm {
  provider: Provider
  name: string
  account: string
  secret: string
  publicKey: string
}

export function emptyConnect(p: Provider, name: string): ConnectForm {
  return { provider: p, name, account: "", secret: "", publicKey: "" }
}

export function connectProblem(
  f: ConnectForm,
  editing: boolean,
): "name" | "account" | "secret" | "publicKey" | undefined {
  const need = fieldsOf(f.provider)
  if (!f.name.trim()) return "name"
  if (need.account && !f.account.trim()) return "account"
  if (!editing && !f.secret) return "secret"
  if (need.publicKey && !/^[A-Za-z0-9+/=_-]{32,64}$/.test(f.publicKey.trim())) return "publicKey"
  return undefined
}

export function connectInput(f: ConnectForm): NumbersAccountInput {
  const need = fieldsOf(f.provider)
  const out: NumbersAccountInput = { provider: f.provider, name: f.name.trim() }
  if (need.account) out.account = f.account.trim()
  if (need.publicKey) out.publicKey = f.publicKey.trim()
  if (f.secret) out.secret = f.secret
  return out
}

export function canSms(l: Pick<NumbersLine, "caps" | "enabled">): boolean {
  return l.enabled && l.caps.includes("sms")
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

export type CallDirection = "incoming" | "outgoing" | "missed" | "blocked"

export function callDirection(c: Pick<NumbersCall, "direction" | "status">): CallDirection {
  if (c.direction === "out") return "outgoing"
  if (c.status === "missed" || c.status === "busy" || c.status === "failed") return "missed"
  return "incoming"
}

export function hookURL(origin: string, path: string): string {
  return `${origin.replace(/\/+$/, "")}${path}`
}
