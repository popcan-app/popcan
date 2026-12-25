import type {
  CallRecord,
  CallWait,
  ConversationDetail,
  ConversationEvent,
  ConversationRow,
  NumbersLine,
} from "../../api/api.gen"
import { locale, t, type MessageKey } from "../../i18n"
import type { Call } from "../../lib/call-wire"
import { clock, dayOf, shortDate } from "../../lib/format"
import { normalizePeer } from "../numbers/numbers-model"
import { dialRefusal } from "./calls-model"

export const filters = ["all", "unread", "missed", "voicemail", "task", "blocked"] as const
export type Filter = (typeof filters)[number]
export const shortFilters: readonly Filter[] = ["all", "unread", "missed", "voicemail"]

export const HIDDEN = "anonymous"

export type CallKind = "in" | "out" | "missed" | "voicemail" | "blocked" | "failed" | "number" | "voice"

export function kindOf(
  c: Pick<CallRecord, "direction" | "status" | "blocked" | "blockedReason" | "media" | "waited" | "reason">,
): CallKind {
  if (c.direction === "out") return c.status === "failed" || dialRefusal(c) ? "failed" : "out"
  if (c.blockedReason || c.status === "blocked") return "blocked"
  if (c.waited) return c.status === "missed" ? "number" : "voice"
  if (c.status === "voicemail" || c.media?.kind === "voicemail") return "voicemail"
  if (c.status === "missed" || c.status === "busy" || c.status === "failed") return "missed"
  return "in"
}

type Talk = Pick<ConversationRow, "peer" | "name">

export const talkName = (c: Talk): string =>
  c.peer === HIDDEN ? t("callsp.recent.hidden") : c.name?.trim() ? c.name : c.peer

/** What the avatar shows letters of: nothing for a number without a name. */
export const avatarName = (c: Talk): string => (c.peer === HIDDEN ? "" : (c.name?.trim() ?? ""))

const cleaned = (peer: string) => normalizePeer(peer) || peer

export const samePeer = (a: string, b: string): boolean => cleaned(a) === cleaned(b)

export const isExtension = (line: Pick<NumbersLine, "number"> | undefined): boolean =>
  line?.number.includes("@") === true

export interface RowText {
  icon?: CallKind | "alert" | "put-aside"
  alarm: boolean
  text: string
}

/** The second line of a row in the list. */
export function rowText(row: Pick<ConversationRow, "lure" | "event">, plain: boolean): RowText {
  const { sms, call } = row.event
  if (row.lure && plain) return { icon: "alert", alarm: true, text: t("callsp.preview.lure") }
  if (sms) {
    if (sms.blocked === "spam") return { icon: "put-aside", alarm: false, text: t("callsp.preview.spam") }
    if (!sms.text) return { alarm: false, text: t("callsp.preview.code") }
    if (sms.status) return { icon: "alert", alarm: true, text: t(`callsp.preview.${sms.status}`, { text: sms.text }) }
    const text = sms.direction === "out" ? t("callsp.preview.you", { text: sms.text }) : sms.text
    return { icon: sms.blocked ? "put-aside" : undefined, alarm: false, text }
  }
  if (!call) return { alarm: false, text: "" }
  const kind = kindOf(call)
  const alarm = kind === "missed" || kind === "failed"
  if (call.blockedReason === "spam") return { icon: kind, alarm, text: t("callsp.preview.spam") }
  const said = call.transcript?.excerpt
  if (said && (kind === "voicemail" || !plain)) return { icon: kind, alarm, text: said }
  return { icon: kind, alarm, text: t(`callsp.kind.${kind}`) }
}

const weekday = new Intl.DateTimeFormat(locale, { weekday: "short" })
const wholeDay = new Intl.DateTimeFormat(locale, { weekday: "long", day: "numeric", month: "long" })
const otherYear = new Intl.DateTimeFormat(locale, { weekday: "long", day: "numeric", month: "long", year: "numeric" })

const WEEK_MS = 6 * 86_400_000

/** When an event was, short enough for a row. */
export function rowTime(at: number, now: number): string {
  const day = dayOf(at, now)
  if (day === "today") return clock(at)
  if (day === "yesterday") return t("callsp.talk.yesterday")
  return now - at * 1000 < WEEK_MS ? weekday.format(new Date(at * 1000)) : shortDate(at)
}

export function dayLabel(at: number, now: number): string {
  const day = dayOf(at, now)
  if (day === "today") return t("callsp.talk.today")
  if (day === "yesterday") return t("callsp.talk.yesterday")
  const date = new Date(at * 1000)
  return (date.getFullYear() === new Date(now).getFullYear() ? wholeDay : otherYear).format(date)
}

export interface EventDay {
  id: string
  label: string
  events: ConversationEvent[]
}

export function byDay(events: readonly ConversationEvent[], now: number): EventDay[] {
  const days: EventDay[] = []
  for (const e of events) {
    const id = new Date(e.at * 1000).toDateString()
    const last = days.at(-1)
    if (last?.id === id) last.events.push(e)
    else days.push({ id, label: dayLabel(e.at, now), events: [e] })
  }
  return days
}

export interface Pages {
  events: ConversationEvent[]
  older?: string
  newer?: string
}

type Page = Pick<ConversationDetail, "events" | "older" | "newer">

