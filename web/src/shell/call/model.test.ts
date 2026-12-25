import { expect, test } from "bun:test"
import type { Call, OpenWait } from "../../lib/call-wire"
import type { PhoneSnapshot } from "../../lib/phone"
import {
  canCallAgain,
  choose,
  endedText,
  follow,
  forget,
  leavesAlone,
  noMemory,
  placeOf,
  recordingState,
  stillShown,
} from "./model"

const T0 = 1_800_000_000_000

const call = (extra: Partial<Call> = {}): Call => ({
  id: "tc_1",
  line: "tl_1",
  direction: "in",
  state: "ringing",
  number: "+15550142",
  started: T0,
  held: false,
  muted: false,
  recording: "off",
  notice: "none",
  may: ["answer", "decline"],
  ...extra,
})
const mine = (extra: Partial<Call> = {}) =>
  call({ state: "active", answered: T0, by: { kind: "device", you: true }, may: ["hangup", "mute"], ...extra })
const wait: OpenWait = { id: "cw_1", line: "tl_1", mode: "voice" as const, for: "agent", until: T0 + 60_000 }
const snap = (extra: Partial<PhoneSnapshot> = {}): PhoneSnapshot => ({
  connected: true,
  clockMs: 0,
  calls: [],
  waits: [],
  captions: [],
  ...extra,
})
const ended = (c: Call) => ({ ...c, state: "ended" as const, reason: "remote" as const, ended: T0 + 1 })
const endedBy = (reason: Call["reason"], recorded = false) => ({
  call: mine({ state: "ended", reason }),
  rang: false,
  recorded,
})
const at = { asked: false, now: T0 }

test("an own call, a missed one and a waited one leave a word, others do not", () => {
  let m = follow(noMemory, snap({ calls: [mine({ recording: "on" }), call({ id: "tc_2" })] }))
  m = follow(m, snap({ calls: [ended(mine()), { ...ended(call({ id: "tc_2" })), reason: "missed" }] }))
  expect(m.ended.map((e) => [e.call.id, e.recorded])).toEqual([
    ["tc_1", true],
    ["tc_2", false],
  ])
  expect(follow(noMemory, snap({ calls: [ended(call({ by: { kind: "agent", you: false } }))] })).ended).toEqual([])
  const after = forget(m, "tc_1")
  expect(follow(after, snap({ calls: [ended(mine())] })).ended.map((e) => e.call.id)).toEqual(["tc_2"])
})

test("a waited call leaves the card once its wait was closed before its time", () => {
  const e = { call: call({ state: "ended", wait: "cw_1" }), rang: false, recorded: false, wait }
  expect(stillShown(e, [wait], T0)).toBe(true)
  expect(stillShown(e, [], T0)).toBe(false)
  expect(stillShown(e, [], T0 + 60_000)).toBe(true)
})

test("a call that rings during another stands above it", () => {
  const s = choose(snap({ calls: [mine(), call({ id: "tc_2" })] }), noMemory, at)
  expect(s.main).toMatchObject({ kind: "call", call: { id: "tc_1" } })
  expect(s.second?.id).toBe("tc_2")
  expect(s.rest).toEqual([])
})

test("a call that rings comes before a question or an error about another number", () => {
  const about = { why: "dial" as const, line: "tl_1", to: "+15550199" }
  const before: Partial<PhoneSnapshot>[] = [
    { error: "invalid", about },
    { error: "microphone", about },
    { confirm: { line: "tl_1", to: "+19005550142", reason: "premium" } },
  ]
  for (const s of before) {
    expect(choose(snap(s), noMemory, at).main?.kind).not.toBe("call")
    expect(choose(snap({ ...s, calls: [call()] }), noMemory, at).main).toMatchObject({ call: { id: "tc_1" } })
  }
})

