import type { Code, MailAccount, MailAccountInput, MailAlias, MailMessage, MailMessageSummary } from "../api/api.gen"

export type Box =
  | { kind: "all" }
  | { kind: "account"; id: string }
  | { kind: "folder"; folder: "archive" | "sent" | "trash" }
  | { kind: "codes" }
  | { kind: "alias"; id: string }

export const folderBoxes = ["archive", "sent", "trash"] as const

export function boxId(b: Box): string {
  if (b.kind === "account") return `acc:${b.id}`
  if (b.kind === "folder") return `f:${b.folder}`
  if (b.kind === "alias") return `al:${b.id}`
  return b.kind
}

export function parseBox(id: string): Box {
  if (id === "codes") return { kind: "codes" }
  if (id.startsWith("acc:") && id.length > 4) return { kind: "account", id: id.slice(4) }
  if (id.startsWith("al:") && id.length > 3) return { kind: "alias", id: id.slice(3) }
  const f = id.slice(2)
  if (id.startsWith("f:") && (folderBoxes as readonly string[]).includes(f)) {
    return { kind: "folder", folder: f as (typeof folderBoxes)[number] }
  }
  return { kind: "all" }
}

export function listParams(b: Box, q: string) {
  const query = q.trim()
  if (b.kind === "codes") return { folder: "inbox" as const, codes: true, q: query }
  if (b.kind === "account") return { folder: "inbox" as const, account: b.id, q: query }
  if (b.kind === "folder") return { folder: b.folder, q: query }
  if (b.kind === "alias") return { folder: "all" as const, alias: b.id, q: query }
  return { folder: "inbox" as const, q: query }
}

export function senderName(m: Pick<MailMessageSummary, "from">): string {
  return m.from.name || m.from.address || "?"
}

export function replySubject(subject: string): string {
  return /^re:/i.test(subject.trim()) ? subject.trim() : `Re: ${subject.trim()}`
}

export function replyTarget(m: Pick<MailMessage, "replyTo" | "from">): string {
  return m.replyTo || m.from.address
}

export function quote(m: Pick<MailMessage, "body">, maxLines = 40): string {
  const lines = m.body.split("\n").slice(0, maxLines)
  return lines.map((l) => `> ${l}`).join("\n")
}

export function sendFrom(accounts: readonly MailAccount[], preferred?: string): MailAccount | undefined {
  const can = accounts.filter((a) => a.canSend && a.enabled)
  return can.find((a) => a.id === preferred) ?? can[0]
}

export function splitAddresses(s: string): string[] {
  return s
    .split(/[,;\s]+/)
    .map((x) => x.trim())
    .filter(Boolean)
}

export interface AccountForm {
  kind: "imap" | "webhook"
  name: string
  address: string
  imapHost: string
  imapPort: string
  imapSecurity: "tls" | "starttls" | "none"
  imapUser: string
  imapFolder: string
  password: string
  smtpHost: string
  smtpPort: string
  smtpSecurity: "tls" | "starttls" | "none"
  smtpUser: string
  smtpPassword: string
  hookProvider: "raw" | "mailgun" | "sendgrid" | "postmark" | "mailjet" | "brevo"
  signingKey: string
  displayName: string
  signature: string
}

export function emptyForm(): AccountForm {
  return {
    kind: "imap",
    name: "",
    address: "",
    imapHost: "",
    imapPort: "993",
    imapSecurity: "tls",
    imapUser: "",
    imapFolder: "",
    password: "",
    smtpHost: "",
    smtpPort: "465",
    smtpSecurity: "tls",
    smtpUser: "",
    smtpPassword: "",
    hookProvider: "raw",
    signingKey: "",
    displayName: "",
    signature: "",
  }
}

export function formOf(a: MailAccount): AccountForm {
  const f = emptyForm()
  return {
    ...f,
    kind: a.kind,
    name: a.name,
    address: a.address,
    imapHost: a.imap?.host ?? "",
    imapPort: String(a.imap?.port ?? f.imapPort),
    imapSecurity: a.imap?.security ?? f.imapSecurity,
    imapUser: a.imap?.username ?? "",
    imapFolder: a.imap?.folder ?? "",
    smtpHost: a.smtp?.host ?? "",
    smtpPort: String(a.smtp?.port ?? f.smtpPort),
    smtpSecurity: a.smtp?.security ?? f.smtpSecurity,
    smtpUser: a.smtp?.username ?? "",
    hookProvider: a.hook?.provider ?? f.hookProvider,
    displayName: a.displayName,
    signature: a.signature,
  }
}

