import type {
  AliasStatus,
  Code,
  MailAccount,
  MailAccountInput,
  MailMessageSummary,
  MailServerConfig,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t, type MessageKey } from "../../i18n"
import { dayOf, type Day } from "../../lib/format"

export function senderName(m: Pick<MailMessageSummary, "from">): string {
  return m.from.name || m.from.address || "?"
}

/** The short code of an answer that refused something */
export function codeOf(e: unknown): unknown {
  const body = e instanceof ApiError ? e.body : undefined
  return typeof body === "object" && body !== null && "code" in body ? body.code : undefined
}

export interface ServerForm {
  host: string
  port: string
  security: MailServerConfig["security"]
  user: string
}

export interface MailboxForm {
  name: string
  address: string
  password: string
  /** Missing while the server is the one guessed from the address */
  incoming?: ServerForm
  sending: boolean
  outgoing?: ServerForm
  sendPassword: string
  sentName: string
  agents?: boolean
}

export const emptyForm = (): MailboxForm => ({
  name: "",
  address: "",
  password: "",
  sending: false,
  sendPassword: "",
  sentName: "",
})

const serverOf = (s: MailServerConfig, usual: string): ServerForm => ({
  host: s.host,
  port: String(s.port),
  security: s.security,
  user: s.username === usual ? "" : (s.username ?? ""),
})

export function formOf(a: MailAccount): MailboxForm {
  return {
    ...emptyForm(),
    name: a.name,
    address: a.address,
    incoming: a.imap ? serverOf(a.imap, a.address) : undefined,
    sending: a.smtp !== undefined,
    outgoing: a.smtp ? serverOf(a.smtp, a.imap?.username ?? a.address) : undefined,
    sentName: a.displayName,
  }
}

const domainOf = (address: string): string => address.trim().split("@")[1] ?? ""

function guessed(kind: "imap" | "smtp", address: string): ServerForm {
  const domain = domainOf(address)
  return {
    host: domain ? `${kind}.${domain}` : "",
    port: kind === "imap" ? "993" : "465",
    security: "tls",
    user: "",
  }
}

export const incomingOf = (f: MailboxForm): ServerForm => f.incoming ?? guessed("imap", f.address)
export const outgoingOf = (f: MailboxForm): ServerForm => f.outgoing ?? guessed("smtp", f.address)

function port(s: string): number {
  const n = Number.parseInt(s, 10)
  return Number.isFinite(n) ? n : 0
}

const configOf = (s: ServerForm, username: string): MailServerConfig => ({
  host: s.host.trim(),
  port: port(s.port),
  security: s.security,
  username: s.user.trim() || username,
})

export function inputOf(f: MailboxForm, enabled?: boolean): MailAccountInput {
  const address = f.address.trim()
  const imap = configOf(incomingOf(f), address)
  const input: MailAccountInput = {
    name: f.name.trim() || (address.split("@")[0] ?? address),
    address,
    displayName: f.sentName.trim(),
    imap,
  }
  if (enabled !== undefined) input.enabled = enabled
  if (f.agents !== undefined) input.agents = f.agents
  if (f.password) input.password = f.password
  if (f.sending) {
    input.smtp = configOf(outgoingOf(f), imap.username ?? address)
    if (f.sendPassword) input.smtpPassword = f.sendPassword
  }
  return input
}

export type FormProblem = "address" | "password" | "host" | "sendHost" | "agents"

const isAddress = (text: string) => /^[^\s@<>"]+@[^\s@<>"]+$/.test(text.trim())
const badServer = (s: ServerForm) => !s.host.trim() || port(s.port) < 1 || port(s.port) > 65535

/** What the form lacks. A new mailbox is asked about agents too, and there is no answer until the owner gives one. */
export function formProblem(f: MailboxForm, needs: { password: boolean; agents: boolean }): FormProblem | undefined {
  if (!isAddress(f.address)) return "address"
  if (needs.password && !f.password) return "password"
  if (badServer(incomingOf(f))) return "host"
  if (f.sending && badServer(outgoingOf(f))) return "sendHost"
  if (needs.agents && f.agents === undefined) return "agents"
  return undefined
}

/** These mailboxes open only through a sign-in page of their provider. */
export const needsSignInPage = (address: string): boolean => /@(outlook|hotmail|live|msn)\./i.test(address)

