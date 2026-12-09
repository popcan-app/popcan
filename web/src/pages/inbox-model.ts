import type { InboxItem } from "../api/api.gen"
import { type MessageKey, t } from "../i18n"
import { clock, dayOf, type Day } from "../lib/format"

export const settingsTab = "notify"
export const settingsPath = `/settings/${settingsTab}`

export const dayLabel: Record<Day, MessageKey> = {
  today: "inbox.day.today",
  yesterday: "inbox.day.yesterday",
  earlier: "inbox.day.earlier",
}

export function metaOf(item: Pick<InboxItem, "sender" | "task" | "device" | "createdAt">, nowMs: number): string {
  const when = `${t(dayLabel[dayOf(item.createdAt, nowMs)])} ${clock(item.createdAt)}`
  return [item.sender, item.task, item.device, when].filter(Boolean).join(" · ")
}
