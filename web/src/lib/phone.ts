import {
  CALL_VERSION,
  closeCodes,
  MAX_SAY,
  readServerMessage,
  returns,
  type Call,
  type CallErrorCode,
  type ConfirmReason,
  type OpenWait,
  type ServerMessage,
} from "./call-wire"

export const DEVICE_PATH = "/api/v1/calls/device"
export const GATHER_TIMEOUT_MS = 3000
export const CHECK_TIMEOUT_MS = 8000
export const REPEAT_DIAL_MS = 60_000
export const RESTORE_MS = 1000
export const RECONNECT_MS = [1000, 2000, 5000, 10000, 30000] as const
const MAX_CAPTIONS = 100

export type SoundCheck = "ok" | "media" | "failed" | "offline"
export type PhoneProblem = CallErrorCode | "offline" | "microphone" | "speakUnset" | "speakCloud" | "speakFailed"
export type Stopped = "replaced" | "version" | "failed"

export interface CallCaption {
  id: string
  call: string
  text: string
  at: number
}

export function ringingCall(calls: readonly Call[]): Call | undefined {
  return calls.find((c) => c.state === "ringing" && c.may.includes("answer") && c.wait === undefined)
}

export function myCall(calls: readonly Call[]): Call | undefined {
  return calls.find((c) => c.state !== "ended" && c.by?.you === true)
}

