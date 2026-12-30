import { describe, expect, test } from "bun:test"
import type { Call } from "./call-wire"
import {
  myCall,
  otherCalls,
  PhoneClient,
  preferG711,
  reconnectDelay,
  ringingCall,
  type CallEarEvent,
  type PeerLike,
  type PhoneDeps,
  type SocketHandlers,
  type SocketLike,
} from "./phone"

const T0 = 1_798_156_800_000

function call(patch: Record<string, unknown> = {}) {
  return {
    id: "tc_1",
    source: { kind: "line", line: "tl_1" },
    direction: "in",
    number: "+14155550142",
    state: "ringing",
    started: T0,
    recording: "off",
    notice: "none",
    may: ["answer", "decline"],
    ...patch,
  }
}

const own = (patch: Record<string, unknown> = {}) =>
  call({
    state: "active",
    answered: T0,
    by: { kind: "device", you: true, name: "Chrome on macOS" },
    may: ["hangup", "media", "hold", "mute", "keys", "say"],
    ...patch,
  })

test("call pickers", () => {
  const ringing = call() as unknown as Call
  const waited = call({ id: "tc_3", wait: "cw_1" }) as unknown as Call
  const mine = own({ id: "tc_2" }) as unknown as Call
  const ended = own({ id: "tc_4", state: "ended" }) as unknown as Call
  expect(ringingCall([waited, ringing])?.id).toBe("tc_1")
  expect(ringingCall([waited])).toBeUndefined()
  expect(myCall([ringing, ended, mine])?.id).toBe("tc_2")
  expect(myCall([ringing, ended])).toBeUndefined()
  expect(otherCalls([ringing, waited, mine, ended]).map((c) => c.id)).toEqual(["tc_1", "tc_3"])
})

test("reconnect backs off and caps", () => {
  expect(reconnectDelay(0)).toBe(1000)
  expect(reconnectDelay(3)).toBe(10000)
  expect(reconnectDelay(99)).toBe(30000)
})

test("preferG711 keeps only G.711 and DTMF, PCMU first", () => {
  const got = preferG711([
    { mimeType: "audio/opus" },
    { mimeType: "audio/PCMA" },
    { mimeType: "audio/telephone-event" },
    { mimeType: "audio/PCMU" },
  ])
  expect(got.map((c) => c.mimeType)).toEqual(["audio/PCMU", "audio/PCMA", "audio/telephone-event"])
})

type Message = Record<string, unknown> & { type: string; req?: number }

class FakeSocket implements SocketLike {
  readyState = 0
  sent: Message[] = []
  h: SocketHandlers | undefined
  listen(h: SocketHandlers) {
    this.h = h
  }
  send(data: string) {
    this.sent.push(JSON.parse(data) as Message)
  }
  close() {
    this.drop(1000)
  }
  drop(code: number) {
    this.readyState = 3
    this.h?.close(code)
  }
  open() {
    this.readyState = 1
    this.h?.open()
    this.push({ type: "welcome", v: 1, time: T0, limits: { returnMs: 20000, soundMs: 8000 } })
  }
  push(m: unknown) {
    this.h?.message(JSON.stringify(m))
  }
  state(calls: unknown[], waits: unknown[] = []) {
    this.push({ type: "state", calls, waits })
  }
  last(): Message {
    return this.sent.at(-1)!
  }
  ok() {
    this.push({ type: "ok", req: this.last().req })
  }
  fail(code: string, reason?: string) {
    this.push({ type: "error", req: this.last().req, code, reason })
  }
}

class FakePeer implements PeerLike {
  localDescription: { sdp: string } | null = null
  iceGatheringState = "new"
  remote: string | undefined
  closed = false
  tracks = 0
  onicegatheringstatechange: (() => void) | null = null
  onstate: ((state: string) => void) | null = null
  ontrack: ((ev: { streams: readonly MediaStream[] }) => void) | null = null
  addTrack() {
    this.tracks++
  }
  async createOffer() {
    return { type: "offer", sdp: "v=0 offer" }
  }
  async setLocalDescription(d: { sdp?: string }) {
    this.localDescription = { sdp: d.sdp ?? "" }
    queueMicrotask(() => {
      this.iceGatheringState = "complete"
      this.onicegatheringstatechange?.()
    })
  }
  async setRemoteDescription(d: { sdp: string }) {
    if (this.closed) throw new Error("closed")
    this.remote = d.sdp
  }
  close() {
    this.closed = true
  }
}

