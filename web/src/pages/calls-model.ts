import type { CallRecord, CallRoute, ModelRole, SipTrunk, SipTrunkInput, SipUser } from "../api/api.gen"

export type CallDirection = "incoming" | "outgoing" | "missed" | "blocked"
export type CallFilter = "all" | "missed" | "agent" | "blocked"
export type CallNote = "spam" | "blocked" | "voicemail" | "recording" | "agent" | "user" | "number"
export type AnswerPolicy = "never" | "unknown" | "all"
export type PlacePolicy = "never" | "ask" | "contacts"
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
  if (c.handledBy === "user") return "user"
  if (c.handledBy === "number") return "number"
  return undefined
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
  return n !== "" && n !== "anonymous" && /^\+?[0-9*#]{2,32}$/.test(n)
}

export function audioPath(id: string): string {
  return `/api/v1/calls/${encodeURIComponent(id)}/audio`
}

export function answerOn(v: string): boolean {
  return v === "unknown" || v === "all"
}

export function answerFromSwitch(on: boolean): AnswerPolicy {
  return on ? "unknown" : "never"
}

export interface ForwardLabels {
  panel: string
  agent: string
  number: (n: string) => string
}

export interface ForwardOption {
  value: string
  label: string
}

export function forwardOptions(
  users: readonly Pick<SipUser, "name">[],
  current: string,
  labels: ForwardLabels,
): ForwardOption[] {
  const out: ForwardOption[] = [{ value: "panel", label: labels.panel }]
  for (const u of users) out.push({ value: `user:${u.name}`, label: u.name })
  out.push({ value: "agent", label: labels.agent })
  if (current && !out.some((o) => o.value === current)) {
    const [kind, arg] = splitTarget(current)
    out.push({ value: current, label: kind === "number" ? labels.number(arg) : arg || current })
  }
  return out
}

function splitTarget(t: string): [string, string] {
  const i = t.indexOf(":")
  return i < 0 ? [t, ""] : [t.slice(0, i), t.slice(i + 1)]
}

export type RouteSummary =
  | { kind: "none" }
  | { kind: "noAccount" }
  | { kind: "panel"; voicemail: boolean }
  | { kind: "forward"; to: string; voicemail: boolean }

export function routeSummary(
  route: Pick<CallRoute, "voice" | "forwarding" | "forwardTo" | "voicemail"> | undefined,
  hasVoiceCap: boolean,
  options: readonly ForwardOption[],
): RouteSummary {
  if (!route?.voice) return hasVoiceCap ? { kind: "noAccount" } : { kind: "none" }
  if (!route.forwarding || route.forwardTo === "panel") return { kind: "panel", voicemail: route.voicemail }
  const to = options.find((o) => o.value === route.forwardTo)?.label ?? route.forwardTo
  return { kind: "forward", to, voicemail: route.voicemail }
}

export interface TrunkForm {
  name: string
  host: string
  port: string
  transport: Transport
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
    domain: t.domain ?? "",
    username: t.username,
    authUser: t.authUser ?? "",
    password: "",
    number: "",
    line: t.line ?? newLine,
  }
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

export function userProblem(name: string, taken: readonly Pick<SipUser, "name">[]): "invalid" | "taken" | undefined {
  const n = name.trim().toLowerCase()
  if (!/^[a-z0-9._-]{1,32}$/.test(n)) return "invalid"
  if (taken.some((u) => u.name === n)) return "taken"
  return undefined
}

export function registered(users: readonly Pick<SipUser, "name" | "contacts">[]): string[] {
  return users.filter((u) => u.contacts.length > 0).map((u) => u.name)
}

export function listenProblem(v: string): boolean {
  const s = v.trim()
  if (s === "") return false
  const m = /^(.*):(\d{1,5})$/.exec(s)
  if (!m) return true
  const port = Number(m[2])
  return port < 1 || port > 65535 || !(m[1] === "" || hostPattern.test(m[1] ?? ""))
}

export function portsProblem(v: string): boolean {
  const m = /^(\d{1,5})-(\d{1,5})$/.exec(v.trim())
  if (!m) return true
  const a = Number(m[1])
  const b = Number(m[2])
  return a < 1024 || b > 65535 || a >= b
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
