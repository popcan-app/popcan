import type { Code, MailAccount, MailAccountInput, MailAlias, MailMessageSummary } from "../api/api.gen"

export function senderName(m: Pick<MailMessageSummary, "from">): string {
  return m.from.name || m.from.address || "?"
}

export interface AccountForm {
  name: string
  address: string
  imapHost: string
  imapPort: string
  imapSecurity: "tls" | "starttls" | "none"
  imapUser: string
  password: string
  smtpHost: string
  smtpPort: string
  smtpSecurity: "tls" | "starttls" | "none"
  smtpUser: string
  smtpPassword: string
  displayName: string
}

export function emptyForm(): AccountForm {
  return {
    name: "",
    address: "",
    imapHost: "",
    imapPort: "993",
    imapSecurity: "tls",
    imapUser: "",
    password: "",
    smtpHost: "",
    smtpPort: "465",
    smtpSecurity: "tls",
    smtpUser: "",
    smtpPassword: "",
    displayName: "",
  }
}

export function formOf(a: MailAccount): AccountForm {
  const f = emptyForm()
  return {
    ...f,
    name: a.name,
    address: a.address,
    imapHost: a.imap?.host ?? "",
    imapPort: String(a.imap?.port ?? f.imapPort),
    imapSecurity: a.imap?.security ?? f.imapSecurity,
    imapUser: a.imap?.username ?? "",
    smtpHost: a.smtp?.host ?? "",
    smtpPort: String(a.smtp?.port ?? f.smtpPort),
    smtpSecurity: a.smtp?.security ?? f.smtpSecurity,
    smtpUser: a.smtp?.username ?? "",
    displayName: a.displayName,
  }
}

function port(s: string): number {
  const n = Number.parseInt(s, 10)
  return Number.isFinite(n) ? n : 0
}

export function inputOf(f: AccountForm, enabled?: boolean): MailAccountInput {
  const username = f.imapUser.trim() || f.address.trim()
  const input: MailAccountInput = {
    name: f.name.trim(),
    address: f.address.trim(),
    displayName: f.displayName.trim(),
    imap: { host: f.imapHost.trim(), port: port(f.imapPort), security: f.imapSecurity, username },
  }
  if (enabled !== undefined) input.enabled = enabled
  if (f.password) input.password = f.password
  if (f.smtpHost.trim()) {
    input.smtp = {
      host: f.smtpHost.trim(),
      port: port(f.smtpPort),
      security: f.smtpSecurity,
      username: f.smtpUser.trim() || username,
    }
    if (f.smtpPassword) input.smtpPassword = f.smtpPassword
  }
  return input
}

export function formProblem(f: AccountForm, editing: boolean): "name" | "address" | "imap" | "password" | undefined {
  if (!f.name.trim()) return "name"
  if (!/^[^\s@<>"]+@[^\s@<>"]+$/.test(f.address.trim())) return "address"
  if (!f.imapHost.trim() || port(f.imapPort) < 1 || port(f.imapPort) > 65535) return "imap"
  if (!editing && !f.password) return "password"
  return undefined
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

export function senderBlockValue(address: string, wholeDomain: boolean): string {
  const a = address.trim().toLowerCase()
  if (!wholeDomain) return a
  const at = a.lastIndexOf("@")
  return at >= 0 ? `@${a.slice(at + 1)}` : a
}