/** What is shown once a page was read again: what stands around it stays, what is gone from the middle of it goes. */
export function refreshed(shown: Pages | undefined, page: Page): Pages {
  const first = page.events[0]
  const last = page.events.at(-1)
  if (!shown || !first || !last) return { events: page.events, older: page.older, newer: page.newer }
  const inPage = new Set(page.events.map((e) => e.id))
  const rest = shown.events.filter((e) => !inPage.has(e.id))
  const from = shown.events.findIndex((e) => e.id === first.id)
  const to = shown.events.findIndex((e) => e.id === last.id)
  const index = new Map(shown.events.map((e, i) => [e.id, i]))
  const before = page.older ? rest.filter((e) => (from >= 0 ? index.get(e.id)! < from : e.at <= first.at)) : []
  const after = page.newer ? rest.filter((e) => (to >= 0 ? index.get(e.id)! > to : e.at > last.at)) : []
  return {
    events: [...before, ...page.events, ...after],
    older: before.length > 0 ? shown.older : page.older,
    newer: after.length > 0 ? shown.newer : page.newer,
  }
}

export function withOlder(shown: Pages, page: Page): Pages {
  const known = new Set(shown.events.map((e) => e.id))
  return { ...shown, events: [...page.events.filter((e) => !known.has(e.id)), ...shown.events], older: page.older }
}

export function withNewer(shown: Pages, page: Page): Pages {
  const known = new Set(shown.events.map((e) => e.id))
  return { ...shown, events: [...shown.events, ...page.events.filter((e) => !known.has(e.id))], newer: page.newer }
}

/** What a call has under its name, apart from what a link or a warning says. */
export function callDetail(c: CallRecord): string | undefined {
  const kind = kindOf(c)
  if (c.blockedReason === "spam") return t("callsp.talk.note.spam")
  if (kind === "blocked") return t("callsp.talk.note.blocked")
  if (c.status === "ringing" || c.status === "answered") return t("callsp.talk.note.now")
  if (kind === "number") return t("callsp.talk.note.number")
  if (kind === "voice") return t("callsp.talk.note.voice")
  const refusal = dialRefusal(c)
  if (refusal) return t(`callsp.dock.ended.${refusal}`)
  if (c.direction === "out") {
    if (c.reason === "cancelled") return t("callsp.talk.note.cancelled")
    if (c.reason === "rejected") return t("callsp.dock.ended.rejected")
    if (c.reason === "busy" || c.status === "busy") return t("callsp.dock.ended.busy")
    if (c.reason === "unanswered" || c.status === "missed") return t("callsp.dock.ended.unanswered")
    return undefined
  }
  if (c.reason === "declined") return t("callsp.talk.note.declined")
  if (c.handledBy === "agent") return t("callsp.talk.note.agent")
  if (kind === "missed" && c.reason === "cancelled") return t("callsp.talk.note.hungUp")
  if (kind === "missed" && c.reason === "unanswered") return t("callsp.talk.note.rangOut")
  if (kind === "in" && c.handledBy === "panel" && !c.media) return t("callsp.talk.note.answered")
  return undefined
}

/** Digits of a caller whose number may be the code. */
export const codeOf = (c: CallRecord): string | undefined =>
  kindOf(c) === "number" && c.peer !== HIDDEN ? c.peer : undefined

export type WaitPhase =
  | "sent"
  | "ringing"
  | "listening"
  | "in"
  | "taken"
  | "over"
  | "none"
  | "number"
  | "maybe"
  | "hidden"
  | "ended"
  | "waiting"

export interface WaitView {
  phase: WaitPhase
  /** Seconds until the wait ends by itself. */
  left: number
  live?: CallWait["calls"][number]
  /** The number that is the code, or may be it when nobody knew where the code is. */
  digits?: string
}

const titles: Record<WaitPhase, MessageKey> = {
  sent: "callsp.wait.view.sent",
  ringing: "callsp.wait.view.ringing",
  listening: "callsp.wait.view.listening",
  in: "callsp.wait.view.in",
  taken: "callsp.wait.view.taken",
  over: "callsp.wait.view.over",
  none: "callsp.wait.view.none",
  number: "callsp.wait.view.number",
  maybe: "callsp.wait.view.maybe",
  hidden: "callsp.wait.view.hidden",
  ended: "callsp.wait.view.ended",
  waiting: "callsp.wait.view.waiting",
}

export const waitTitle = (phase: WaitPhase): string => t(titles[phase])

/** What a wait shows. `now` is the server's time; `calls` are the calls that go on, as this browser hears of them. */
export function waitView(wait: CallWait, now: number, calls: readonly Call[], hearing: string | undefined): WaitView {
  const left = wait.state === "over" ? 0 : Math.max(0, Math.ceil((wait.until - Math.max(now, wait.opened)) / 1000))
  const live = wait.calls.findLast((c) => c.state !== "ended")
  const last = wait.calls.at(-1)
  const rang = wait.mode === "unknown" && last?.state === "ended" && !last.answered
  const digits = wait.mode === "number" ? wait.calls.findLast((c) => c.number)?.number : rang ? last.number : undefined
  const as = (phase: WaitPhase): WaitView => ({ phase, left, live, digits })
  if (live && wait.mode !== "number") {
    if (live.state === "ringing") return as("ringing")
    if (calls.find((c) => c.id === live.call)?.by?.kind === "device") return as("taken")
    return as(hearing === live.call ? "listening" : "in")
  }
  if (digits && !rang) return as("number")
  if (wait.given) return as("sent")
  if (digits) return as("maybe")
  if (left <= 0) return as(wait.calls.length > 0 ? "over" : "none")
  if (wait.mode === "number" && wait.calls.length > 0) return as("hidden")
  if (wait.for === "agent" && wait.calls.length > 0) return as("ended")
  return as("waiting")
}
