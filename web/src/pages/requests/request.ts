import type { PermissionItem } from "@popcan/ui"
import type { InboxItem, InboxRight, SignInView } from "../../api/api.gen"
import { answerRows, wordsAsAnswer } from "../../cards/ask-model"
import { type MessageKey, t } from "../../i18n"
import { clock, dayOf, dateTime } from "../../lib/format"
import { optionLabel } from "../automation-model"
import { permissionsOf } from "../skills-model"

export type RequestKind = "pay" | "send" | "facts" | "change" | "choose" | "form" | "signin"
export type RequestPlace = "home" | "bell" | "inbox" | "chat" | "app"
export type Outcome =
  | "answered"
  | "sending"
  | "denied"
  | "expired"
  | "elsewhere"
  | "nothing"
  | "unsent"
  | "refused"
  | "failed"

export interface Settled {
  outcome: Outcome
  text: string
  detail?: string
  /** The answer itself, where it is one */
  said?: string
  given?: readonly (readonly [string, string])[]
  leads?: { label: string; path: string }
}

export interface Letter {
  channel: "sms" | "mail"
  from: string
  to: string
  subject?: string
  text: string
}

const ROW_TEXT = 320
const ROW_FIELDS = 4
const SENDING_S = 120
const MAIL = /^From: (.*)\nTo: (.*)\nSubject: (.*)\n\n([\s\S]*)$/
const SMS = /^From ([^\n]+)$/
const PAIRS: readonly (readonly [string, string])[] = [
  ["Accept", "Discard"],
  ["Send to review", "Discard"],
  ["Keep", "Revert"],
  ["Repair", "Leave it"],
]

export const isAsk = (i: Pick<InboxItem, "kind">): boolean =>
  i.kind === "approval" || i.kind === "question" || i.kind === "signin"

export function pairOf(i: Pick<InboxItem, "options">): readonly [string, string] | undefined {
  return PAIRS.find(([yes, no]) => i.options.length === 2 && i.options[0] === yes && i.options[1] === no)
}

/** The very message a yes sends, from what the request is bound to. Nothing when it cannot be read whole. */
export function letterOf(i: Pick<InboxItem, "details" | "to" | "body" | "warning" | "payment">): Letter | undefined {
  if (!i.to || !i.details || i.payment) return undefined
  const mail = MAIL.exec(i.details)
  if (mail) return { channel: "mail", from: mail[1]!, to: mail[2]!, subject: mail[3]!, text: mail[4]! }
  const sms = SMS.exec(i.details)
  return sms && i.body ? { channel: "sms", from: sms[1]!, to: i.to, text: i.body } : undefined
}

export const recipients = (to: string): number => to.split(",").filter((part) => part.trim() !== "").length

export function kindOf(i: InboxItem): RequestKind {
  if (i.kind === "signin") return "signin"
  if (i.kind === "question") {
    if (i.fields?.length) return "form"
    return pairOf(i) ? "change" : "choose"
  }
  if (i.payment) return "pay"
  return letterOf(i) ? "send" : "facts"
}

export const amountOf = (i: Pick<InboxItem, "payment">): string | undefined =>
  i.payment?.amount && !i.payment.unknown ? `${i.payment.amount} ${i.payment.currency ?? ""}`.trim() : undefined

export function limitLines(i: Pick<InboxItem, "payment">): string[] {
  const p = i.payment
  if (!p) return []
  const money = (n: string) => `${n} ${p.limitCurrency ?? p.currency ?? ""}`.trim()
  const out: string[] = []
  if (p.limit) out.push(t("requests.pay.limit", { limit: money(p.limit) }))
  if (p.dayLimit) out.push(t("requests.pay.day", { spent: money(p.spent || "0"), limit: money(p.dayLimit) }))
  return out
}

/** What a text written under a chat answers while this waits, or nothing when it is a message like any other. */
export const typedAnswer = (i: InboxItem, said: string): string | undefined =>
  i.kind !== "question" || pairOf(i) ? undefined : wordsAsAnswer({ ...i, fields: i.fields ?? [] }, said)

/** Whether the body is somebody's own words and not Popcan's. */
export function isQuoted(i: InboxItem): boolean {
  if (!i.body || i.asker.kind === "system" || i.asker.kind === "app") return false
  if (i.kind === "question") return !pairOf(i)
  return i.payment !== undefined || (i.asker.kind === "skill" && !i.details)
}

