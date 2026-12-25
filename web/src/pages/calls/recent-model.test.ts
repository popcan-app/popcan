import { describe, expect, test } from "bun:test"
import type { CallRecord, CallWait, ConversationEvent, WaitCall } from "../../api/api.gen"
import { t } from "../../i18n"
import type { Call } from "../../lib/call-wire"
import {
  avatarName,
  byDay,
  callDetail,
  codeOf,
  kindOf,
  refreshed,
  rowText,
  samePeer,
  talkName,
  waitView,
  withNewer,
  withOlder,
} from "./recent-model"

const call = (p: Partial<CallRecord> = {}): CallRecord => ({
  id: "tc_1",
  line: "l1",
  peer: "+15550100",
  direction: "in",
  status: "completed",
  duration: 0,
  at: 1,
  source: "popcan",
  blocked: false,
  ...p,
})
const event = (id: string, at: number): ConversationEvent => ({
  id,
  at,
  kind: "sms",
  sms: { direction: "in", text: id, hasCode: false, lure: false },
})
const ids = (events: readonly ConversationEvent[]) => events.map((e) => e.id).join("")
const media = { kind: "recording" as const, seconds: 3, peaks: [], heard: false, sides: 1 }

const row = (e: Partial<ConversationEvent>, lure = false) =>
  ({ lure, event: { id: "e", at: 1, kind: "sms", ...e } }) as never
const page = (events: ConversationEvent[], more: { older?: string; newer?: string } = {}) => ({ events, ...more })
const wait = (p: Partial<CallWait> = {}): CallWait => ({
  id: "w",
  line: "l1",
  for: "owner",
  mode: "unknown",
  opened: 0,
  until: 600_000,
  state: "open",
  calls: [],
  ...p,
})
const came = (p: Partial<WaitCall> = {}): WaitCall => ({
  call: "c",
  at: 1_000,
  answered: false,
  given: false,
  recorded: false,
  seconds: 0,
  state: "ended",
  ...p,
})
const phase = (w: CallWait, now = 10_000, calls: Partial<Call>[] = [], hearing?: string) =>
  waitView(w, now, calls as Call[], hearing).phase

describe("a call", () => {
  test("has one kind, the most important first", () => {
    expect(kindOf(call())).toBe("in")
    expect(kindOf(call({ direction: "out" }))).toBe("out")
    expect(kindOf(call({ direction: "out", status: "failed", reason: "forbidden" }))).toBe("failed")
    expect(kindOf(call({ status: "missed" }))).toBe("missed")
    expect(kindOf(call({ status: "busy" }))).toBe("missed")
    expect(kindOf(call({ media: { ...media, kind: "voicemail" } }))).toBe("voicemail")
    expect(kindOf(call({ status: "completed", blockedReason: "spam" }))).toBe("blocked")
    expect(kindOf(call({ waited: true, status: "missed" }))).toBe("number")
    expect(kindOf(call({ waited: true }))).toBe("voice")
  })
  test("shows its number as the code only when nobody answered it", () => {
    expect(codeOf(call({ waited: true, status: "missed" }))).toBe("+15550100")
    expect(codeOf(call({ waited: true, status: "missed", peer: "anonymous" }))).toBeUndefined()
    expect(codeOf(call({ waited: true }))).toBeUndefined()
    expect(codeOf(call({ status: "missed" }))).toBeUndefined()
  })
  test("says why it did not connect", () => {
    expect(callDetail(call({ direction: "out", status: "failed", reason: "forbidden" }))).toBe(
      t("callsp.dock.ended.forbidden"),
    )
    expect(callDetail(call({ blockedReason: "spam", status: "blocked" }))).toBe(t("callsp.talk.note.spam"))
    expect(callDetail(call({ handledBy: "panel" }))).toBe(t("callsp.talk.note.answered"))
    expect(callDetail(call({ handledBy: "panel", media }))).toBeUndefined()
    expect(callDetail(call({ status: "missed", reason: "cancelled" }))).toBe(t("callsp.talk.note.hungUp"))
    expect(callDetail(call({ status: "missed", reason: "unanswered" }))).toBe(t("callsp.talk.note.rangOut"))
    expect(callDetail(call({ status: "missed" }))).toBeUndefined()
  })
})

