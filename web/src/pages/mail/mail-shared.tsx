import { Mail, Search, TriangleExclamationPoint } from "lucide-react"
import type { MailAccount } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"

export const searchIcon = <Search aria-hidden />
export const warnIcon = <TriangleExclamationPoint />
export const mailIcon = <Mail />

export function kindLabel(a: MailAccount): string {
  return a.canSend ? t("mailp.account.kind.imapSmtp") : t("mailp.account.kind.imap")
}

export function accountError(a: MailAccount): string | undefined {
  return a.error ? t(`mailp.account.error.${a.error}`) : undefined
}

/** The short code of an answer that refused something */
export function codeOf(e: unknown): unknown {
  const body = e instanceof ApiError ? e.body : undefined
  return typeof body === "object" && body !== null && "code" in body ? body.code : undefined
}

/** Why a mailbox did not open when it was saved, in the words its card has */
export function checkError(e: unknown): string | undefined {
  const code = codeOf(e)
  const known = (["auth", "connect", "server", "secret", "invalid"] as const).find((x) => x === code)
  return known && t(`mailp.account.error.${known}`)
}