function port(s: string): number {
  const n = Number.parseInt(s, 10)
  return Number.isFinite(n) ? n : 0
}

export function inputOf(f: AccountForm, enabled?: boolean): MailAccountInput {
  const input: MailAccountInput = {
    kind: f.kind,
    name: f.name.trim(),
    address: f.address.trim(),
    displayName: f.displayName.trim(),
    signature: f.signature,
  }
  if (enabled !== undefined) input.enabled = enabled
  if (f.kind === "imap") {
    input.imap = {
      host: f.imapHost.trim(),
      port: port(f.imapPort),
      security: f.imapSecurity,
      username: f.imapUser.trim() || f.address.trim(),
      folder: f.imapFolder.trim() || undefined,
    }
    if (f.password) input.password = f.password
  } else {
    input.hookProvider = f.hookProvider
    if (f.signingKey) input.signingKey = f.signingKey
  }
  if (f.smtpHost.trim()) {
    input.smtp = {
      host: f.smtpHost.trim(),
      port: port(f.smtpPort),
      security: f.smtpSecurity,
      username: f.smtpUser.trim() || (f.kind === "imap" ? input.imap?.username : undefined),
    }
    if (f.smtpPassword) input.smtpPassword = f.smtpPassword
  }
  return input
}

export function formProblem(
  f: AccountForm,
  editing: boolean,
): "name" | "address" | "imap" | "password" | "key" | undefined {
  if (!f.name.trim()) return "name"
  if (!/^[^\s@<>"]+@[^\s@<>"]+$/.test(f.address.trim())) return "address"
  if (f.kind === "imap") {
    if (!f.imapHost.trim() || port(f.imapPort) < 1 || port(f.imapPort) > 65535) return "imap"
    if (!editing && !f.password) return "password"
  }
  if (f.kind === "webhook" && f.hookProvider === "mailgun" && !editing && !f.signingKey) return "key"
  return undefined
}

export const providers = ["raw", "mailgun", "sendgrid", "postmark", "mailjet", "brevo"] as const

export const quickReplies = [
  "inbox.mail.reply.quick.thanks",
  "inbox.mail.reply.quick.move",
  "inbox.mail.reply.quick.cancel",
] as const

export function quickReplyBody(text: string, m: Pick<MailMessage, "body">): string {
  return `${text}\n\n${quote(m)}`
}

export function filterAliases(list: readonly MailAlias[], query: string): MailAlias[] {
  const q = query.trim().toLowerCase()
  if (!q) return [...list]
  return list.filter((a) => `${a.address} ${a.site} ${a.note}`.toLowerCase().includes(q))
}

export function aliasPurpose(a: Pick<MailAlias, "site" | "note">): string {
  return a.site || a.note
}

export function codeFor(codes: readonly Code[], messageId: string): Code | undefined {
  return codes.find((c) => c.source === "mail" && c.ref === messageId)
}

export function remaining(c: Pick<Code, "expiresAt">, nowMs: number): number {
  return Math.max(0, Math.floor(c.expiresAt - nowMs / 1000))
}

export function parseIdList(s: string): string[] {
  return s
    .split(",")
    .map((x) => x.trim())
    .filter(Boolean)
}

export function toggleId(list: readonly string[], id: string, on: boolean): string {
  const set = list.filter((x) => x !== id)
  if (on) set.push(id)
  return set.join(",")
}

export function normalizeDomains(s: string): string {
  const seen: string[] = []
  for (const raw of s.split(/[\s,;]+/)) {
    const d = raw.trim().toLowerCase().replace(/^@/, "")
    if (d && /^[a-z0-9-]+(\.[a-z0-9-]+)+$/.test(d) && !seen.includes(d)) seen.push(d)
  }
  return seen.slice(0, 10).join(", ")
}

export function sameList(a: readonly string[], b: readonly string[]): boolean {
  return a.length === b.length && a.every((x, i) => x === b[i])
}

export function senderBlockValue(address: string, wholeDomain: boolean): string {
  const a = address.trim().toLowerCase()
  if (!wholeDomain) return a
  const at = a.lastIndexOf("@")
  return at >= 0 ? `@${a.slice(at + 1)}` : a
}