describe("a row", () => {
  const said = { direction: "in" as const, hasCode: false, lure: false }
  test("warns about phishing before it shows the text", () => {
    const sms = { ...said, text: "Pay here" }
    expect(rowText(row({ sms }, true), true)).toMatchObject({ alarm: true, text: t("callsp.preview.lure") })
    expect(rowText(row({ sms }, true), false).text).toBe("Pay here")
  })
  test("keeps the words of likely spam to itself", () => {
    const sms = { ...said, text: "You won", blocked: "spam" as const }
    expect(rowText(row({ sms }), true).text).toBe(t("callsp.preview.spam"))
  })
  test("shows what a voicemail says, and other calls by their kind", () => {
    const transcript = { state: "done" as const, more: false, excerpt: "Please call me" }
    const voicemail = call({ status: "voicemail", transcript })
    expect(rowText(row({ kind: "call", call: voicemail }), true)).toMatchObject({
      icon: "voicemail",
      text: "Please call me",
    })
    expect(rowText(row({ kind: "call", call: call({ transcript }) }), true).text).toBe(t("callsp.kind.in"))
    expect(rowText(row({ kind: "call", call: call({ transcript }) }), false).text).toBe("Please call me")
  })
})

test("callers that hide their number have a name but no letters", () => {
  expect(talkName({ peer: "anonymous" })).toBe(t("callsp.recent.hidden"))
  expect(avatarName({ peer: "anonymous" })).toBe("")
  expect(talkName({ peer: "+1555", name: " " })).toBe("+1555")
  expect(samePeer("+1 (555) 010-0", "+15550100")).toBe(true)
  expect(samePeer("anonymous", "front_door")).toBe(false)
})

describe("pages of a conversation", () => {
  const shown = withOlder(refreshed(undefined, page([event("c", 3), event("d", 4)], { older: "c" })), {
    events: [event("a", 1), event("b", 2)],
  })
  test("older ones stay when the last page is read again", () => {
    expect(ids(shown.events)).toBe("abcd")
    const next = refreshed(shown, page([event("d", 4), event("e", 5)], { older: "d" }))
    expect(ids(next.events)).toBe("abcde")
    expect(next.older).toBeUndefined()
  })
  test("what is deleted goes", () => {
    expect(ids(refreshed(shown, page([event("b", 2), event("d", 4)], { older: "b" })).events)).toBe("abd")
    expect(ids(refreshed(shown, page([event("d", 4)])).events)).toBe("d")
  })
  test("newer ones are added once", () => {
    const middle = refreshed(undefined, page([event("a", 1), event("b", 2)], { newer: "b" }))
    const more = withNewer(middle, page([event("b", 2), event("c", 3)]))
    expect(ids(more.events)).toBe("abc")
    expect(more.newer).toBeUndefined()
  })
  test("days follow each other", () => {
    const day = 86_400
    const now = new Date(2026, 5, 10, 12).getTime()
    const at = now / 1000
    const days = byDay([event("a", at - 3 * day), event("b", at - day), event("c", at - 60), event("d", at)], now)
    expect(days.map((d) => ids(d.events))).toEqual(["a", "b", "cd"])
    expect(days.at(-1)?.label).toBe(t("callsp.talk.today"))
    expect(days[1]?.label).toBe(t("callsp.talk.yesterday"))
  })
})

describe("a wait", () => {
  test("counts down and ends", () => {
    expect(waitView(wait(), 78_000, [], undefined)).toMatchObject({ phase: "waiting", left: 522 })
    expect(waitView(wait({ opened: 5_000, until: 605_000 }), 0, [], undefined).left).toBe(600)
    expect(phase(wait(), 600_000)).toBe("none")
    expect(phase(wait({ state: "over", calls: [came({ answered: true })] }))).toBe("over")
  })
  test("follows a call", () => {
    const active = came({ state: "active", answered: true })
    expect(phase(wait({ calls: [came({ state: "ringing" })] }))).toBe("ringing")
    expect(phase(wait({ calls: [active] }))).toBe("in")
    expect(phase(wait({ calls: [active] }), 10_000, [{ id: "c" }], "c")).toBe("listening")
    expect(phase(wait({ calls: [active] }), 10_000, [{ id: "c", by: { kind: "device" } } as Partial<Call>])).toBe(
      "taken",
    )
  })
  test("reads the code in a number", () => {
    const number = "+15550123"
    expect(waitView(wait({ mode: "number", calls: [came({ number })] }), 10_000, [], undefined)).toMatchObject({
      phase: "number",
      digits: number,
    })
    expect(phase(wait({ mode: "number", calls: [came()] }))).toBe("hidden")
    expect(waitView(wait({ calls: [came({ number })] }), 10_000, [], undefined)).toMatchObject({
      phase: "maybe",
      digits: number,
    })
    expect(phase(wait({ calls: [came({ number })], given: 9_000 }))).toBe("sent")
    expect(phase(wait({ calls: [came({ number, answered: true })] }))).toBe("waiting")
  })
  test("of a task asks for the code after the call and thanks for it", () => {
    const task = wait({ for: "agent", mode: "voice", calls: [came({ answered: true })] })
    expect(phase(task)).toBe("ended")
    expect(phase({ ...task, given: 9_000 })).toBe("sent")
  })
})