function setup(o: { mic?: boolean; check?: PhoneDeps["check"]; ears?: PhoneDeps["ears"] } = {}) {
  const sockets: FakeSocket[] = []
  const peers: FakePeer[] = []
  const timers = new Map<number, { f: () => void; ms: number }>()
  const allowed = { mic: o.mic ?? true }
  let next = 0
  let stopped = 0
  let now = T0
  const track = {
    enabled: true,
    stop: () => {
      stopped++
    },
  }
  const stream = { getTracks: () => [track], getAudioTracks: () => [track] } as unknown as MediaStream
  const deps: PhoneDeps = {
    id: "0123456789abcdef",
    socket: () => {
      const s = new FakeSocket()
      sockets.push(s)
      return s
    },
    peer: () => {
      const p = new FakePeer()
      peers.push(p)
      return p
    },
    microphone: () => (allowed.mic ? Promise.resolve(stream) : Promise.reject(new Error("denied"))),
    play: () => {},
    ears: o.ears,
    check: o.check ?? (() => Promise.resolve({ sdp: "v=0 answer" })),
    now: () => now,
    setTimeout: (f, ms) => {
      timers.set(++next, { f, ms })
      return next
    },
    clearTimeout: (t) => void timers.delete(t as number),
  }
  const fire = (ms: number) => {
    for (const [id, t] of timers)
      if (t.ms === ms) {
        timers.delete(id)
        t.f()
      }
  }
  const c = new PhoneClient("ws://x/api/v1/calls/device", deps)
  c.start()
  sockets[0]!.open()
  return {
    c,
    ws: () => sockets.at(-1)!,
    sockets,
    peers,
    timers,
    fire,
    track,
    allowed,
    stopped: () => stopped,
    pass: (ms: number) => (now += ms),
  }
}

const flush = () => new Promise((r) => setTimeout(r, 0))

function fakeEars() {
  const did: string[] = []
  let on: ((e: CallEarEvent) => void) | undefined
  const ears = () =>
    Promise.resolve((listener: typeof on & {}) => {
      on = listener
      did.push("open")
      return {
        hear: () => void did.push("hear"),
        pause: (now: boolean) => void did.push(now ? "pause" : "go on"),
        close: () => void did.push("close"),
      }
    })
  return { did, ears, tells: (e: CallEarEvent) => on!(e) }
}

async function talking(o: Parameters<typeof setup>[0] = {}) {
  const e = setup(o)
  e.ws().state([call()])
  const done = e.c.answer("tc_1")
  await flush()
  const req = e.ws().last().req
  e.ws().push({ type: "media", req, call: "tc_1", sdp: "v=0 answer" })
  e.ws().state([own()])
  e.ws().push({ type: "ok", req })
  expect(await done).toBe(true)
  return e
}