/** Whether a row says all there is to an approval that has nothing to weigh. */
export function plainApproval(i: InboxItem): boolean {
  return (
    i.kind === "approval" &&
    !i.body.trim() &&
    !i.details &&
    !i.to &&
    !i.payment &&
    !i.limit &&
    !i.fields?.length &&
    !i.fromVisitors &&
    !i.warning &&
    !i.quote &&
    !i.calendar
  )
}

export type RowAnswer = "here" | "under" | "page"

/** How a row is answered. One tap says yes only to what the row shows whole: the amount, who gets it and the limit, or
 * the message itself. Everything else is opened first. */
export function rowAnswer(i: InboxItem): RowAnswer {
  if (plainApproval(i)) return "here"
  if (i.quote || i.fromVisitors || i.calendar || i.limit) return "page"
  switch (kindOf(i)) {
    case "pay":
      return i.warning === "pays" &&
        amountOf(i) &&
        i.payment?.to &&
        i.payment.limit &&
        !i.details &&
        i.body.length <= ROW_TEXT
        ? "here"
        : "page"
    case "send": {
      const letter = letterOf(i)
      return i.warning === "sends" && letter && letter.text.length <= ROW_TEXT ? "here" : "page"
    }
    case "choose":
    case "form":
      return !i.warning && !i.details && (i.fields?.length ?? 0) <= ROW_FIELDS && i.body.length <= ROW_TEXT
        ? "under"
        : "page"
    case "signin":
      return i.warning === "signer-changed" ? "page" : "under"
    default:
      return "page"
  }
}

export const warningOf = (i: InboxItem): string | undefined => {
  if (i.fromVisitors) return t("requests.about.visitors")
  switch (i.warning) {
    case "deletes":
      return t("requests.about.deletes")
    case "offline":
      return t("requests.about.offline")
    case "instructions":
      return t("requests.about.instructions")
    case "calendar-unread":
      return t("requests.about.calendar.unread")
    default:
      return i.calendar === "unread" ? t("requests.about.calendar.unread") : undefined
  }
}

export interface Answers {
  yes: string
  no: string
}

export function answersOf(i: InboxItem): Answers {
  const kind = kindOf(i)
  if (kind === "pay") {
    const amount = amountOf(i)
    return {
      yes: amount ? t("requests.pay.yes", { amount }) : t("requests.pay.any"),
      no: t("requests.pay.no"),
    }
  }
  if (kind === "send") {
    const count = recipients(letterOf(i)?.to ?? "")
    return {
      yes: count > 1 ? t("requests.send.people", { count }) : t("requests.send.yes"),
      no: t("requests.send.no"),
    }
  }
  if (kind === "change") {
    const [yes, no] = pairOf(i) ?? ["", ""]
    return { yes: optionLabel(yes), no: optionLabel(no) }
  }
  if (kind === "choose" || kind === "form") return { yes: t("requests.send.answer"), no: t("requests.answer.no") }
  if (kind === "signin") return { yes: t("requests.signin.yes"), no: t("requests.signin.no") }
  if (i.calendar) return { yes: t("requests.book.yes"), no: t("requests.book.no") }
  return { yes: t("requests.allow"), no: t("requests.deny") }
}

export function rightItems(rights: readonly InboxRight[] | undefined): PermissionItem[] {
  const list = [...new Set((rights ?? []).map((r) => r.name))]
  const hosts = list.flatMap((n) => (n.startsWith("host:") ? [n.slice(5)] : []))
  const needs = list.flatMap((n) => (n.startsWith("host:") ? [] : [n.startsWith("app:") ? `apps:${n.slice(4)}` : n]))
  const none = { added: [], removed: [], unchanged: [] }
  return permissionsOf({ ...none, added: needs }, { ...none, added: hosts }).added
}

const places: Record<NonNullable<InboxItem["answeredIn"]>, MessageKey> = {
  app: "requests.place.app",
  bell: "requests.place.bell",
  change: "requests.place.change",
  chat: "requests.place.chat",
  client: "requests.place.client",
  code: "requests.place.code",
  home: "requests.place.home",
  inbox: "requests.place.inbox",
  panel: "requests.place.panel",
  setting: "requests.place.setting",
  task: "requests.place.task",
  voice: "requests.place.voice",
}

export const timeOf = (unix: number, nowMs: number): string =>
  dayOf(unix, nowMs) === "today" ? clock(unix) : dateTime(unix)

const untilOf = (unix: number, nowMs: number) =>
  Math.abs(unix * 1000 - nowMs) < 43_200_000 ? clock(unix) : dateTime(unix)

export const waitsUntil = (unix: number, nowMs: number): string => t("requests.until", { time: untilOf(unix, nowMs) })

