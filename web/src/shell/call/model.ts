import type { MessageKey } from "../../i18n"
import type { Call, EndReason, OpenWait } from "../../lib/call-wire"
import { myCall, otherCalls, ringingCall, type PhoneAct, type PhoneProblem, type PhoneSnapshot } from "../../lib/phone"
import { dialRefusal } from "../../pages/calls/calls-model"

export interface Trace {
  rang: boolean
  recorded: boolean
  wait?: OpenWait
}

export interface EndedCall extends Trace {
  call: Call
}

/** What the card remembers of calls, since the server lists an ended one only for a moment. */
export interface Memory {
  live: Readonly<Record<string, Trace>>
  ended: readonly EndedCall[]
  gone: readonly string[]
}

export const noMemory: Memory = { live: {}, ended: [], gone: [] }

const MAX_GONE = 64

function shows(call: Call, trace: Trace): boolean {
  if (call.by?.you) return true
  if (trace.wait) return true
  return trace.rang && call.reason === "missed"
}

export function follow(memory: Memory, { calls, waits }: Pick<PhoneSnapshot, "calls" | "waits">): Memory {
  const live: Record<string, Trace> = {}
  const ended = [...memory.ended]
  for (const call of calls) {
    const before = memory.live[call.id]
    const trace: Trace = {
      rang: before?.rang === true || (call.state === "ringing" && call.may.includes("answer") && !call.wait),
      recorded: before?.recorded === true || call.recording === "on" || call.recording === "paused",
      wait: waits.find((w) => w.id === call.wait) ?? before?.wait,
    }
    live[call.id] = trace
    if (call.state !== "ended" || memory.gone.includes(call.id) || ended.some((e) => e.call.id === call.id)) continue
    if (shows(call, trace)) ended.push({ call, ...trace })
  }
  return { ...memory, live, ended }
}

export function forget(memory: Memory, id: string): Memory {
  return {
    ...memory,
    ended: memory.ended.filter((e) => e.call.id !== id),
    gone: [...memory.gone.filter((g) => g !== id), id].slice(-MAX_GONE),
  }
}

export type Main =
  | { kind: "confirm" }
  | { kind: "microphone"; act: PhoneAct; asks: boolean }
  | { kind: "dialling"; line: string; to: string }
  | { kind: "error"; code: PhoneProblem }
  | { kind: "call"; call: Call }
  | { kind: "ended"; ended: EndedCall }
  | { kind: "tab"; why: NonNullable<PhoneSnapshot["stopped"]> }

export interface Shown {
  main?: Main
  /** A call that rings while something else is shown. */
  second?: Call
  rest: readonly Call[]
}

export interface Choices {
  /** The call the owner asked to see. */
  focus?: string
  /** Whether the browser's question about the microphone has stood long enough to speak of it. */
  asked: boolean
  now: number
}

const speech: ReadonlySet<string> = new Set(["speakUnset", "speakCloud", "speakFailed"])

export const speechProblem = (code: string | undefined) =>
  code === "speakUnset" || code === "speakCloud" || code === "speakFailed" ? code : undefined

/** Whether an ended call still has something to say: its wait was not closed by the owner in the meantime. */
export function stillShown(e: EndedCall, waits: readonly OpenWait[], now: number): boolean {
  if (!e.wait || (e.call.by?.you && e.wait.for === "owner")) return true
  return waits.some((w) => w.id === e.wait?.id) || now >= e.wait.until
}

export function choose(s: PhoneSnapshot, memory: Memory, { focus, asked, now }: Choices): Shown {
  const mine = myCall(s.calls)
  const ringing = ringingCall(s.calls.filter((c) => !memory.gone.includes(c.id)))
  const others = otherCalls(s.calls).filter((c) => !memory.gone.includes(c.id) || c.id === s.hearing)
  const focused = others.find((c) => c.id === focus)
  const busy = mine !== undefined || s.hearing !== undefined
  const calls = ringing !== undefined && !busy
  const main = pick()
  const shown = main?.kind === "call" ? main.call.id : undefined
  const second = ringing && ringing.id !== shown && busy ? ringing : undefined
  const inMain = main?.kind === "microphone" && main.act.why !== "dial" ? main.act.call : shown
  const rest = [...(mine ? [mine] : []), ...others].filter((c) => c.id !== inMain && c.id !== second?.id)
  return { main, second, rest }

  function pick(): Main | undefined {
    if (s.confirm && !calls) return { kind: "confirm" }
    const act = s.asking ?? (s.error === "microphone" ? s.about : undefined)
    const waits = calls && s.asking === undefined && act?.why === "dial"
    if (act && act.why !== "media" && !waits && (s.asking === undefined || asked))
      return { kind: "microphone", act, asks: s.asking !== undefined }
    if (focused) return { kind: "call", call: focused }
    if (mine) return { kind: "call", call: mine }
    if (s.pending === "dial" && s.about?.why === "dial") return { kind: "dialling", line: s.about.line, to: s.about.to }
    if (s.error && s.error !== "microphone" && !speech.has(s.error) && !calls) return { kind: "error", code: s.error }
    const heard = others.find((c) => c.id === s.hearing)
    const next = heard ?? ringing ?? others.find((c) => c.wait) ?? others[0]
    if (next) return { kind: "call", call: next }
    const ended = memory.ended.findLast((e) => stillShown(e, s.waits, now))
    if (ended) return { kind: "ended", ended }
    if (s.error === "microphone") return { kind: "error", code: s.error }
    return s.stopped ? { kind: "tab", why: s.stopped } : undefined
  }
}