describe("PhoneClient", () => {
  test("says hello with the tab's id", () => {
    const e = setup()
    expect(e.ws().sent).toEqual([{ type: "hello", v: 1, id: "0123456789abcdef" }])
    expect(e.c.snapshot().connected).toBe(true)
  })

  test("dials with a gathered offer, applies the answer and ends with the call", async () => {
    const e = setup()
    const done = e.c.dial("tl_1", "+14155550142")
    await flush()
    const sent = e.ws().last()
    expect(sent).toMatchObject({ type: "dial", line: "tl_1", to: "+14155550142", sdp: "v=0 offer" })
    expect(String(sent["key"]).length).toBe(32)
    expect(e.c.snapshot().pending).toBe("dial")
    e.ws().push({ type: "media", req: sent.req, call: "tc_9", sdp: "v=0 answer" })
    e.ws().state([own({ id: "tc_9", direction: "out" })])
    e.ws().push({ type: "ok", req: sent.req })
    expect(await done).toBe(true)
    expect(e.peers[0]!.remote).toBe("v=0 answer")
    expect(e.c.snapshot().pending).toBeUndefined()
    e.c.mute("tc_9", true)
    expect(e.track.enabled).toBe(false)
    expect(e.ws().last()).toMatchObject({ type: "mute", call: "tc_9", on: true })
    e.c.digit("tc_9", "5")
    e.c.digit("tc_9", "x")
    expect(e.ws().last()).toMatchObject({ type: "keys", call: "tc_9", keys: "5" })
    expect(await e.c.dial("tl_1", "+14155550100")).toBe(false)
    expect(e.c.snapshot().error).toBe("busy")
    e.ws().state([])
    expect(e.peers[0]!.closed).toBe(true)
    expect(e.stopped()).toBe(1)
  })

  test("a dial cut off by the connection is repeated with the same key, but not after a minute", async () => {
    const e = setup()
    const done = e.c.dial("tl_1", "+14155550142")
    await flush()
    const key = e.ws().last()["key"]
    e.ws().drop(1006)
    await flush()
    e.fire(1000)
    e.ws().open()
    await flush()
    expect(e.ws().last()).toMatchObject({ type: "dial", key })
    e.ws().drop(1006)
    await flush()
    e.pass(61_000)
    e.fire(60_000)
    expect(await done).toBe(false)
    expect(e.c.snapshot()).toMatchObject({ error: "offline", pending: undefined })
  })

  test("a costly number is dialled only after the owner's yes", async () => {
    const e = setup()
    const first = e.c.dial("tl_1", "+19005550142")
    await flush()
    e.ws().fail("confirm", "premium")
    expect(await first).toBe(false)
    expect(e.c.snapshot().confirm).toEqual({ line: "tl_1", to: "+19005550142", reason: "premium" })
    expect(await e.c.confirmDial(false)).toBe(false)
    expect(e.ws().sent.filter((m) => m.type === "dial")).toHaveLength(1)
    const again = e.c.dial("tl_1", "+19005550142")
    await flush()
    e.ws().fail("confirm", "premium")
    await again
    void e.c.confirmDial(true)
    await flush()
    expect(e.ws().last()).toMatchObject({ type: "dial", confirmed: "premium" })
  })

  test("a call another device took says so and lets the microphone go", async () => {
    const e = setup()
    e.ws().state([call()])
    const done = e.c.answer("tc_1")
    await flush()
    e.ws().fail("taken")
    expect(await done).toBe(false)
    expect(e.c.snapshot().error).toBe("taken")
    expect(e.peers[0]!.closed).toBe(true)
    expect(e.stopped()).toBe(1)
  })

  test("a number given up while it connects is ended and lets the microphone go", async () => {
    const e = setup()
    const done = e.c.dial("tl_1", "+14155550142")
    expect(e.c.snapshot().asking).toEqual({ why: "dial", line: "tl_1", to: "+14155550142" })
    await flush()
    expect(e.c.snapshot().asking).toBeUndefined()
    const { req } = e.ws().last()
    e.c.cancelDial()
    expect(e.c.snapshot()).toMatchObject({ pending: undefined, about: undefined })
    expect(e.stopped()).toBe(1)
    e.ws().push({ type: "media", req, call: "tc_9", sdp: "v=0 answer" })
    await flush()
    e.ws().state([own({ id: "tc_9", direction: "out", may: ["hangup", "media"] })])
    e.ws().push({ type: "ok", req })
    expect(await done).toBe(false)
    await flush()
    expect(e.ws().sent.filter((m) => m.type === "media")).toHaveLength(0)
    expect(e.ws().last()).toMatchObject({ type: "hangup", call: "tc_9" })
  })

  test("a number given up while the connection is gone is ended when it is back", async () => {
    for (const early of [true, false]) {
      const e = setup()
      const done = e.c.dial("tl_1", "+14155550142")
      await flush()
      if (early) e.c.cancelDial()
      e.ws().drop(1006)
      await flush()
      if (!early) e.c.cancelDial()
      e.fire(1000)
      e.ws().open()
      e.ws().state([own({ id: "tc_9", direction: "out", state: "connecting", answered: undefined })])
      expect(await done).toBe(false)
      await flush()
      expect(e.ws().sent.filter((m) => m.type === "media" || m.type === "dial")).toHaveLength(0)
      expect(e.ws().last()).toMatchObject({ type: "hangup", call: "tc_9" })
    }
  })

  test("a second call is answered by ending the first", async () => {
    const e = await talking()
    e.ws().state([own(), call({ id: "tc_2" })])
    void e.c.answer("tc_2")
    await flush()
    expect(e.ws().last()).toMatchObject({ type: "answer", call: "tc_2", end: "tc_1" })
    expect(e.peers[0]!.closed).toBe(false)
    e.ws().fail("gone")
    await flush()
    expect(e.peers[0]!.closed).toBe(false)
    expect(e.stopped()).toBe(0)
  })

  test("reports a refused microphone", async () => {
    const e = setup({ mic: false })
    expect(await e.c.dial("tl_1", "+14155550142")).toBe(false)
    expect(e.c.snapshot().error).toBe("microphone")
    expect(e.c.snapshot().about).toEqual({ why: "dial", line: "tl_1", to: "+14155550142" })
    expect(e.ws().sent).toHaveLength(1)
    e.c.clearError()
    expect(e.c.snapshot()).toMatchObject({ error: undefined, about: undefined })
  })

  test("listens without the microphone and stops when a device takes the call", async () => {
    const e = setup({ mic: false })
    const waited = call({
      wait: "cw_1",
      number: undefined,
      state: "active",
      answered: T0,
      by: { kind: "wait" },
      may: ["listen", "take"],
    })
    e.ws().state([waited])
    const done = e.c.listen("tc_1")
    await flush()
    const req = e.ws().last().req
    e.ws().push({ type: "media", req, call: "tc_1", sdp: "v=0 answer" })
    e.ws().push({ type: "ok", req })
    expect(await done).toBe(true)
    expect(e.c.snapshot().hearing).toBe("tc_1")
    expect(e.peers[0]!.tracks).toBe(0)
    e.ws().state([{ ...waited, by: { kind: "device", name: "Phone" } }])
    expect(e.c.snapshot().hearing).toBeUndefined()
    expect(e.peers[0]!.closed).toBe(true)
  })

  test("the sound comes back after a lost connection", async () => {
    const e = await talking()
    e.ws().drop(1006)
    expect(e.c.snapshot().calls).toHaveLength(1)
    expect(e.peers[0]!.closed).toBe(false)
    e.fire(1000)
    e.ws().open()
    e.ws().state([own({ state: "reconnecting", until: T0 + 20_000 })])
    await flush()
    expect(e.ws().last()).toMatchObject({ type: "media", call: "tc_1" })
    e.ws().ok()
    await flush()
    expect(e.peers[0]!.closed).toBe(true)
    expect(e.peers[1]!.closed).toBe(false)
  })

  test("after a reload the sound waits for a press when the microphone is refused", async () => {
    const e = setup({ mic: false })
    e.ws().state([own()])
    await flush()
    expect(e.c.snapshot().silent).toBe("tc_1")
    e.allowed.mic = true
    void e.c.reconnect("tc_1")
    await flush()
    expect(e.ws().last()).toMatchObject({ type: "media", call: "tc_1" })
  })

  test("hanging up is said again after the connection was cut", async () => {
    const e = await talking()
    e.c.hangup("tc_1")
    expect(e.ws().last()).toMatchObject({ type: "hangup", call: "tc_1" })
    expect(e.stopped()).toBe(1)
    e.ws().drop(1006)
    e.fire(1000)
    e.ws().open()
    e.ws().state([own({ state: "reconnecting", until: T0 + 20_000 })])
    await flush()
    expect(e.ws().last()).toMatchObject({ type: "hangup", call: "tc_1" })
    expect(e.ws().sent.some((m) => m.type === "media")).toBe(false)
  })

  test("a copy of the tab stops this one until it is asked back", () => {
    const e = setup()
    e.ws().state([call()])
    e.ws().drop(4002)
    expect(e.c.snapshot()).toMatchObject({ connected: false, stopped: "replaced", calls: [] })
    expect(e.timers.size).toBe(0)
    e.c.comeBack()
    expect(e.sockets).toHaveLength(2)
    e.ws().drop(4001)
    expect(e.c.snapshot().stopped).toBe("version")
    e.c.comeBack()
    e.ws().drop(4003)
    expect(e.c.snapshot().stopped).toBeUndefined()
    expect(e.timers.size).toBe(0)
  })

  test("reconnects after the socket closes and drops calls that are not its own", () => {
    const e = setup()
    e.ws().state([call()])
    e.ws().drop(1006)
    expect(e.c.snapshot()).toMatchObject({ connected: false, calls: [] })
    e.fire(1000)
    expect(e.sockets).toHaveLength(2)
    e.c.stop()
    expect(e.timers.size).toBe(0)
  })

  test("keeps the captions of listed calls and says typed text", async () => {
    const e = await talking()
    const ws = e.ws()
    ws.push({ type: "caption", call: "tc_1", text: "please hold" })
    expect(e.c.snapshot().captions.map((c) => c.text)).toEqual(["please hold"])
    ws.push({ type: "caption", call: "tc_1", code: "consent" })
    expect(e.c.snapshot().captionProblem).toEqual({ call: "tc_1", code: "consent" })
    expect(e.c.say("tc_1", "  I will type  ")).toBe(true)
    expect(ws.last()).toMatchObject({ type: "say", call: "tc_1", text: "I will type" })
    ws.fail("consent")
    await flush()
    expect(e.c.snapshot().error).toBe("speakCloud")
    expect(e.c.say("tc_1", " ")).toBe(false)
    expect(e.c.say("tc_1", "x".repeat(1001))).toBe(false)
    ws.state([call({ id: "tc_2" })])
    ws.push({ type: "caption", call: "tc_2", text: "hello" })
    expect(e.c.snapshot().captions.map((c) => c.call)).toEqual(["tc_2"])
  })

  test("checks the sound without a call or the microphone", async () => {
    const e = setup({ mic: false })
    for (const [state, want] of [
      ["connected", "ok"],
      ["failed", "media"],
    ] as const) {
      const result = e.c.check()
      await flush()
      expect(await e.c.check()).toBe("offline")
      const pc = e.peers.at(-1)!
      expect(pc.remote).toBe("v=0 answer")
      pc.onstate?.(state)
      expect(await result).toBe(want)
      expect(pc.closed).toBe(true)
    }
    const slow = e.c.check()
    await flush()
    e.fire(8000)
    expect(await slow).toBe("media")
    expect(e.c.snapshot().error).toBeUndefined()
  })

  test("a refused check says why", async () => {
    for (const why of ["failed", "offline"] as const) {
      const e = setup({ check: () => Promise.resolve(why) })
      expect(await e.c.check()).toBe(why)
      expect(e.peers[0]!.closed).toBe(true)
    }
  })

  test("ignores garbage from the server", () => {
    const e = setup()
    e.ws().h?.message("{oops")
    e.ws().h?.message(42)
    expect(e.c.snapshot().calls).toEqual([])
  })
})

