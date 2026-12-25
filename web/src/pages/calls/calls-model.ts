import type { CallNotice, CallRecord, CallRoute, ModelRole, SipTrunk, SipTrunkInput } from "../../api/api.gen"

export type CallDirection = "incoming" | "outgoing" | "missed" | "blocked"
export type CallFilter = "all" | "missed" | "agent" | "blocked"
export type CallNote = "spam" | "blocked" | "voicemail" | "recording" | "agent"
export type Transport = SipTrunkInput["transport"] & string

export const callFilters: readonly CallFilter[] = ["all", "missed", "agent", "blocked"]
export const transports: readonly Transport[] = ["udp", "tcp", "tls"]

export function callDirection(c: Pick<CallRecord, "direction" | "status" | "blockedReason">): CallDirection {
  if (c.direction === "out") return "outgoing"
  if (c.status === "blocked" || c.blockedReason) return "blocked"
  if (c.status === "missed" || c.status === "busy" || c.status === "failed" || c.status === "voicemail") return "missed"
  return "incoming"
}

export function callNote(
  c: Pick<CallRecord, "status" | "blockedReason" | "handledBy" | "media">,
): CallNote | undefined {
  if (c.blockedReason === "spam") return "spam"
  if (c.blockedReason || c.status === "blocked") return "blocked"
  if (c.media?.kind === "voicemail" || c.status === "voicemail") return "voicemail"
  if (c.media?.kind === "recording") return "recording"
  if (c.handledBy === "agent") return "agent"
  return undefined
}

const refusals = ["certificate", "encryption", "forbidden", "notfound", "unreachable"] as const

/** Why the SIP server did not take a dialled call. */
export function dialRefusal(c: Pick<CallRecord, "reason"> | undefined): (typeof refusals)[number] | undefined {
  return refusals.find((r) => r === c?.reason)
}

export function voiceLines(routes: readonly Pick<CallRoute, "line" | "voice">[]): string[] {
  return routes.filter((r) => r.voice).map((r) => r.line)
}

export function dialLine(voice: readonly string[], ...preferred: (string | undefined)[]): string | undefined {
  for (const p of preferred) if (p && voice.includes(p)) return p
  return voice[0]
}