export type Place = "ringing" | "connecting" | "active" | "lost" | "silent" | "code" | "voicemail" | "agent" | "device"

/** Which picture of a live call the card draws. */
export function placeOf(call: Call, silent: string | undefined): Place {
  if (call.by?.you) {
    if (silent === call.id) return "silent"
    if (call.state === "reconnecting") return "lost"
    return call.state === "active" ? "active" : "connecting"
  }
  if (call.by?.kind === "device") return "device"
  if (call.by?.kind === "agent") return "agent"
  if (call.by?.kind === "voicemail") return "voicemail"
  if (call.wait) return "code"
  return call.state === "ringing" ? "ringing" : "device"
}

const endings: Partial<Record<EndReason, MessageKey>> = {
  busy: "callcard.ended.busy",
  cancelled: "callcard.ended.cancelled",
  hangup: "callcard.ended.hangup",
  limit: "callcard.ended.limit",
  lost: "callcard.ended.lost",
  missed: "callcard.ended.missed",
  rejected: "callcard.ended.rejected",
  remote: "callcard.ended.remote",
  silent: "callcard.ended.silent",
  unanswered: "callcard.ended.unanswered",
}

export type Refusal = NonNullable<ReturnType<typeof dialRefusal>>

export const endedText = (call: Pick<Call, "reason">, refusal?: Refusal): MessageKey =>
  refusal ? `callcard.ended.${refusal}` : (endings[call.reason ?? "failed"] ?? "callcard.ended.failed")

/** An ordinary end leaves by itself; a failure and a recording stay until the owner has seen them. */
export const leavesAlone = (e: EndedCall): boolean =>
  !e.recorded && !e.wait && ["hangup", "remote", "cancelled"].includes(e.call.reason ?? "")

const retry: ReadonlySet<EndReason> = new Set(["busy", "unanswered", "lost", "remote", "failed"])

export const canCallAgain = (call: Call, refusal?: Refusal): boolean =>
  call.line !== undefined &&
  call.number !== undefined &&
  (refusal ? refusal === "unreachable" : retry.has(call.reason ?? "failed"))

export const needsLine = (refusal?: Refusal): boolean => refusal === "certificate" || refusal === "encryption"

const errors: Partial<Record<PhoneProblem, MessageKey>> = {
  busy: "callcard.error.busy",
  emergency: "callcard.error.emergency",
  full: "callcard.error.full",
  gone: "callcard.error.gone",
  invalid: "callcard.error.invalid",
  microphone: "callcard.error.microphone",
  novoice: "callcard.error.novoice",
  offline: "callcard.error.offline",
  paused: "callcard.error.paused",
  refused: "callcard.error.refused",
  sound: "callcard.error.sound",
  taken: "callcard.error.taken",
}

export const problemText = (code: PhoneProblem): MessageKey => errors[code] ?? "callcard.error.failed"

export const problemAgain = (code: PhoneProblem): boolean => code === "failed" || code === "sound" || code === "offline"

export const problemLine = (code: PhoneProblem): boolean => code === "novoice" || code === "paused"

export interface RecordingState {
  /** The other side is being kept, whether or not it was told. */
  runs: boolean
  tells: boolean
  /** The notice did not play. */
  untold: boolean
}

export function recordingState(c: Pick<Call, "recording" | "notice">): RecordingState {
  return {
    runs: c.recording === "on" || c.recording === "paused",
    tells: c.recording === "waiting" || (c.notice === "playing" && c.recording !== "off"),
    untold: c.notice === "failed",
  }
}
