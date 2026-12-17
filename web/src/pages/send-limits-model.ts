import type { AskLimit, SendLimits, SendLimitSet, SendUse } from "../api/api.gen"
import { t } from "../i18n"

export const CHANNELS = ["sms", "mail"] as const
export const PERIODS = ["day", "week", "month"] as const

export type Channel = (typeof CHANNELS)[number]
export type Period = (typeof PERIODS)[number]

export const MAX_SEND_LIMIT = 100_000
export const limitsPath = "/agent?tab=settings"

const settingKeys = {
  sms: { day: "approvals.smsDay", week: "approvals.smsWeek", month: "approvals.smsMonth" },
  mail: { day: "approvals.mailDay", week: "approvals.mailWeek", month: "approvals.mailMonth" },
} as const

export const limitKey = (channel: Channel, period: Period): string => settingKeys[channel][period]

/** Empty is no limit, 0 always asks. undefined is not a limit at all. */
export function parseSendLimit(text: string): string | undefined {
  const s = text.trim()
  if (s === "") return ""
  return /^\d{1,6}$/.test(s) && Number(s) <= MAX_SEND_LIMIT ? String(Number(s)) : undefined
}

export function usedText(use: SendUse | undefined, period: Period): string | undefined {
  if (!use) return undefined
  if (use.limit === 0) return t("approvals.send.always")
  return use.limit === undefined
    ? t(`approvals.send.usedFree.${period}`, { used: use.used })
    : t(`approvals.send.used.${period}`, { used: use.used, limit: use.limit })
}

export function stoppedText(l: AskLimit): string {
  if (l.limit === 0)
    return l.task && l.taskName
      ? t(`approvals.send.${l.channel}.alwaysTask`, { name: l.taskName })
      : t(`approvals.send.${l.channel}.always`)
  const use = t(`approvals.send.used.${l.period}`, { used: l.used, limit: l.limit })
  const why =
    l.task && l.taskName
      ? t(`approvals.send.${l.channel}.stoppedTask`, { name: l.taskName, use })
      : t(`approvals.send.${l.channel}.stopped`, { use })
  return l.channel === "mail" ? `${why} ${t("approvals.send.count", { count: l.count })}` : why
}

/** Where the limit that stopped a message is changed. */
export const limitPath = (l: Pick<AskLimit, "task">): string =>
  l.task ? `/tasks/${encodeURIComponent(l.task)}` : limitsPath

export type LimitsDraft = Record<Channel, Record<Period, string>>

const draftOf = (l: SendLimits | undefined): Record<Period, string> => ({
  day: l?.day?.toString() ?? "",
  week: l?.week?.toString() ?? "",
  month: l?.month?.toString() ?? "",
})

export const limitsDraft = (set: SendLimitSet | undefined): LimitsDraft => ({
  sms: draftOf(set?.sms),
  mail: draftOf(set?.mail),
})

/** undefined while a field holds something that is not a limit. */
export function limitsOf(draft: LimitsDraft): SendLimitSet | undefined {
  const out: SendLimitSet = { sms: {}, mail: {} }
  for (const channel of CHANNELS)
    for (const period of PERIODS) {
      const v = parseSendLimit(draft[channel][period])
      if (v === undefined) return undefined
      if (v !== "") out[channel][period] = Number(v)
    }
  return out
}
