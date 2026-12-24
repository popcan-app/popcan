import type { LiveCall } from "../api/api.gen"

export const LIVE_PATH = "/api/v1/calls/live"
export const GATHER_TIMEOUT_MS = 3000
export const RECONNECT_MS = [1000, 2000, 5000, 10000, 30000] as const
const MAX_SDP = 64 << 10
const MAX_CALLS = 32

export type PhoneOut =
  | { type: "state"; calls: LiveCall[] }
  | { type: "answer"; call: string; sdp: string }
  | { type: "error"; call?: string; code: string }
  | { type: "caption"; call: string; text?: string; code?: string }
  | { type: "checked"; code: string }

export type PhoneIn =
  | { type: "dial"; line: string; to: string; sdp: string }
  | { type: "answer"; call: string; sdp: string }
  | { type: "decline" | "hangup"; call: string }
  | { type: "hold"; call: string; held: boolean }
  | { type: "dtmf"; call: string; digit: string }
  | { type: "say"; call: string; text: string }
  | { type: "check"; sdp: string }

export type SoundCheck = "ok" | "media" | "failed" | "offline"
const CHECK_CALL = "check"
export const CHECK_TIMEOUT_MS = 40_000

export const MAX_SAY = 1000
const MAX_CAPTION = 2000
const MAX_CAPTIONS = 100

export interface CallCaption {
  id: string
  call: string
  text: string
  at: number
}

const statuses = new Set(["ringing", "connecting", "active", "held", "ended"])

function str(v: unknown, max: number): v is string {
  return typeof v === "string" && v.length <= max
}

function parseCall(v: unknown): LiveCall | undefined {
  if (typeof v !== "object" || v === null) return undefined
  const o = v as Record<string, unknown>
  const { id, line, peer, name, direction, status, started, answered, mine, by } = o
  if (!str(id, 64) || !str(line, 64) || !str(peer, 64) || (name !== undefined && !str(name, 200))) return undefined
  if (direction !== "in" && direction !== "out") return undefined
  if (typeof status !== "string" || !statuses.has(status) || typeof started !== "number") return undefined
  if (answered !== undefined && typeof answered !== "number") return undefined
  if (typeof mine !== "boolean" || (by !== undefined && !str(by, 16))) return undefined
  return {
    id,
    line,
    peer,
    name,
    direction,
    status: status as LiveCall["status"],
    started,
    answered,
    mine,
    by,
  }
}

export function parsePhoneMessage(text: string): PhoneOut | undefined {
  if (text.length > MAX_SDP * 2) return undefined
  let v: unknown
  try {
    v = JSON.parse(text)
  } catch {
    return undefined
  }
  if (typeof v !== "object" || v === null) return undefined
  const o = v as Record<string, unknown>
  switch (o["type"]) {
    case "state": {
      const raw = o["calls"] ?? []
      if (!Array.isArray(raw) || raw.length > MAX_CALLS) return undefined
      const calls: LiveCall[] = []
      for (const c of raw) {
        const p = parseCall(c)
        if (!p) return undefined
        calls.push(p)
      }
      return { type: "state", calls }
    }
    case "answer":
      if (!str(o["call"], 64) || !str(o["sdp"], MAX_SDP) || o["sdp"] === "") return undefined
      return { type: "answer", call: o["call"], sdp: o["sdp"] }
    case "caption": {
      const { call, text: said, code } = o
      if (!str(call, 64) || (said !== undefined && !str(said, MAX_CAPTION)) || (code !== undefined && !str(code, 32)))
        return undefined
      if (said === undefined && code === undefined) return undefined
      return { type: "caption", call, text: said, code }
    }
    case "checked":
      if (!str(o["code"], 32)) return undefined
      return { type: "checked", code: o["code"] }
    case "error": {
      if (!str(o["code"], 32)) return undefined
      const call = o["call"]
      return { type: "error", code: o["code"], call: str(call, 64) ? call : undefined }
    }
  }
  return undefined
}

export function ringingCall(calls: readonly LiveCall[]): LiveCall | undefined {
  return calls.find((c) => c.direction === "in" && c.status === "ringing")
}

export function myCall(calls: readonly LiveCall[]): LiveCall | undefined {
  return calls.find((c) => c.mine && c.status !== "ended")
}

export function reconnectDelay(attempt: number): number {
  return RECONNECT_MS[Math.min(attempt, RECONNECT_MS.length - 1)] ?? 30000
}