/** Calls this tab does not have: a ringing one beside its own, one a task, a wait or another device has. */
export function otherCalls(calls: readonly Call[]): Call[] {
  return calls.filter((c) => c.state !== "ended" && c.by?.you !== true)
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

/** 32 random characters, for the id of a tab and the key of a dial. */
export function randomId(): string {
  return [...crypto.getRandomValues(new Uint8Array(16))].map((b) => b.toString(16).padStart(2, "0")).join("")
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
  close: (code: number) => void
}

export interface PeerLike {
  addTrack(track: MediaStreamTrack, stream: MediaStream): unknown
  createOffer(): Promise<{ type: string; sdp?: string }>
  setLocalDescription(d: { type: string; sdp?: string }): Promise<void>
  setRemoteDescription(d: { type: "answer"; sdp: string }): Promise<void>
  readonly localDescription: { sdp: string } | null
  readonly iceGatheringState: string
  onicegatheringstatechange: (() => void) | null
  onstate: ((state: string) => void) | null
  ontrack: ((ev: { streams: readonly MediaStream[] }) => void) | null
  close(): void
}

export interface PhoneDeps {
  /** The random id of this tab, the same after a reload. */
  id: string
  socket: (url: string) => SocketLike
  peer: () => PeerLike
  microphone: () => Promise<MediaStream>
  play: (stream: MediaStream | null) => void
  /** Opens captions of a call when this device writes them, and nothing when the server does. */
  ears?: () => Promise<OpenCallEar | undefined>
  /** Answers sound without a call: the server's half, or why there is none. */
  check: (sdp: string) => Promise<{ sdp: string } | "failed" | "offline">
  now: () => number
  setTimeout: (f: () => void, ms: number) => unknown
  clearTimeout: (t: unknown) => void
}

export type CallEarEvent =
  | { type: "words"; text: string }
  | { type: "caption"; text: string }
  | { type: "problem"; code: "consent" | "unset" | "failed" }

export interface CallEar {
  hear: (stream: MediaStream) => void
  /** Nothing is written down while the caller is still told about it, or while the call is held. */
  pause: (on: boolean) => void
  close: () => void
}

export type OpenCallEar = (on: (e: CallEarEvent) => void) => CallEar

export interface PhoneSnapshot {
  connected: boolean
  stopped?: Stopped
  calls: Call[]
  waits: OpenWait[]
  /** The server's clock minus this browser's. */
  clockMs: number
  error?: PhoneProblem
  /** What is being connected, or was when the error came. */
  about?: PhoneAct
  pending?: SoundFor
  /** What the browser is asked for the microphone for. */
  asking?: PhoneAct
  /** The call this tab hears without a voice in it. */
  hearing?: string
  /** The own call whose sound needs a press to come back. */
  silent?: string
  /** A number that needs the owner's yes. */
  confirm?: { line: string; to: string; reason: ConfirmReason }
  captions: CallCaption[]
  /** What is being said now, while this device writes the captions. */
  words?: { call: string; text: string }
  captionProblem?: { call: string; code: string }
}

export type PhoneAct = { why: Exclude<SoundFor, "dial">; call: string } | { why: "dial"; line: string; to: string }

export type SoundFor = "dial" | "answer" | "take" | "listen" | "media"

/** Adds a caption of a call and keeps the newest of the calls still listed. */
export function withCaption(list: readonly CallCaption[], c: CallCaption, live: readonly Call[]): CallCaption[] {
  const ids = new Set(live.map((l) => l.id))
  const next = [...list.filter((x) => ids.has(x.call)), c]
  return next.length > MAX_CAPTIONS ? next.slice(next.length - MAX_CAPTIONS) : next
}

type Reply = { ok: true } | { ok: false; code: PhoneProblem | "replaced"; reason?: ConfirmReason }

interface Waiting {
  done: (r: Reply) => void
  sound?: Sound
}

interface Sound {
  pc: PeerLike
  stream: MediaStream | null
  hears: boolean
  broken: boolean
  call?: string
  ears?: OpenCallEar
}

const none: Pick<PhoneSnapshot, "calls" | "waits" | "captions" | "captionProblem"> = {
  calls: [],
  waits: [],
  captions: [],
  captionProblem: undefined,
}

export class PhoneClient {
  private ws: SocketLike | undefined
  private sound: Sound | undefined
  private trying: Sound | undefined
  private mic: MediaStream | undefined
  private ear: { call: string; ear: CallEar } | undefined
  private snap: PhoneSnapshot = { connected: false, clockMs: 0, ...none }
  private captionCount = 0
  private listeners = new Set<() => void>()
  private waiting = new Map<number, Waiting>()
  private online = new Set<(back: boolean) => void>()
  private req = 0
  private dialling = 0
  private attempt = 0
  private timer: unknown
  private restoring: unknown
  private leaving: { call: string; ws: SocketLike | undefined } | undefined
  private closed = false
  /** A dial the owner gave up, until the server has answered it. */
  private dropping = false
  /** The line of a dial given up while the connection was gone: the server may have made a call of it. */
  private orphan: string | undefined
  private checking = false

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
    this.deps.clearTimeout(this.restoring)
    this.endSound()
    this.ws?.close()
    this.gone()
    this.back(false)
  }

  /** Calls ring in this tab again after another one with the same id took over. */
  comeBack() {
    if (this.closed || this.ws) return
    this.set({ stopped: undefined })
    this.connect()
  }

  private connect() {
    const ws = this.deps.socket(this.url)
    this.ws = ws
    ws.listen({
      open: () => ws.send(JSON.stringify({ type: "hello", v: CALL_VERSION, id: this.deps.id })),
      message: (data) => {
        if (this.ws === ws && typeof data === "string") this.receive(readServerMessage(data))
      },
      close: (code) => {
        if (this.ws !== ws) return
        this.gone()
        if (this.closed) return
        if (returns(code)) {
          const kept = this.snap.calls.filter((c) => c.id === this.sound?.call || c.by?.you)
          this.set({ connected: false, calls: kept, waits: [] })
          this.timer = this.deps.setTimeout(() => this.connect(), reconnectDelay(this.attempt++))
          return
        }
        const why = { [closeCodes.replaced]: "replaced", [closeCodes.version]: "version" } as const
        this.endSound()
        this.set({
          connected: false,
          ...none,
          stopped: code === closeCodes.signedOut ? undefined : (why[code] ?? "failed"),
        })
        this.back(false)
      },
    })
  }

  private gone() {
    this.ws = undefined
    const cut = [...this.waiting.values()]
    this.waiting.clear()
    for (const w of cut) w.done({ ok: false, code: "offline" })
  }

  private back(ok: boolean) {
    const all = [...this.online]
    this.online.clear()
    for (const f of all) f(ok)
  }

  private whenBack(ms: number): Promise<boolean> {
    if (this.snap.connected) return Promise.resolve(true)
    if (this.closed || this.snap.stopped || ms <= 0) return Promise.resolve(false)
    return new Promise((resolve) => {
      const t = this.deps.setTimeout(() => {
        this.online.delete(done)
        resolve(false)
      }, ms)
      const done = (ok: boolean) => {
        this.deps.clearTimeout(t)
        resolve(ok)
      }
      this.online.add(done)
    })
  }

  private ask(message: { type: string } & Record<string, unknown>, sound?: Sound): Promise<Reply> {
    const ws = this.ws
    if (!ws || ws.readyState !== 1 || !this.snap.connected) return Promise.resolve({ ok: false, code: "offline" })
    const req = ++this.req
    return new Promise((done) => {
      this.waiting.set(req, { done, sound })
      ws.send(JSON.stringify({ ...message, req }))
    })
  }

  private tell(message: { type: string } & Record<string, unknown>) {
    void this.ask(message).then((r) => {
      if (!r.ok && r.code !== "gone" && r.code !== "replaced") this.set({ error: r.code, about: undefined })
    })
  }

  private answered(req: number, r: Reply) {
    const w = this.waiting.get(req)
    this.waiting.delete(req)
    w?.done(r)
  }

  private receive(m: ServerMessage | undefined) {
    switch (m?.type) {
      case "welcome":
        this.attempt = 0
        this.set({
          connected: true,
          error: undefined,
          about: undefined,
          stopped: undefined,
          clockMs: m.time - this.deps.now(),
        })
        this.back(true)
        return
      case "state":
        this.see(m.calls, m.waits)
        return
      case "media": {
        const { req, call, sdp } = m
        const sound = this.waiting.get(req)?.sound
        if (!sound) return
        sound.call = call
        sound.pc
          .setRemoteDescription({ type: "answer", sdp })
          .catch(() => this.answered(req, { ok: false, code: "sound" }))
        return
      }
      case "ok":
        this.answered(m.req, { ok: true })
        return
      case "error":
        this.answered(m.req, { ok: false, code: m.code, reason: m.reason })
        return
      case "caption":
        if (m.text) this.caption(m.call, m.text)
        else if (m.code) this.noCaptions(m.call, m.code)
    }
  }

  private caption(call: string, text: string) {
    const c = { id: `k${++this.captionCount}`, call, text, at: this.deps.now() }
    this.set({
      captions: withCaption(this.snap.captions, c, this.snap.calls),
      captionProblem: undefined,
      words: undefined,
    })
  }

  private noCaptions(call: string, code: string) {
    if (code === "consent") {
      for (const s of [this.sound, this.trying]) if (s?.call === call) s.ears = undefined
      if (this.ear?.call === call) this.endEar()
    }
    this.set({ captionProblem: { call, code }, words: undefined })
  }

  /** Writes down what the other side says, where this device does that. New sound of the same call goes on with it. */
  private listenTo(sound: Sound) {
    const { call, ears, stream } = sound
    if (!ears || !call || this.ear?.call !== call) this.endEar()
    if (!ears || !call || !stream) return
    this.ear ??= {
      call,
      ear: ears((e) => {
        if (e.type === "caption") this.caption(call, e.text)
        else if (e.type === "words") this.set({ words: e.text ? { call, text: e.text } : undefined })
        else this.noCaptions(call, e.code)
      }),
    }
    this.pauseEar()
    this.ear.ear.hear(stream)
  }

  private pauseEar() {
    const c = this.snap.calls.find((x) => x.id === this.ear?.call)
    this.ear?.ear.pause(!c || c.notice === "playing" || c.notice === "failed" || c.held)
  }

  private endEar() {
    this.ear?.ear.close()
    this.ear = undefined
    if (this.snap.words) this.set({ words: undefined })
  }

  private see(calls: Call[], waits: OpenWait[]) {
    this.set({ calls, waits })
    const mine = myCall(calls)
    for (const t of this.mic?.getAudioTracks() ?? []) t.enabled = !mine?.muted
    this.pauseEar()
    const c = calls.find((x) => x.id === this.sound?.call)
    if (this.sound && !(c && c.state !== "ended" && (c.by?.you || (this.sound.hears && c.by?.kind !== "device"))))
      this.endSound()
    if (this.snap.silent && mine?.id !== this.snap.silent) this.set({ silent: undefined })
    if (this.leaving && this.leaving.call !== mine?.id) this.leaving = undefined
    if (this.leaving && this.leaving.ws !== this.ws) this.leave(this.leaving.call)
    if (this.orphan && mine?.direction === "out" && mine.line === this.orphan) this.leave(mine.id)
    this.orphan = undefined
    this.restore()
  }

  /** Connects the sound of the own call again after a reload, a lost connection or lost sound. */
  private restore() {
    const c = myCall(this.snap.calls)
    if (!c || !this.snap.connected || this.snap.pending || this.closed || this.dropping) return
    if (!c.may.includes("media") || c.id === this.leaving?.call || c.id === this.snap.silent) return
    if (this.sound?.call === c.id && !this.sound.broken && c.state !== "reconnecting") return
    void this.reconnect(c.id)
  }

  async reconnect(call: string): Promise<void> {
    this.set({ silent: undefined })
    const r = await this.connectSound({ why: "media", call }, (sdp) => ({ type: "media", call, sdp }))
    if (r.ok || r.code === "replaced" || r.code === "gone" || r.code === "taken") return
    if (r.code === "microphone") {
      this.set({ silent: call, error: "microphone", about: { why: "media", call } })
      return
    }
    this.deps.clearTimeout(this.restoring)
    this.restoring = this.deps.setTimeout(() => this.restore(), RESTORE_MS)
  }

  private endTrying() {
    if (!this.trying) return
    this.trying.pc.close()
    this.trying = undefined
    this.set({ pending: undefined, asking: undefined })
  }

  private endSound() {
    this.endTrying()
    this.sound?.pc.close()
    this.sound = undefined
    this.endEar()
    this.releaseMicrophone()
    this.deps.play(null)
    if (this.snap.hearing) this.set({ hearing: undefined })
  }

  private releaseMicrophone() {
    if ((this.sound && !this.sound.hears) || (this.trying && !this.trying.hears)) return
    for (const t of this.mic?.getTracks() ?? []) t.stop()
    this.mic = undefined
  }

  /** Sets up new sound for a request. The sound there is stays until the new one works. */
  private async connectSound(
    act: PhoneAct,
    message: (sdp: string) => { type: string } & Record<string, unknown>,
  ): Promise<Reply> {
    this.endTrying()
    const { why } = act
    const pc = this.deps.peer()
    const sound: Sound = { pc, stream: null, hears: why === "listen", broken: false }
    this.trying = sound
    this.set({ pending: why, error: undefined, about: act })
    pc.ontrack = (ev) => {
      sound.stream = ev.streams[0] ?? null
      if (this.sound !== sound) return
      this.deps.play(sound.stream)
      this.listenTo(sound)
    }
    pc.onstate = (state) => {
      if (state !== "failed") return
      sound.broken = true
      if (this.sound !== sound) return
      if (sound.hears) this.endSound()
      else this.restore()
    }
    const r = await this.offer(sound, act, message)
    if (this.trying !== sound) {
      pc.close()
      if (act.why === "dial") {
        this.dropping = false
        if (sound.call) this.leave(sound.call)
        else if (!r.ok && r.code === "offline") this.orphan = act.line
      }
      return { ok: false, code: "replaced" }
    }
    this.trying = undefined
    if (r.ok) {
      this.sound?.pc.close()
      this.sound = sound
      this.deps.play(sound.stream)
      this.listenTo(sound)
      this.releaseMicrophone()
      const muted = myCall(this.snap.calls)?.muted === true
      for (const t of this.mic?.getAudioTracks() ?? []) t.enabled = !muted
      this.set({ pending: undefined, hearing: sound.hears ? sound.call : undefined })
      return r
    }
    pc.close()
    this.releaseMicrophone()
    this.set({ pending: undefined })
    return r
  }

  private async offer(
    sound: Sound,
    act: PhoneAct,
    message: (sdp: string) => { type: string } & Record<string, unknown>,
  ): Promise<Reply> {
    if (!sound.hears) {
      try {
        if (!this.mic) this.set({ asking: act })
        const mic = this.mic ?? (await this.deps.microphone())
        if (this.trying !== sound) {
          if (mic !== this.mic) for (const t of mic.getTracks()) t.stop()
          return { ok: false, code: "replaced" }
        }
        this.mic = mic
        for (const t of mic.getAudioTracks()) sound.pc.addTrack(t, mic)
      } catch {
        return { ok: false, code: "microphone" }
      } finally {
        if (this.snap.asking === act) this.set({ asking: undefined })
      }
    }
    try {
      const [sdp, ears] = await Promise.all([
        this.gathered(sound.pc),
        sound.hears ? undefined : this.deps.ears?.().catch(() => undefined),
      ])
      if (!sdp || this.trying !== sound) return { ok: false, code: "sound" }
      sound.ears = ears
      return await this.ask({ ...message(sdp), captions: ears && "device" }, sound)
    } catch {
      return { ok: false, code: "sound" }
    }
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
    this.checking = true
    const pc = this.deps.peer()
    let timer: unknown
    try {
      const sdp = await this.gathered(pc)
      if (!sdp) return "offline"
      const got = await this.deps.check(sdp)
      if (typeof got === "string") return got
      const result = new Promise<SoundCheck>((resolve) => {
        pc.onstate = (state) => {
          if (state === "connected") resolve("ok")
          if (state === "failed") resolve("media")
        }
        timer = this.deps.setTimeout(() => resolve("media"), CHECK_TIMEOUT_MS)
      })
      await pc.setRemoteDescription({ type: "answer", sdp: got.sdp })
      return await result
    } catch {
      return "offline"
    } finally {
      this.deps.clearTimeout(timer)
      this.checking = false
      pc.close()
    }
  }

  private failed(r: Reply, about: PhoneAct): boolean {
    if (!r.ok && r.code !== "replaced") this.set({ error: r.code, about })
    return r.ok
  }

  async dial(line: string, to: string, confirmed?: ConfirmReason): Promise<boolean> {
    if (this.snap.pending) return false
    const why = !this.snap.connected ? "offline" : myCall(this.snap.calls) || this.snap.hearing ? "busy" : undefined
    const about: PhoneAct = { why: "dial", line, to }
    this.set({ confirm: undefined, error: why, about: why && about })
    if (why) return false
    const mine = ++this.dialling
    const key = randomId()
    const until = this.deps.now() + REPEAT_DIAL_MS
    for (;;) {
      const r = await this.connectSound(about, (sdp) => ({ type: "dial", key, line, to, sdp, confirmed }))
      if (!r.ok && r.code === "confirm" && r.reason) {
        this.set({ confirm: { line, to, reason: r.reason } })
        return false
      }
      if (r.ok || r.code !== "offline") return this.failed(r, about)
      this.set({ pending: "dial" })
      const back = await this.whenBack(until - this.deps.now())
      if (mine !== this.dialling) return false
      if (back) continue
      this.set({ pending: undefined })
      return this.failed(r, about)
    }
  }

  confirmDial(yes: boolean): Promise<boolean> {
    const c = this.snap.confirm
    this.set({ confirm: undefined })
    return c && yes ? this.dial(c.line, c.to, c.reason) : Promise.resolve(false)
  }

  /** Answers a call; one this tab already has or hears ends for it. */
  async answer(call: string): Promise<boolean> {
    if (this.snap.pending) return false
    const end = myCall(this.snap.calls)?.id ?? this.snap.hearing
    const about: PhoneAct = { why: "answer", call }
    return this.failed(await this.connectSound(about, (sdp) => ({ type: "answer", call, sdp, end })), about)
  }

  async take(call: string): Promise<boolean> {
    if (this.snap.pending) return false
    const about: PhoneAct = { why: "take", call }
    return this.failed(await this.connectSound(about, (sdp) => ({ type: "take", call, sdp })), about)
  }

  async listen(call: string): Promise<boolean> {
    if (this.snap.pending) return false
    const about: PhoneAct = { why: "listen", call }
    return this.failed(await this.connectSound(about, (sdp) => ({ type: "listen", call, sdp })), about)
  }

  stopListening() {
    if (this.snap.hearing) this.endSound()
  }

  decline(call: string) {
    this.tell({ type: "decline", call })
  }

  /** Gives up a number that is still being dialled. The server ends what it has made of it. */
  cancelDial() {
    this.dialling++
    const call = myCall(this.snap.calls)?.id
    if (call) return this.hangup(call)
    this.dropping = this.trying !== undefined
    if (!this.trying && this.snap.about?.why === "dial") this.orphan = this.snap.about.line
    this.endTrying()
    this.releaseMicrophone()
    this.set({ pending: undefined, about: undefined })
  }

  private leave(call: string) {
    this.leaving = { call, ws: this.ws }
    this.tell({ type: "hangup", call })
  }

  hangup(call: string) {
    if (myCall(this.snap.calls)?.id === call) {
      this.dialling++
      this.leave(call)
      this.endSound()
      this.set({ pending: undefined })
    } else this.tell({ type: "hangup", call })
  }

  hold(call: string, on: boolean) {
    this.tell({ type: "hold", call, on })
  }

  mute(call: string, on: boolean) {
    for (const t of this.mic?.getAudioTracks() ?? []) t.enabled = !on
    this.tell({ type: "mute", call, on })
  }

  record(call: string, on: boolean) {
    this.tell({ type: "record", call, on })
  }

  digit(call: string, digit: string) {
    if (/^[0-9*#A-D]$/.test(digit)) this.tell({ type: "keys", call, keys: digit })
  }

  say(call: string, words: string): boolean {
    const text = words.trim()
    if (!text || text.length > MAX_SAY || !this.snap.connected) return false
    void this.ask({ type: "say", call, text }).then((r) => {
      if (r.ok) return
      const codes: Partial<Record<string, PhoneProblem>> = {
        unset: "speakUnset",
        consent: "speakCloud",
        failed: "speakFailed",
      }
      this.set({ error: codes[r.code] ?? (r.code === "replaced" ? "failed" : r.code) })
    })
    return true
  }

  clearError() {
    this.set({ error: undefined, about: undefined })
  }
}