test("a call that is heard stays on the card although it was dismissed", () => {
  const task = call({ state: "active", by: { kind: "agent", you: false }, may: ["listen"] })
  const gone = forget(noMemory, "tc_1")
  expect(choose(snap({ calls: [task] }), gone, at).main).toBeUndefined()
  expect(choose(snap({ calls: [task], hearing: "tc_1" }), gone, at).main).toMatchObject({ call: { id: "tc_1" } })
})

test("the own call comes before one of a task, and the task's call can be shown", () => {
  const task = call({ id: "tc_3", state: "active", by: { kind: "agent", you: false }, may: ["listen", "take"] })
  const s = snap({ calls: [mine(), task] })
  expect(choose(s, noMemory, at)).toMatchObject({ main: { call: { id: "tc_1" } }, rest: [{ id: "tc_3" }] })
  const shown = choose(s, noMemory, { ...at, focus: "tc_3" })
  expect(shown).toMatchObject({ main: { call: { id: "tc_3" } }, rest: [{ id: "tc_1" }] })
})

test("the question about the microphone speaks only when it has stood a while", () => {
  const s = snap({ pending: "answer", asking: { why: "answer", call: "tc_1" }, calls: [call()] })
  expect(choose(s, noMemory, at).main?.kind).toBe("call")
  expect(choose(s, noMemory, { ...at, asked: true }).main).toMatchObject({ kind: "microphone", asks: true })
  const refused = snap({ error: "microphone", about: { why: "answer", call: "tc_1" }, calls: [call()] })
  expect(choose(refused, noMemory, at).main).toMatchObject({ kind: "microphone", asks: false })
})

test("every place of a call", () => {
  expect(placeOf(call(), undefined)).toBe("ringing")
  expect(placeOf(mine(), undefined)).toBe("active")
  expect(placeOf(mine({ state: "ringing" }), undefined)).toBe("connecting")
  expect(placeOf(mine({ state: "reconnecting" }), undefined)).toBe("lost")
  expect(placeOf(mine(), "tc_1")).toBe("silent")
  expect(placeOf(call({ wait: "cw_1" }), undefined)).toBe("code")
  for (const kind of ["voicemail", "agent", "device"] as const)
    expect(placeOf(call({ state: "active", by: { kind, you: false } }), undefined)).toBe(kind)
})

test("only an ordinary end without a recording leaves by itself", () => {
  expect(leavesAlone(endedBy("hangup"))).toBe(true)
  expect(leavesAlone(endedBy("remote"))).toBe(true)
  expect(leavesAlone(endedBy("remote", true))).toBe(false)
  expect(leavesAlone(endedBy("lost"))).toBe(false)
})

test("what the end says and whether to call again", () => {
  expect(endedText({ reason: "busy" })).toBe("callcard.ended.busy")
  expect(endedText({ reason: undefined })).toBe("callcard.ended.failed")
  expect(endedText({ reason: "failed" }, "certificate")).toBe("callcard.ended.certificate")
  expect(canCallAgain(call({ reason: "busy" }))).toBe(true)
  expect(canCallAgain(call({ reason: "hangup" }))).toBe(false)
  expect(canCallAgain(call({ reason: "failed" }), "certificate")).toBe(false)
  expect(canCallAgain(call({ reason: "busy", number: undefined }))).toBe(false)
})

test("a recording is told apart from its notice", () => {
  expect(recordingState({ recording: "waiting", notice: "playing" })).toEqual({
    runs: false,
    tells: true,
    untold: false,
  })
  expect(recordingState({ recording: "on", notice: "playing" })).toEqual({ runs: true, tells: true, untold: false })
  expect(recordingState({ recording: "on", notice: "failed" })).toEqual({ runs: true, tells: false, untold: true })
  expect(recordingState({ recording: "paused", notice: "played" })).toEqual({ runs: true, tells: false, untold: false })
  expect(recordingState({ recording: "off", notice: "none" })).toEqual({ runs: false, tells: false, untold: false })
})
