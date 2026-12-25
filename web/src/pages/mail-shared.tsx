import { Mail, Search, Shield, TriangleExclamationPoint } from "lucide-react"
import type { MailAccount } from "../api/api.gen"
import { t } from "../i18n"

export const searchIcon = <Search aria-hidden />
export const warnIcon = <TriangleExclamationPoint />
export const mailIcon = <Mail />
export const shieldIcon = <Shield />

export function kindLabel(a: MailAccount): string {
  return a.canSend ? t("mailp.account.kind.imapSmtp") : t("mailp.account.kind.imap")
}

export function accountError(a: MailAccount): string | undefined {
  return a.error ? t(`mailp.account.error.${a.error}`) : undefined
}