describe("captions this device writes", () => {
  const heard = { streams: [{} as MediaStream] }

  test("the server is told so, and the words come from the device until the call ends", async () => {
    const f = fakeEars()
    const e = await talking({ ears: f.ears })
    expect(e.ws().sent.find((m) => m.type === "answer")).toMatchObject({ captions: "device" })
    expect(f.did).toEqual([])
    e.peers[0]!.ontrack!(heard)
    expect(f.did).toEqual(["open", "go on", "hear"])
    f.tells({ type: "words", text: "good" })
    expect(e.c.snapshot().words).toEqual({ call: "tc_1", text: "good" })
    f.tells({ type: "caption", text: "Good morning" })
    expect(e.c.snapshot()).toMatchObject({ words: undefined, captions: [{ call: "tc_1", text: "Good morning" }] })
    f.tells({ type: "words", text: "and" })
    f.tells({ type: "words", text: "" })
    expect(e.c.snapshot().words).toBeUndefined()
    e.ws().state([])
    expect(f.did.at(-1)).toBe("close")
  })

  test("a server that says no stops it, also for new sound of the same track", async () => {
    const f = fakeEars()
    const e = await talking({ ears: f.ears })
    e.peers[0]!.ontrack!(heard)
    f.tells({ type: "words", text: "good" })
    e.ws().push({ type: "caption", call: "tc_1", code: "consent" })
    expect(f.did.at(-1)).toBe("close")
    expect(e.c.snapshot()).toMatchObject({ words: undefined, captionProblem: { call: "tc_1", code: "consent" } })
    e.peers[0]!.ontrack!(heard)
    expect(f.did.filter((d) => d === "open")).toHaveLength(1)
  })

  test("nothing is written while the caller is told, or while the call is held", async () => {
    const f = fakeEars()
    const e = await talking({ ears: f.ears })
    e.ws().state([own({ notice: "playing" })])
    e.peers[0]!.ontrack!(heard)
    e.ws().state([own({ notice: "played" })])
    e.ws().state([own({ notice: "played", held: true })])
    expect(f.did).toEqual(["open", "pause", "hear", "go on", "pause"])
    e.ws().state([own({ notice: "failed" })])
    expect(f.did.at(-1)).toBe("pause")
  })

  test("without it, or while a call is only heard, the server writes", async () => {
    const e = await talking({ ears: () => Promise.reject(new Error("no file")) })
    expect(e.ws().sent.find((m) => m.type === "answer")).not.toHaveProperty("captions")
    const f = fakeEars()
    const other = setup({ ears: f.ears })
    other.ws().state([call({ by: { kind: "agent" }, may: ["listen"] })])
    void other.c.listen("tc_1")
    await flush()
    expect(other.ws().last()).toMatchObject({ type: "listen" })
    expect(other.ws().last()).not.toHaveProperty("captions")
  })
})