function doneText(i: InboxItem): string {
  const kind = kindOf(i)
  if (kind === "pay") {
    const amount = amountOf(i)
    return amount ? t("requests.done.paid", { amount }) : t("requests.done.paidAny")
  }
  if (kind === "signin") return t("requests.done.signedIn")
  if (i.kind === "question") return t("requests.done.answered")
  if (i.calendar) return t("requests.done.booked")
  return t(i.answer === "allow-always" ? "requests.done.always" : "requests.done.allowed")
}

/** How a request ended, or nothing while it still waits. `mine` leaves out where it was answered. */
export function settledOf(i: InboxItem, nowMs: number, mine = false): Settled | undefined {
  if (i.kind === "question" && i.status === "expired" && i.answeredIn === "change" && !i.result)
    return { outcome: "expired", text: t("requests.done.again") }
  const over = i.expiresAt !== undefined && i.expiresAt > 0 && i.expiresAt * 1000 <= nowMs
  if (i.status === "open" || (i.status === "pending" && !over)) return undefined
  if (i.status === "pending" || i.status === "expired")
    return over
      ? {
          outcome: "expired",
          text: t("requests.done.expired"),
          detail: t("requests.done.expiredAt", { time: untilOf(i.expiresAt ?? 0, nowMs) }),
        }
      : { outcome: "expired", text: t("requests.done.withdrawn"), detail: t("requests.done.withdrawnText") }
  const { result, answeredAt } = i
  const where =
    answeredAt && i.answeredIn && (!mine || i.answeredIn === "setting" || i.answeredIn === "change")
      ? t(places[i.answeredIn], { time: timeOf(answeredAt, nowMs) })
      : undefined
  if (result?.state === "nothing")
    return { outcome: "nothing", text: t("requests.done.nothing"), detail: result.reason ?? where }
  if (i.status === "denied")
    return {
      outcome: "denied",
      text: t("requests.done.denied"),
      detail: where ?? (answeredAt ? t("requests.done.deniedAt", { time: timeOf(answeredAt, nowMs) }) : undefined),
    }
  const leads = result?.thread
    ? { label: t("requests.done.openTalk"), path: `/calls/talk/${encodeURIComponent(result.thread)}` }
    : result?.mail
      ? { label: t("requests.done.openMail"), path: "/mail" }
      : undefined
  if (result?.state === "failed")
    return {
      outcome: "failed",
      text: t(i.kind === "question" ? "requests.done.answered" : "requests.done.failed"),
      detail: result.reason,
      leads,
    }
  if (kindOf(i) === "send") {
    if (result) return { outcome: "answered", text: t("requests.done.sent"), detail: where, leads }
    if (answeredAt && nowMs / 1000 - answeredAt < SENDING_S)
      return { outcome: "sending", text: t("requests.done.sending"), detail: where }
  }
  const rows = i.fields?.length ? answerRows(i.fields, i.answer ?? "") : undefined
  const given = rows?.map(
    (r) => [r.label, typeof r.value === "string" ? r.value : t(r.value ? "cards.ask.yes" : "cards.ask.no")] as const,
  )
  const answer = i.kind !== "question" ? undefined : given ? (given.length === 1 ? given[0]?.[1] : undefined) : i.answer
  const said =
    i.kind === "question" && answer && (!given || !given[0]?.[0])
      ? t("requests.done.your", { answer: pairOf(i) ? optionLabel(answer) : answer })
      : i.kind === "signin"
        ? t("requests.done.signedInText")
        : undefined
  return {
    outcome: "answered",
    text: doneText(i),
    detail: [said, where].filter(Boolean).join(" ") || undefined,
    said: answer && pairOf(i) ? optionLabel(answer) : answer,
    given: given?.filter(([label]) => label !== ""),
    leads,
  }
}

/** The state of the sign-in itself, for the page that has no Inbox item. */
export function signInSettled(v: SignInView, nowMs: number): Settled | undefined {
  if (v.status === "pending" && v.expiresAt * 1000 > nowMs) return undefined
  if (v.status === "denied") return { outcome: "denied", text: t("requests.done.denied") }
  if (v.status === "answered")
    return v.onPhone
      ? { outcome: "answered", text: t("requests.signin.phoneThanks"), detail: t("requests.signin.phoneThanksText") }
      : { outcome: "answered", text: t("requests.done.signedIn"), detail: t("requests.done.signedInText") }
  return {
    outcome: "expired",
    text: t("requests.done.expired"),
    detail: t("requests.done.expiredAt", { time: untilOf(v.expiresAt, nowMs) }),
  }
}
