import type { InboxItem } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { type MessageKey, t } from "../../i18n"
import { clock, dayOf, type Day } from "../../lib/format"

export const settingsTab = "notify"
export const settingsPath = `/settings/${settingsTab}`

export const dayLabel: Record<Day, MessageKey> = {
  today: "inbox.day.today",
  yesterday: "inbox.day.yesterday",
  earlier: "inbox.day.earlier",
}

export function metaOf(item: Pick<InboxItem, "sender" | "task" | "createdAt">, nowMs: number): string {
  const when = `${t(dayLabel[dayOf(item.createdAt, nowMs)])} ${clock(item.createdAt)}`
  return [item.sender, item.task, when].filter(Boolean).join(" · ")
}

export type DeviceFailure = "gone" | "noAction"

export function deviceFailure(kind: InboxItem["kind"], e: unknown): DeviceFailure | undefined {
  if (kind !== "notification" || !(e instanceof ApiError)) return undefined
  if (e.status === 410) return "gone"
  if (e.status === 409) return "noAction"
  return undefined
}

/** What stays in the reply box once a reply went: nothing, unless more was typed meanwhile. */
export function afterReply(typed: string, sent: string): string {
  return typed.trim() === sent ? "" : typed
}
