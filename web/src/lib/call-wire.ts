export const CALL_VERSION = 1
export const MAX_SAY = 1000
const MAX_SERVER_MESSAGE = 256 << 10
const MAX_SDP = 32 << 10
const MAX_CAPTION = 2000
const MAX_LISTED = 32
const MAX_WAITS = 16

export const closeCodes = { invalid: 4000, version: 4001, replaced: 4002, signedOut: 4003, slow: 4004, full: 4005 }

/** Whether a device connects again by itself after its connection was closed with this code. */
export function returns(code: number): boolean {
  return (
    code !== closeCodes.invalid &&
    code !== closeCodes.version &&
    code !== closeCodes.replaced &&
    code !== closeCodes.signedOut
  )
}

const states = ["ringing", "connecting", "active", "reconnecting", "ended"] as const
const actions = [
  "answer",
  "decline",
  "hangup",
  "listen",
  "take",
  "media",
  "hold",
  "mute",
  "record",
  "keys",
  "say",
] as const
const recordings = ["off", "waiting", "on", "paused"] as const
const notices = ["none", "playing", "played", "failed"] as const
const holders = ["device", "agent", "wait", "voicemail"] as const
const waitModes = ["number", "voice", "unknown"] as const
const waitOwners = ["owner", "agent"] as const
export const confirmReasons = ["premium", "shared", "satellite", "short"] as const
const endReasons = [
  "hangup",
  "remote",
  "declined",
  "missed",
  "voicemail",
  "cancelled",
  "busy",
  "rejected",
  "unanswered",
  "lost",
  "silent",
  "limit",
  "signedout",
  "failed",
] as const
const errorCodes = [
  "invalid",
  "gone",
  "taken",
  "busy",
  "full",
  "sound",
  "novoice",
  "paused",
  "emergency",
  "confirm",
  "refused",
  "unset",
  "consent",
  "failed",
] as const
const captionCodes = ["consent", "unset", "failed"] as const

export type CallAction = (typeof actions)[number]
export type EndReason = (typeof endReasons)[number]
export type ConfirmReason = (typeof confirmReasons)[number]
export type CallErrorCode = (typeof errorCodes)[number]
export type CaptionCode = (typeof captionCodes)[number]
export type WaitMode = (typeof waitModes)[number]

export interface CallHolder {
  kind: (typeof holders)[number]
  you: boolean
  name?: string
  task?: string
  site?: string
}

export interface Call {
  id: string
  line?: string
  app?: string
  direction: "in" | "out"
  number?: string
  name?: string
  wait?: string
  state: (typeof states)[number]
  by?: CallHolder
  held: boolean
  muted: boolean
  started: number
  answered?: number
  until?: number
  ended?: number
  reason?: EndReason
  recording: (typeof recordings)[number]
  notice: (typeof notices)[number]
  may: CallAction[]
}

export interface OpenWait {
  id: string
  line: string
  mode: WaitMode
  from?: string
  for: (typeof waitOwners)[number]
  task?: string
  site?: string
  until: number
}

export type ServerMessage =
  | { type: "welcome"; time: number; returnMs: number; soundMs: number }
  | { type: "state"; calls: Call[]; waits: OpenWait[] }
  | { type: "media"; req: number; call: string; sdp: string }
  | { type: "ok"; req: number }
  | { type: "error"; req: number; code: CallErrorCode; reason?: ConfirmReason }
  | { type: "caption"; call: string; text?: string; code?: CaptionCode }

type Fields = Record<string, unknown>

class Malformed extends Error {}

function fields(v: unknown): Fields {
  if (typeof v !== "object" || v === null || Array.isArray(v)) throw new Malformed()
  return v as Fields
}

function text(v: unknown, max: number): string {
  if (typeof v !== "string" || v === "" || v.length > max) throw new Malformed()
  return v
}

function maybeText(v: unknown, max: number): string | undefined {
  return v === undefined || v === "" ? undefined : text(v, max)
}

function whole(v: unknown): number {
  if (!Number.isSafeInteger(v) || (v as number) <= 0) throw new Malformed()
  return v as number
}

function maybeWhole(v: unknown): number | undefined {
  return v === undefined || v === 0 ? undefined : whole(v)
}

