import type { GoogleStoreAccess } from "../api/api.gen"
import { type MessageKey, t } from "../i18n"

type Mode = GoogleStoreAccess["mode"]

const ACCOUNT = "microg:"
const MODES: readonly Mode[] = ["none", "anonymous", "manual"]

/** The one value a choice has: the way, and for an account of the phone which one. */
export function accessValue(a: Pick<GoogleStoreAccess, "mode" | "account">): string {
  return a.mode === "microg" ? ACCOUNT + (a.account ?? "") : a.mode
}

export function accessOf(value: string): { mode: Mode; account?: string } {
  if (value.startsWith(ACCOUNT)) return { mode: "microg", account: value.slice(ACCOUNT.length) }
  return { mode: MODES.find((m) => m === value) ?? "none" }
}

export interface AccessChoice {
  value: string
  label: string
  description: string
}

/** google says whether Google services are on: the accounts of the phone live there. */
export function accessChoices(a: GoogleStoreAccess, google: boolean): AccessChoice[] {
  const accounts = google ? [...new Set([...a.accounts, ...(a.mode === "microg" && a.account ? [a.account] : [])])] : []
  return [
    {
      value: "anonymous",
      label: t("apps.phone.access.anonymous"),
      description: t("apps.phone.access.anonymousText"),
    },
    ...accounts.map((email) => ({
      value: ACCOUNT + email,
      label: t("apps.phone.access.account", { email }),
      description: t("apps.phone.access.accountText"),
    })),
    { value: "manual", label: t("apps.phone.access.manual"), description: t("apps.phone.access.manualText") },
    { value: "none", label: t("apps.phone.access.none"), description: t("apps.phone.access.noneText") },
  ]
}

const FAILED: Readonly<Record<string, MessageKey>> = {
  account_required: "apps.phone.access.failed.account",
  account_unknown: "apps.phone.access.failed.account",
  consent_required: "apps.phone.access.failed.consent",
  rate_limited: "apps.phone.access.failed.limited",
  network: "apps.phone.access.failed.network",
  timeout: "apps.phone.access.failed.network",
  upstream: "apps.phone.access.failed.network",
  sign_in_failed: "apps.phone.access.failed.refused",
  sign_in_required: "apps.phone.access.failed.refused",
}

export function accessFailed(code: string): string {
  const key = Object.hasOwn(FAILED, code) ? FAILED[code] : undefined
  return key ? t(key) : t("apps.phone.access.failed.other", { code })
}
