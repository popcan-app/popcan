import { describe, expect, test } from "bun:test"
import {
  myCall,
  parsePhoneMessage,
  PhoneClient,
  preferG711,
  reconnectDelay,
  ringingCall,
  type PeerLike,
  type PhoneDeps,
  type SocketHandlers,
  type SocketLike,
} from "./phone"

const call = {
  id: "tc_1",
  line: "tl_1",
  peer: "+15550142",
  direction: "in",
  status: "ringing",
  started: 1,
  mine: false,
}

describe("parsePhoneMessage", () => {
  test("reads captions of a call", () => {
    expect(parsePhoneMessage(JSON.stringify({ type: "caption", call: "tc_1", text: "hi" }))).toEqual({
      type: "caption",
      call: "tc_1",
      text: "hi",
      code: undefined,
    })
    expect(parsePhoneMessage(JSON.stringify({ type: "caption", call: "tc_1" }))).toBeUndefined()
    expect(parsePhoneMessage(JSON.stringify({ type: "caption", text: "hi" }))).toBeUndefined()
  })

  test("accepts state, answer and error", () => {
    expect(parsePhoneMessage(JSON.stringify({ type: "state", calls: [call] }))).toEqual({
      type: "state",
      calls: [{ ...call, name: undefined, answered: undefined, by: undefined }] as never,
    })
    expect(parsePhoneMessage('{"type":"state"}')).toEqual({ type: "state", calls: [] })
    expect(parsePhoneMessage('{"type":"answer","call":"tc_1","sdp":"v=0"}')).toEqual({
      type: "answer",
      call: "tc_1",
      sdp: "v=0",
    })
    expect(parsePhoneMessage('{"type":"error","code":"busy"}')).toEqual({
      type: "error",
      code: "busy",
      call: undefined,
    })
  })

  test("refuses hostile or malformed messages", () => {
    const bad = [
      "",
      "not json",
      "null",
      "[]",
      '{"type":"unknown"}',
      '{"type":"answer","call":"tc_1","sdp":""}',
      JSON.stringify({ type: "answer", call: "x".repeat(65), sdp: "v=0" }),
      JSON.stringify({ type: "state", calls: [{ ...call, direction: "sideways" }] }),
      JSON.stringify({ type: "state", calls: [{ ...call, status: "<b>" }] }),
      JSON.stringify({ type: "state", calls: [{ ...call, name: "n".repeat(201) }] }),
      JSON.stringify({ type: "state", calls: Array.from({ length: 33 }, () => call) }),
      JSON.stringify({ type: "error", code: 5 }),
    ]
    for (const b of bad) expect(parsePhoneMessage(b)).toBeUndefined()
  })
})