export function callable(peer: string): boolean {
  const n = peer.replace(/[\s().-]/g, "")
  return n !== "" && n !== "anonymous" && /^\+?[0-9*#]{1,32}$/.test(n)
}

/** A caller on an own SIP server who shows a name; the server says what to dial for it. */
export function calledByName(peer: string): boolean {
  return peer !== "anonymous" && /^[A-Za-z][A-Za-z0-9_.-]{0,63}$/.test(peer)
}

/** A fingerprint the way servers and openssl print it. */
export function fingerprintText(hex: string): string {
  return (hex.toUpperCase().match(/../g) ?? []).join(":")
}

export type CallSide = "both" | "them" | "you"

export const callSides: readonly CallSide[] = ["both", "them", "you"]

export function audioPath(id: string, side: CallSide = "both"): string {
  return `/api/v1/calls/${encodeURIComponent(id)}/audio${side === "both" ? "" : `?side=${side}`}`
}

export type NoticeScope = CallNotice["scope"]

export const keepChoices: readonly number[] = [1, 7, 30, 90]

/** What the other side hears in a language, by whether a model writes calls down. */
export function phraseOf(phrases: CallNotice["phrases"], language: string, transcribe: string | undefined): string {
  const p = phrases.find((x) => x.language === language) ?? phrases.find((x) => x.language === "en")
  return (transcribe === "local" || transcribe === "any" ? p?.transcribed : p?.recorded) ?? ""
}

export type RouteSummary = "none" | "noAccount" | "panel" | "voicemail"

export function routeSummary(
  route: Pick<CallRoute, "voice" | "voicemail"> | undefined,
  hasVoiceCap: boolean,
): RouteSummary {
  if (!route?.voice) return hasVoiceCap ? "noAccount" : "none"
  return route.voicemail ? "voicemail" : "panel"
}

export interface TrunkForm {
  name: string
  host: string
  port: string
  transport: Transport
  srtp: boolean
  domain: string
  username: string
  authUser: string
  password: string
  number: string
  line: string
}

export const newLine = "new"

export function emptyTrunk(name: string): TrunkForm {
  return {
    name,
    host: "",
    port: "",
    transport: "udp",
    srtp: false,
    domain: "",
    username: "",
    authUser: "",
    password: "",
    number: "",
    line: newLine,
  }
}

export function trunkForm(t: SipTrunk): TrunkForm {
  return {
    name: t.name,
    host: t.host,
    port: t.port > 0 ? String(t.port) : "",
    transport: t.transport,
    srtp: t.srtp,
    domain: t.domain ?? "",
    username: t.username,
    authUser: t.authUser ?? "",
    password: "",
    number: "",
    line: t.line ?? newLine,
  }
}

/** Another account on the server of this one: only its name and password are left to fill in. */
export function extensionForm(t: SipTrunk): TrunkForm {
  return { ...trunkForm(t), name: "", username: "", authUser: "", line: newLine }
}

/** The name of an account nobody named is its user name. */
export function namedForm(f: TrunkForm): TrunkForm {
  return f.name.trim() ? f : { ...f, name: f.username.trim() || f.host }
}

export function withTransport(f: TrunkForm, transport: Transport): TrunkForm {
  return { ...f, transport, srtp: transport === "tls" }
}

const hostPattern = /^(\[[0-9a-fA-F:.]+\]|[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?)$/

export function trunkProblem(
  f: TrunkForm,
  editing: boolean,
): "name" | "host" | "port" | "username" | "password" | "number" | undefined {
  if (!f.name.trim()) return "name"
  if (!hostPattern.test(f.host.trim())) return "host"
  const port = f.port.trim()
  if (port && (!/^\d{1,5}$/.test(port) || Number(port) < 1 || Number(port) > 65535)) return "port"
  if (!f.username.trim()) return "username"
  if (!editing && !f.password) return "password"
  const n = f.number.trim()
  if (n && !/^\+[0-9][0-9\s().-]{5,30}$/.test(n)) return "number"
  return undefined
}

export function trunkInput(f: TrunkForm, editing: boolean): SipTrunkInput {
  const out: SipTrunkInput = {
    name: f.name.trim(),
    host: f.host.trim(),
    transport: f.transport,
    srtp: f.transport === "tls" && f.srtp,
    username: f.username.trim(),
  }
  const port = f.port.trim()
  if (port) out.port = Number(port)
  if (f.domain.trim()) out.domain = f.domain.trim()
  if (f.authUser.trim()) out.authUser = f.authUser.trim()
  if (f.password) out.password = f.password
  if (!editing) {
    if (f.line !== newLine) out.line = f.line
    else if (f.number.trim()) out.number = f.number.trim()
  }
  return out
}

export function portProblem(v: string): boolean {
  const s = v.trim()
  return !/^\d{4,5}$/.test(s) || Number(s) < 1024 || Number(s) > 65535
}

export function addressProblem(v: string): boolean {
  const s = v.trim()
  return s !== "" && !hostPattern.test(s)
}

export function upsertItems<T extends { id: string }>(first: readonly T[], more: readonly T[]): T[] {
  const seen = new Set<string>()
  const out: T[] = []
  for (const x of [...first, ...more]) {
    if (seen.has(x.id)) continue
    seen.add(x.id)
    out.push(x)
  }
  return out
}

export type TextPlace = "unset" | "local" | "away"

export interface TextSwitch {
  on: boolean
  place: TextPlace
  address: string
  // The owner agreed to a model at home, and it is not there any more.
  stopped: boolean
  // What turning it on means for this model.
  next: "local" | "any"
}

export function textSwitch(
  mode: string | undefined,
  role: Pick<ModelRole, "address" | "local" | "problem"> | undefined,
): TextSwitch {
  const place: TextPlace = !role?.address || role.problem === "unset" ? "unset" : role.local ? "local" : "away"
  const on = mode === "local" || mode === "any"
  return {
    on,
    place,
    address: role?.address ?? "",
    stopped: mode === "local" && place === "away",
    next: place === "local" ? "local" : "any",
  }
}

export function timeMark(seconds: number): string {
  const s = Math.max(0, Math.floor(seconds))
  const tail = `${String(Math.floor(s / 60) % 60).padStart(2, "0")}:${String(s % 60).padStart(2, "0")}`
  return s >= 3600 ? `${Math.floor(s / 3600)}:${tail}` : tail
}

/** The missed calls that are seen once the history shows them; voicemail is seen when it is heard. */
export function unseenMissed(calls: readonly Pick<CallRecord, "id" | "unseen" | "media">[]): string[] {
  return calls.filter((c) => c.unseen && !c.media).map((c) => c.id)
}
