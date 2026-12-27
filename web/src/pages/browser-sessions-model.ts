import type { BrowserSession, BrowserSessionsKeepRequest } from "../api/api.gen"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { errorText } from "../lib/act"

const DAYS = [7, 30, 90, 365]

export function nameOf(s: BrowserSession): string {
  return s.shared ? t("browsersessions.shared.name") : s.name
}

export function madeBy(s: BrowserSession): string {
  const by = s.madeBy
  if (!by) return ""
  if (by.kind === "skill") return t("browsersessions.madeBy.skill", { name: by.name || by.id })
  const name = by.name || "none"
  if (by.kind === "chat") return t("browsersessions.madeBy.chat", { name })
  if (by.kind === "task") return t("browsersessions.madeBy.task", { name })
  return t("browsersessions.madeBy.client", { name })
}

export function keepValue(s: BrowserSession): string {
  return s.keep === "days" ? String(s.days ?? 0) : s.keep
}

/** The choices of the owner, and what the session has now when it is none of them. */
export function keepOptions(s: BrowserSession): { value: string; label: string; disabled?: boolean }[] {
  const days = [...new Set(s.keep === "days" && s.days ? [...DAYS, s.days] : DAYS)].toSorted((a, b) => a - b)
  return [
    ...(s.keep === "run" ? [{ value: "run", label: t("browsersessions.keep.run"), disabled: true }] : []),
    ...days.map((count) => ({ value: String(count), label: t("browsersessions.keep.days", { count }) })),
    { value: "always", label: t("browsersessions.keep.always") },
  ]
}

export function keepRequest(value: string): BrowserSessionsKeepRequest | undefined {
  if (value === "always") return { always: true }
  const days = Number(value)
  return Number.isInteger(days) && days > 0 ? { days } : undefined
}

/** What Remove unused removes; the server decides the same way. */
export function unused(sessions: readonly BrowserSession[]): BrowserSession[] {
  return sessions.filter(
    (s) => !s.shared && !s.removing && !s.inUse && s.keep !== "always" && !s.pages.some((p) => p.shown),
  )
}

export function problem(err: unknown, name: string): string {
  const body = err instanceof ApiError ? err.body : undefined
  const code = typeof body === "object" && body !== null && "code" in body ? body.code : undefined
  switch (code) {
    case "in-use":
      return t("browsersessions.error.inUse", { name })
    case "name-taken":
      return t("browsersessions.error.nameTaken", { name })
    case "phone-off":
      return t("browsersessions.error.phone")
    case "phone-old":
      return t("browsersessions.error.old")
    case "unknown":
      return t("browsersessions.error.unknown")
  }
  return errorText(err)
}