test("call pickers", () => {
  const mine = { ...call, id: "tc_2", status: "active", mine: true } as never
  expect(ringingCall([call as never])?.id).toBe("tc_1")
  expect(myCall([call as never, mine])?.id).toBe("tc_2")
  expect(myCall([call as never])).toBeUndefined()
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

class FakeSocket implements SocketLike {
  readyState = 0
  sent: unknown[] = []
  h: SocketHandlers | undefined
  listen(h: SocketHandlers) {
    this.h = h
  }
  send(data: string) {
    this.sent.push(JSON.parse(data))
  }
  close() {
    this.readyState = 3
    this.h?.close()
  }
  open() {
    this.readyState = 1
    this.h?.open()
  }
  push(m: unknown) {
    this.h?.message(JSON.stringify(m))
  }
}

class FakePeer implements PeerLike {
  localDescription: { sdp: string } | null = null
  iceGatheringState = "new"
  remote: string | undefined
  closed = false
  onicegatheringstatechange: (() => void) | null = null
  ontrack: ((ev: { streams: readonly MediaStream[] }) => void) | null = null
  addTrack() {
    return undefined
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
    this.remote = d.sdp
  }
  close() {
    this.closed = true
  }
}

function setup(micFails = false) {
  const sockets: FakeSocket[] = []
  const peers: FakePeer[] = []
  const timers: (() => void)[] = []
  let stopped = 0
  const track = {
    enabled: true,
    stop: () => {
      stopped++
    },
  }
  const stream = { getTracks: () => [track], getAudioTracks: () => [track] } as unknown as MediaStream
  const deps: PhoneDeps = {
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
    microphone: () => (micFails ? Promise.reject(new Error("denied")) : Promise.resolve(stream)),
    play: () => {},
    setTimeout: (f) => {
      timers.push(f)
      return timers.length
    },
    clearTimeout: () => {},
  }
  const c = new PhoneClient("ws://x/api/v1/calls/live", deps)
  c.start()
  sockets[0]?.open()
  return { c, sockets, peers, timers, track, stopped: () => stopped }
}

const flush = () => new Promise((r) => setTimeout(r, 0))

describe("PhoneClient", () => {
  test("dials with a gathered offer and applies the answer", async () => {
    const e = setup()
    const ws = e.sockets[0]!
    expect(await e.c.dial("tl_1", "+15550142")).toBe(true)
    expect(ws.sent).toEqual([{ type: "dial", line: "tl_1", to: "+15550142", sdp: "v=0 offer" }])
    ws.push({ type: "answer", call: "tc_9", sdp: "v=0 answer" })
    await flush()
    expect(e.peers[0]!.remote).toBe("v=0 answer")
    expect(e.c.snapshot().pending).toBeUndefined()
    ws.push({ type: "state", calls: [{ ...call, id: "tc_9", direction: "out", status: "active", mine: true }] })
    e.c.mute(true)
    expect(e.track.enabled).toBe(false)
    e.c.digit("tc_9", "5")
    e.c.digit("tc_9", "x")
    expect(ws.sent.at(-1)).toEqual({ type: "dtmf", call: "tc_9", digit: "5" })
    expect(await e.c.dial("tl_1", "+15550100")).toBe(false)
    ws.push({ type: "state", calls: [] })
    expect(e.peers[0]!.closed).toBe(true)
    expect(e.stopped()).toBe(1)
  })

  test("answers a ringing call", async () => {
    const e = setup()
    const ws = e.sockets[0]!
    ws.push({ type: "state", calls: [call] })
    expect(e.c.snapshot().calls).toHaveLength(1)
    expect(await e.c.answer("tc_1")).toBe(true)
    expect(ws.sent[0]).toEqual({ type: "answer", call: "tc_1", sdp: "v=0 offer" })
    ws.push({ type: "error", call: "tc_1", code: "taken" })
    await flush()
    expect(e.c.snapshot().error).toBe("taken")
    expect(e.peers[0]!.closed).toBe(true)
  })

  test("reports a refused microphone", async () => {
    const e = setup(true)
    expect(await e.c.dial("tl_1", "+15550142")).toBe(false)
    expect(e.c.snapshot().error).toBe("microphone")
    expect(e.sockets[0]!.sent).toHaveLength(0)
  })

  test("reconnects after the socket closes and drops calls", () => {
    const e = setup()
    e.sockets[0]!.push({ type: "state", calls: [call] })
    e.sockets[0]!.close()
    expect(e.c.snapshot()).toMatchObject({ connected: false, calls: [] })
    e.timers[0]!()
    expect(e.sockets).toHaveLength(2)
    e.c.stop()
    expect(e.timers).toHaveLength(1)
  })

  test("keeps the captions of live calls and says typed text", async () => {
    const e = setup()
    const ws = e.sockets[0]!
    ws.push({ type: "state", calls: [{ ...call, status: "active", mine: true }] })
    ws.push({ type: "caption", call: "tc_1", text: "please hold" })
    await flush()
    expect(e.c.snapshot().captions.map((c) => c.text)).toEqual(["please hold"])
    ws.push({ type: "caption", call: "tc_1", code: "consent" })
    await flush()
    expect(e.c.snapshot().captionProblem).toEqual({ call: "tc_1", code: "consent" })
    expect(e.c.say("tc_1", "  I will type  ")).toBe(true)
    expect(ws.sent.at(-1)).toEqual({ type: "say", call: "tc_1", text: "I will type" })
    expect(e.c.say("tc_1", " ")).toBe(false)
    expect(e.c.say("tc_1", "x".repeat(1001))).toBe(false)
    ws.push({ type: "state", calls: [{ ...call, id: "tc_2" }] })
    ws.push({ type: "caption", call: "tc_2", text: "hello" })
    await flush()
    expect(e.c.snapshot().captions.map((c) => c.call)).toEqual(["tc_2"])
  })

  test("checks the sound without a call or the microphone", async () => {
    const e = setup(true)
    const ws = e.sockets[0]!
    for (const [code, want] of [
      ["ok", "ok"],
      ["media", "media"],
      ["failed", "failed"],
      ["surprise", "media"],
    ] as const) {
      const result = e.c.check()
      await flush()
      expect(await e.c.check()).toBe("offline")
      expect(ws.sent.at(-1)).toEqual({ type: "check", sdp: "v=0 offer" })
      const pc = e.peers.at(-1)!
      ws.push({ type: "answer", call: "check", sdp: "v=0 answer" })
      await flush()
      expect(pc.remote).toBe("v=0 answer")
      ws.push({ type: "checked", code })
      expect(await result).toBe(want)
      expect(pc.closed).toBe(true)
    }
    expect(e.c.snapshot().error).toBeUndefined()
  })

  test("a check ends with the connection or its time", async () => {
    const e = setup()
    const late = e.c.check()
    await flush()
    e.timers[0]!()
    expect(await late).toBe("offline")
    const cut = e.c.check()
    await flush()
    e.sockets[0]!.close()
    expect(await cut).toBe("offline")
    expect(await e.c.check()).toBe("offline")
  })

  test("ignores garbage from the server", () => {
    const e = setup()
    e.sockets[0]!.h?.message("{oops")
    e.sockets[0]!.h?.message(42)
    expect(e.c.snapshot().calls).toEqual([])
  })
})