export function preferG711<T extends { mimeType: string }>(codecs: readonly T[]): T[] {
  const rank = (c: T) => {
    const m = c.mimeType.toLowerCase()
    if (m === "audio/pcmu") return 0
    if (m === "audio/pcma") return 1
    if (m === "audio/telephone-event") return 2
    return 3
  }
  return codecs.filter((c) => rank(c) < 3).toSorted((a, b) => rank(a) - rank(b))
}

export interface SocketLike {
  readyState: number
  send(data: string): void
  close(): void
  listen(handlers: SocketHandlers): void
}

export interface SocketHandlers {
  open: () => void
  message: (data: unknown) => void
  close: () => void
}

export interface PeerLike {
  addTrack(track: MediaStreamTrack, stream: MediaStream): unknown
  createOffer(): Promise<{ type: string; sdp?: string }>
  setLocalDescription(d: { type: string; sdp?: string }): Promise<void>
  setRemoteDescription(d: { type: "answer"; sdp: string }): Promise<void>
  readonly localDescription: { sdp: string } | null
  readonly iceGatheringState: string
  onicegatheringstatechange: (() => void) | null
  ontrack: ((ev: { streams: readonly MediaStream[] }) => void) | null
  close(): void
}

export interface PhoneDeps {
  socket: (url: string) => SocketLike
  peer: () => PeerLike
  microphone: () => Promise<MediaStream>
  play: (stream: MediaStream | null) => void
  setTimeout: (f: () => void, ms: number) => unknown
  clearTimeout: (t: unknown) => void
}

export interface PhoneSnapshot {
  connected: boolean
  calls: LiveCall[]
  muted: boolean
  error?: string
  pending?: "dial" | "answer"
  captions: CallCaption[]
  captionProblem?: { call: string; code: string }
}

/** Adds a caption of a call and keeps the newest of the calls still listed. */
export function withCaption(list: readonly CallCaption[], c: CallCaption, live: readonly LiveCall[]): CallCaption[] {
  const ids = new Set(live.map((l) => l.id))
  const next = [...list.filter((x) => ids.has(x.call)), c]
  return next.length > MAX_CAPTIONS ? next.slice(next.length - MAX_CAPTIONS) : next
}

export class PhoneClient {
  private ws: SocketLike | undefined
  private pc: PeerLike | undefined
  private mic: MediaStream | undefined
  private snap: PhoneSnapshot = { connected: false, calls: [], muted: false, captions: [] }
  private captionCount = 0
  private listeners = new Set<() => void>()
  private attempt = 0
  private timer: unknown
  private closed = false
  private checking: { pc: PeerLike; done: (r: SoundCheck) => void } | undefined

  private url: string
  private deps: PhoneDeps

  constructor(url: string, deps: PhoneDeps) {
    this.url = url
    this.deps = deps
  }

  subscribe = (f: () => void): (() => void) => {
    this.listeners.add(f)
    return () => this.listeners.delete(f)
  }

  snapshot = (): PhoneSnapshot => this.snap

  private set(patch: Partial<PhoneSnapshot>) {
    this.snap = { ...this.snap, ...patch }
    for (const f of this.listeners) f()
  }

  start() {
    this.closed = false
    this.connect()
  }

  stop() {
    this.closed = true
    this.deps.clearTimeout(this.timer)
    this.endMedia()
    this.checking?.done("offline")
    this.ws?.close()
    this.ws = undefined
  }

  private connect() {
    const ws = this.deps.socket(this.url)
    this.ws = ws
    ws.listen({
      open: () => {
        this.attempt = 0
        this.set({ connected: true, error: undefined })
      },
      message: (data) => {
        if (typeof data === "string") void this.receive(data)
      },
      close: () => {
        if (this.ws !== ws) return
        this.ws = undefined
        this.endMedia()
        this.checking?.done("offline")
        this.set({ connected: false, calls: [], pending: undefined, captions: [], captionProblem: undefined })
        if (this.closed) return
        this.timer = this.deps.setTimeout(() => this.connect(), reconnectDelay(this.attempt++))
      },
    })
  }

  private send(m: PhoneIn): boolean {
    if (!this.ws || this.ws.readyState !== 1) return false
    this.ws.send(JSON.stringify(m))
    return true
  }