function flag(v: unknown): boolean {
  if (v !== undefined && typeof v !== "boolean") throw new Malformed()
  return v === true
}

function known<T extends string>(list: readonly T[], v: unknown): v is T {
  return (list as readonly unknown[]).includes(v)
}

function one<T extends string>(list: readonly T[], v: unknown): T {
  if (!known(list, v)) throw new Malformed()
  return v
}

function many<T>(v: unknown, max: number, item: (v: unknown) => T): T[] {
  if (!Array.isArray(v) || v.length > max) throw new Malformed()
  return v.map(item)
}

function readHolder(v: unknown): CallHolder {
  const o = fields(v)
  return {
    kind: one(holders, o["kind"]),
    you: flag(o["you"]),
    name: maybeText(o["name"], 400),
    task: maybeText(o["task"], 64),
    site: maybeText(o["site"], 506),
  }
}

function readCall(v: unknown): Call {
  const o = fields(v)
  const source = fields(o["source"])
  const state = one(states, o["state"])
  const reason = o["reason"]
  return {
    id: text(o["id"], 64),
    ...(one(["line", "app"], source["kind"]) === "line"
      ? { line: text(source["line"], 64) }
      : { app: text(source["name"], 400) }),
    direction: one(["in", "out"], o["direction"]),
    number: maybeText(o["number"], 128),
    name: maybeText(o["name"], 400),
    wait: maybeText(o["wait"], 64),
    state,
    by: o["by"] === undefined ? undefined : readHolder(o["by"]),
    held: flag(o["held"]),
    muted: flag(o["muted"]),
    started: whole(o["started"]),
    answered: maybeWhole(o["answered"]),
    until: maybeWhole(o["until"]),
    ended: maybeWhole(o["ended"]),
    reason: state === "ended" ? (known(endReasons, reason) ? reason : "failed") : undefined,
    recording: one(recordings, o["recording"]),
    notice: one(notices, o["notice"]),
    may: many(o["may"], 64, (a) => a).filter((a): a is CallAction => known(actions, a)),
  }
}

function readWait(v: unknown): OpenWait {
  const o = fields(v)
  return {
    id: text(o["id"], 64),
    line: text(o["line"], 64),
    mode: one(waitModes, o["mode"]),
    from: maybeText(o["from"], 128),
    for: one(waitOwners, o["for"]),
    task: maybeText(o["task"], 64),
    site: maybeText(o["site"], 506),
    until: whole(o["until"]),
  }
}

function read(v: unknown): ServerMessage | undefined {
  const o = fields(v)
  switch (o["type"]) {
    case "welcome": {
      const limits = fields(o["limits"])
      if (o["v"] !== CALL_VERSION) throw new Malformed()
      return {
        type: "welcome",
        time: whole(o["time"]),
        returnMs: whole(limits["returnMs"]),
        soundMs: whole(limits["soundMs"]),
      }
    }
    case "state":
      return {
        type: "state",
        calls: many(o["calls"], MAX_LISTED, readCall),
        waits: many(o["waits"], MAX_WAITS, readWait),
      }
    case "media":
      return { type: "media", req: whole(o["req"]), call: text(o["call"], 64), sdp: text(o["sdp"], MAX_SDP) }
    case "ok":
      return { type: "ok", req: whole(o["req"]) }
    case "error": {
      const code = known(errorCodes, o["code"]) ? o["code"] : "failed"
      const req = whole(o["req"])
      return code === "confirm"
        ? { type: "error", req, code, reason: one(confirmReasons, o["reason"]) }
        : { type: "error", req, code }
    }
    case "caption": {
      const call = text(o["call"], 64)
      const said = maybeText(o["text"], 2 * MAX_CAPTION)
      if (said !== undefined) return { type: "caption", call, text: said }
      return { type: "caption", call, code: known(captionCodes, o["code"]) ? o["code"] : "failed" }
    }
  }
  return undefined
}

/** Reads a message of the server; one that makes no sense, or that this page does not know, is nothing. */
export function readServerMessage(raw: string): ServerMessage | undefined {
  if (raw.length > MAX_SERVER_MESSAGE) return undefined
  try {
    return read(JSON.parse(raw))
  } catch {
    return undefined
  }
}