export type BoxProblem = NonNullable<MailAccount["error"]>

export const BOX_PROBLEMS: Record<
  BoxProblem,
  { title: MessageKey; text: MessageKey; action: MessageKey; edit: boolean }
> = {
  auth: {
    title: "mailp.box.auth.title",
    text: "mailp.box.auth.text",
    action: "mailp.box.enterPassword",
    edit: true,
  },
  connect: {
    title: "mailp.box.connect.title",
    text: "mailp.box.connect.text",
    action: "mailp.box.check",
    edit: false,
  },
  server: { title: "mailp.box.server.title", text: "mailp.box.server.text", action: "mailp.box.check", edit: false },
  secret: {
    title: "mailp.box.secret.title",
    text: "mailp.box.secret.text",
    action: "mailp.box.enterPassword",
    edit: true,
  },
  invalid: {
    title: "mailp.box.invalid.title",
    text: "mailp.box.invalid.text",
    action: "mailp.box.complete",
    edit: true,
  },
  storage: {
    title: "mailp.box.storage.title",
    text: "mailp.box.storage.text",
    action: "mailp.box.check",
    edit: false,
  },
}

/** Why a mailbox did not open when it was tried */
export function boxProblem(e: unknown): BoxProblem | undefined {
  const code = codeOf(e)
  return typeof code === "string" && Object.hasOwn(BOX_PROBLEMS, code) ? (code as BoxProblem) : undefined
}

export const ALIAS_NAMES = { simplelogin: "SimpleLogin", addy: "addy.io" } as const
export type AliasServiceId = keyof typeof ALIAS_NAMES
export type AliasProblem = NonNullable<AliasStatus["problem"]>

const ALIAS_PROBLEMS = ["key", "refused", "limit", "domain", "unreachable"] as const

export function aliasProblem(e: unknown): AliasProblem {
  const code = codeOf(e)
  return ALIAS_PROBLEMS.find((x) => x === code) ?? "service"
}

export function codeFor(codes: readonly Code[], messageId: string): Code | undefined {
  return codes.find((c) => c.source === "mail" && c.ref === messageId)
}

export function remaining(c: Pick<Code, "expiresAt">, nowMs: number): number {
  return Math.max(0, Math.floor(c.expiresAt - nowMs / 1000))
}

export const countdown = (seconds: number): string =>
  `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`

export function codeSource(c: Code): string {
  const from = c.sender || c.app
  if (!from) return t(c.source === "sms" ? "mailp.codes.text" : "mailp.codes.app")
  return t(c.source === "sms" ? "mailp.codes.textFrom" : "mailp.codes.appFrom", { from })
}

export type Seen = "every" | "none" | "some"

export function seenBy(accounts: readonly Pick<MailAccount, "agents">[]): Seen {
  const yes = accounts.filter((a) => a.agents === "yes").length
  if (yes === 0) return "none"
  return yes === accounts.length ? "every" : "some"
}

export function shownToAgents(accounts: readonly Pick<MailAccount, "id" | "agents">[]): string[] {
  return accounts.filter((a) => a.agents === "yes").map((a) => a.id)
}

export function toggleId(list: readonly string[], id: string, on: boolean): string[] {
  const set = list.filter((x) => x !== id)
  if (on) set.push(id)
  return set
}

export function byDay<T extends { at: number }>(list: readonly T[], now: number): { day: Day; mails: T[] }[] {
  const out: { day: Day; mails: T[] }[] = []
  for (const m of list) {
    const day = dayOf(m.at, now)
    const last = out.at(-1)
    if (last?.day === day) last.mails.push(m)
    else out.push({ day, mails: [m] })
  }
  return out
}

/** The newest answer first, then what was loaded before it. */
export function merged<T extends { id: string }>(fresh: readonly T[], kept: readonly T[]): T[] {
  const ids = new Set(fresh.map((m) => m.id))
  return [...fresh, ...kept.filter((m) => !ids.has(m.id))]
}

/** Where a found word stands, so that a long line shows it. */
export function around(text: string, find: string): string {
  const at = find ? text.toLowerCase().indexOf(find.toLowerCase()) : -1
  return at > 24 ? `… ${text.slice(at - 16)}` : text
}