  private async receive(text: string) {
    const m = parsePhoneMessage(text)
    if (!m) return
    switch (m.type) {
      case "state": {
        this.set({ calls: m.calls })
        if (!myCall(m.calls) && !this.snap.pending) this.endMedia()
        return
      }
      case "checked":
        this.checking?.done(m.code === "ok" || m.code === "failed" ? m.code : "media")
        return
      case "answer":
        if (m.call === CHECK_CALL) {
          await this.checking?.pc
            .setRemoteDescription({ type: "answer", sdp: m.sdp })
            .catch(() => this.checking?.done("media"))
          return
        }
        if (!this.pc) return
        try {
          await this.pc.setRemoteDescription({ type: "answer", sdp: m.sdp })
          this.set({ pending: undefined })
        } catch {
          this.fail("media")
        }
        return
      case "caption":
        if (m.text) {
          const c = { id: `k${++this.captionCount}`, call: m.call, text: m.text, at: Date.now() }
          this.set({ captions: withCaption(this.snap.captions, c, this.snap.calls), captionProblem: undefined })
        } else if (m.code) this.set({ captionProblem: { call: m.call, code: m.code } })
        return
      case "error":
        if (this.snap.pending) this.fail(m.code)
        else this.set({ error: m.code })
    }
  }

  private fail(code: string) {
    this.endMedia()
    this.set({ pending: undefined, error: code })
  }

  private endMedia() {
    this.pc?.close()
    this.pc = undefined
    for (const t of this.mic?.getTracks() ?? []) t.stop()
    this.mic = undefined
    this.deps.play(null)
    if (this.snap.muted) this.set({ muted: false })
  }

  private async offer(): Promise<string | undefined> {
    this.endMedia()
    let mic: MediaStream
    try {
      mic = await this.deps.microphone()
    } catch {
      this.set({ pending: undefined, error: "microphone" })
      return undefined
    }
    const pc = this.deps.peer()
    this.mic = mic
    this.pc = pc
    pc.ontrack = (ev) => this.deps.play(ev.streams[0] ?? null)
    for (const t of mic.getAudioTracks()) pc.addTrack(t, mic)
    const sdp = await this.gathered(pc)
    return this.pc === pc ? sdp : undefined
  }

  private async gathered(pc: PeerLike): Promise<string | undefined> {
    const o = await pc.createOffer()
    await pc.setLocalDescription(o)
    await new Promise<void>((resolve) => {
      if (pc.iceGatheringState === "complete") return resolve()
      const t = this.deps.setTimeout(resolve, GATHER_TIMEOUT_MS)
      pc.onicegatheringstatechange = () => {
        if (pc.iceGatheringState === "complete") {
          this.deps.clearTimeout(t)
          resolve()
        }
      }
    })
    return pc.localDescription?.sdp
  }

  /** Sets up sound with the server without a call or the microphone, and says whether it got through. */
  async check(): Promise<SoundCheck> {
    if (this.checking) return "offline"
    const pc = this.deps.peer()
    let timer: unknown
    const result = new Promise<SoundCheck>((resolve) => {
      this.checking = { pc, done: resolve }
      timer = this.deps.setTimeout(() => resolve("offline"), CHECK_TIMEOUT_MS)
    })
    try {
      const sdp = await this.gathered(pc)
      if (!sdp || !this.send({ type: "check", sdp })) return "offline"
      return await result
    } catch {
      return "offline"
    } finally {
      this.deps.clearTimeout(timer)
      this.checking = undefined
      pc.close()
    }
  }

  async dial(line: string, to: string): Promise<boolean> {
    if (this.snap.pending || myCall(this.snap.calls)) return false
    this.set({ pending: "dial", error: undefined })
    const sdp = await this.offer()
    if (!sdp) return false
    if (!this.send({ type: "dial", line, to, sdp })) {
      this.fail("offline")
      return false
    }
    return true
  }

  async answer(call: string): Promise<boolean> {
    if (this.snap.pending || myCall(this.snap.calls)) return false
    this.set({ pending: "answer", error: undefined })
    const sdp = await this.offer()
    if (!sdp) return false
    if (!this.send({ type: "answer", call, sdp })) {
      this.fail("offline")
      return false
    }
    return true
  }

  decline(call: string) {
    this.send({ type: "decline", call })
  }

  hangup(call: string) {
    this.send({ type: "hangup", call })
    this.endMedia()
    this.set({ pending: undefined })
  }

  hold(call: string, held: boolean) {
    this.send({ type: "hold", call, held })
  }

  digit(call: string, digit: string) {
    if (/^[0-9*#A-D]$/.test(digit)) this.send({ type: "dtmf", call, digit })
  }

  say(call: string, text: string): boolean {
    const words = text.trim()
    if (!words || words.length > MAX_SAY) return false
    return this.send({ type: "say", call, text: words })
  }

  mute(muted: boolean) {
    for (const t of this.mic?.getAudioTracks() ?? []) t.enabled = !muted
    this.set({ muted })
  }

  clearError() {
    this.set({ error: undefined })
  }
}
