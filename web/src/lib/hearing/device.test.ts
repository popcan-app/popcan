import { beforeEach, expect, test } from "bun:test"
import type { SpeechAsset, SpeechDeviceModel, VoicePlace } from "../../api/api.gen"
import { choose, kitOf, type Browser } from "./choose"
import { Device, QUIET_MS, STUCK_MS } from "./device"
import { FakeClock, FakeWorker, type Script } from "./fake"
import type { Files } from "./files"
import { makeHearing } from "./hearing"
import { afterCrash, afterPhrase, crashed, Memory, readKept, type Kept } from "./memory"
import type { LineHandlers } from "./socket-engine"
import type { Heard } from "./types"
import { IDLE_MS } from "./worker-engine"

const asset = (file: string, bytes = 100): SpeechAsset => ({ file, bytes, sha256: file })
const model = (name: string, ...codes: string[]): SpeechDeviceModel => ({
  name,
  kind: "recognizer",
  files: [asset(name)],
  languages: codes.map((code) => ({ code, codes: [code] })),
  clip: { ...asset(`clip-${name}`), language: codes[0]!, text: "said" },
})
const yes = { device: true }
const place = (patch: Partial<VoicePlace> = {}): VoicePlace => ({
  here: false,
  live: false,
  uses: { chat: yes, call: yes, phone: yes },
  worker: asset("hear.js"),
  programs: [
    { ...asset("relaxed"), needs: ["relaxed-simd"], probe: "relaxed" },
    { ...asset("simd"), needs: [], probe: "simd" },
  ],
  models: [
    { name: "vad", kind: "speech", files: [asset("vad")] },
    { name: "lid", kind: "language", files: [asset("lid")] },
    model("en-ru-uk", "en", "ru", "uk"),
  ],
  ...patch,
})
const here = { device: false, reason: "here" } as const
const laptop: Browser = { able: true, handset: false, saving: false, cores: 8, version: "Chrome/161" }

const turns = async () => {
  for (let i = 0; i < 60; i++) await Promise.resolve()
}

beforeEach(() => {
  FakeWorker.all = []
})

function setUp({
  offer = place(),
  browser = laptop,
  script = {},
  kept = {},
}: { offer?: VoicePlace; browser?: Browser; script?: Script; kept?: Partial<Kept> } = {}) {
  const clock = new FakeClock()
  const store = new Map<string, string>([["popcan.hearing", JSON.stringify(kept)]])
  const memory = new Memory({ getItem: (k) => store.get(k) ?? null, setItem: (k, v) => void store.set(k, v) })
  const t = {
    day: "2026-12-30",
    whole: false,
    fetched: 0,
    full: false,
    cleared: 0,
    told: 0,
    locked: false,
    visible: true,
    busy: false,
    server: [] as { h: LineHandlers; got: unknown[] }[],
  }
  const files = {
    have: () => Promise.resolve({ bytes: t.whole ? 500 : 120, whole: t.whole }),
    read: () => Promise.resolve(t.whole ? new Int16Array(16_000).buffer : undefined),
    fetch: () => {
      t.fetched++
      if (t.full) return Promise.reject(new Error("QuotaExceededError"))
      t.whole = true
      return Promise.resolve()
    },
    clear: () => {
      t.cleared++
      t.whole = false
      return Promise.resolve()
    },
  } as unknown as Files
  const device = new Device({
    offer: () => Promise.resolve(offer),
    files,
    memory,
    spawn: () => (h) => new FakeWorker(h, script),
    lock: (name) => {
      if (name === "files") return Promise.resolve(() => {})
      if (t.locked) return Promise.resolve(undefined)
      t.locked = true
      return Promise.resolve(() => void (t.locked = false))
    },
    runs: (b) => b.probe === "relaxed",
    browser: () => Promise.resolve(browser),
    busy: () => t.busy,
    visible: () => t.visible,
    today: () => t.day,
    used: () => {
      t.told++
      return Promise.resolve()
    },
    clock,
  })
  const hearing = makeHearing(
    device,
    (h) => {
      const line = { h, got: [] as unknown[] }
      t.server.push(line)
      const state = { readyState: 0 }
      queueMicrotask(() => {
        state.readyState = 1
        h.open()
      })
      return {
        get readyState() {
          return state.readyState
        },
        send: (d) => void line.got.push(typeof d === "string" ? JSON.parse(d) : d.length),
        close: () => {},
      }
    },
    clock,
  )
  const heard: Heard[] = []
  const open = (live = false) => hearing.open({ use: "chat", live, on: (e) => heard.push(e) })
  const texts = () => heard.flatMap((e) => (e.type === "phrase" ? [e.text] : []))
  const second = new Int16Array(16_000)
  const tried = async () => {
    await turns()
    clock.pass(QUIET_MS)
    await turns()
  }
  return { ...t, t, clock, memory, device, hearing, heard, open, texts, second, tried }
}

test("the first use is heard by the server, then files come, the trial runs once it is quiet, and the device takes over", async () => {
  const { t, device, open, second, tried, texts, clock, memory } = setUp()
  await device.prepare()
  expect([t.fetched, device.choice("chat").place]).toEqual([0, "server"])
  const ear = open()
  ear.push(second)
  ear.end()
  await turns()
  expect(t.server[0]!.got).toEqual([{ type: "start", phrase: 1, use: "chat" }, 16_000, { type: "end" }])
  expect([t.fetched, FakeWorker.all.length]).toEqual([1, 0])
  t.server[0]!.h.message(`{"type":"transcript","phrase":1,"text":"server"}`)
  await tried()
  expect(FakeWorker.all).toHaveLength(1)
  expect(FakeWorker.all[0]!.got.filter((m) => m.type === "end")).toHaveLength(4)
  expect(memory.get().trials).toEqual({ "en-ru-uk.relaxed.Chrome/161": { ms: 100, right: true } })
  expect(device.choice("chat")).toMatchObject({ place: "device", live: true, why: "device" })
  ear.push(second)
  ear.end()
  await turns()
  expect(texts()).toEqual(["server", "said"])
  expect(FakeWorker.all[1]!.got[1]).toEqual({ type: "start", phrase: 1, among: ["en", "ru", "uk"], live: false })
  expect(t.told).toBe(1)
  expect(t.server).toHaveLength(1)
  clock.pass(IDLE_MS - 1)
  expect(FakeWorker.all[1]!.over).toBe(false)
  clock.pass(1)
  expect([FakeWorker.all[1]!.over, t.locked]).toEqual([true, false])
})

const works = { used: true, trials: { "en-ru-uk.relaxed.Chrome/161": { ms: 100, right: true } } }

async function ready(o: Parameters<typeof setUp>[0] = {}) {
  const s = setUp({ kept: works, ...o })
  s.t.whole = true
  await s.device.prepare()
  return s
}

test("a trial stops as soon as somebody speaks, and comes later", async () => {
  const s = setUp({ kept: { used: true }, script: { says: () => "hang" } })
  void s.device.prepare()
  await turns()
  expect(FakeWorker.all[0]!.over).toBe(false)
  s.device.hears()
  await turns()
  expect([FakeWorker.all[0]!.over, s.t.locked, Object.keys(s.memory.get().trials)]).toEqual([true, false, []])
  s.clock.pass(QUIET_MS)
  await turns()
  expect(FakeWorker.all).toHaveLength(2)
  s.clock.pass(5000)
  await turns()
  expect(Object.values(s.memory.get().trials)).toEqual([{ ms: 5000, right: true }])
  expect(s.device.choice("chat")).toMatchObject({ place: "server", why: "slow" })
})

test("a device that writes other words is not used", async () => {
  const s = setUp({ kept: { used: true }, script: { says: () => "sad" } })
  s.t.busy = true
  await s.device.prepare()
  expect(FakeWorker.all).toHaveLength(0)
  s.t.busy = false
  s.clock.pass(QUIET_MS)
  await turns()
  expect(Object.values(s.memory.get().trials)).toEqual([{ ms: 0, right: false }])
  expect(s.device.choice("chat").place).toBe("server")
})

test("two crashes a day end it, and no phrase is lost", async () => {
  const s = await ready({ script: { says: () => "crash" } })
  const ear = s.open()
  for (let n = 1; n <= 3; n++) {
    ear.push(s.second)
    ear.end()
    await turns()
    s.t.server[0]!.h.message(JSON.stringify({ type: "transcript", phrase: n, text: `server ${n}` }))
  }
  expect(s.texts()).toEqual(["server 1", "server 2", "server 3"])
  expect(FakeWorker.all).toHaveLength(2)
  expect(s.device.choice("chat").place).toBe("server")
})

test("a language it cannot tell goes to the server and is no crash", async () => {
  const s = await ready({ script: { says: () => "language" } })
  const ear = s.open()
  ear.push(s.second)
  ear.end()
  await turns()
  s.t.server[0]!.h.message(`{"type":"transcript","phrase":1,"text":"labas"}`)
  expect(s.texts()).toEqual(["labas"])
  expect(s.memory.get().crashes).toBeUndefined()
})

test("a worker that hangs is late, gets ended and counts as slow", async () => {
  const s = await ready({ script: { says: () => "hang" } })
  const ear = s.open()
  for (let n = 1; n <= 3; n++) {
    ear.push(s.second)
    ear.end()
    await turns()
    s.clock.pass(1500)
    await turns()
    s.t.server[0]!.h.message(JSON.stringify({ type: "transcript", phrase: n, text: `server ${n}` }))
    expect(FakeWorker.all.at(-1)!.over).toBe(true)
  }
  expect(s.device.choice("chat")).toMatchObject({ place: "server", why: "slow" })
  s.t.day = "2026-12-31"
  await s.device.prepare()
  expect(FakeWorker.all).toHaveLength(3)
  s.clock.pass(QUIET_MS)
  await turns()
  expect(FakeWorker.all).toHaveLength(4)
})

test("the phrase that shows it became too slow is not written down twice", async () => {
  const s = await ready({ script: { pace: 500 } })
  const ear = s.open()
  for (let n = 1; n <= 3; n++) {
    ear.push(s.second)
    ear.end()
    await turns()
  }
  expect([s.texts(), s.t.server]).toEqual([["said", "said", "said"], []])
  expect(s.device.choice("chat")).toMatchObject({ place: "server", why: "slow" })
})

test("the work of live words does not count as slow", async () => {
  const s = await ready({ script: { pace: 700 } })
  const ear = s.open(true)
  for (let n = 1; n <= 4; n++) {
    ear.push(s.second)
    ear.end()
    await turns()
  }
  expect(s.texts()).toHaveLength(4)
  expect([s.device.choice("chat").place, s.memory.get().recent]).toEqual(["device", [0, 0, 0, 0]])
})

test("a role given to a model by key in the meantime counts from the next phrase", async () => {
  const offer = place()
  const s = await ready({ offer })
  const ear = s.open()
  ear.push(s.second)
  ear.end()
  await turns()
  offer.uses = { ...offer.uses, chat: { device: false, reason: "key" } }
  s.clock.pass(60_001)
  await s.device.prepare()
  ear.push(s.second)
  await turns()
  expect(s.t.server[0]!.got[0]).toMatchObject({ type: "start", phrase: 2 })
})

test("another tab that has the model leaves this one to the server", async () => {
  const s = await ready()
  s.t.locked = true
  const ear = s.open()
  ear.push(s.second)
  ear.end()
  await turns()
  expect(s.t.server[0]!.got[0]).toMatchObject({ phrase: 1 })
  s.t.server[0]!.h.message(`{"type":"nothing","phrase":1}`)
  s.t.locked = false
  ear.push(s.second)
  ear.end()
  await turns()
  expect(s.texts()).toEqual(["", "said"])
})

test("Server ends the worker, moves the phrase and deletes the files", async () => {
  const s = await ready({ script: { says: () => "hang" } })
  const ear = s.open()
  ear.push(s.second)
  await turns()
  s.device.set("server")
  await turns()
  expect([FakeWorker.all[0]!.over, s.t.cleared, s.t.fetched]).toEqual([true, 1, 0])
  ear.push(s.second)
  ear.end()
  await turns()
  expect(s.t.server[0]!.got).toEqual([{ type: "start", phrase: 1, use: "chat" }, 16_000, 16_000, { type: "end" }])
})

test("nothing is fetched on a phone before the button, on the same machine or when the browser saves data", async () => {
  const phone = { ...laptop, handset: true }
  const s = setUp({ browser: phone, kept: { used: true } })
  await s.device.prepare()
  s.open()
  await turns()
  expect([s.t.fetched, s.device.choice("chat").why, s.device.size]).toEqual([0, "phone", 500])
  s.device.press()
  await turns()
  expect(s.t.fetched).toBe(1)
  for (const o of [
    { offer: place({ here: true, uses: { chat: here, call: here, phone: here } }) },
    { browser: { ...laptop, saving: true } },
    { browser: { ...laptop, able: false } },
  ]) {
    const other = setUp({ ...o, kept: { used: true } })
    await other.device.prepare()
    expect(other.t.fetched).toBe(0)
  }
})

test("live words come from the device where the trial was fast enough", async () => {
  const s = await ready()
  const ear = s.open(true)
  ear.push(s.second)
  await turns()
  FakeWorker.all[0]!.words(1, "sa")
  await turns()
  ear.end()
  await turns()
  expect(s.heard).toEqual([
    { type: "place", place: "device" },
    { type: "words", phrase: 1, text: "sa" },
    { type: "phrase", phrase: 1, text: "said" },
  ])
})

const chosen = (o: { offer?: VoicePlace; kept?: Partial<Kept>; browser?: Partial<Browser>; whole?: boolean }) => {
  const offer = o.offer ?? place()
  const c = choose({
    offer,
    kit: kitOf(offer, (b) => b.probe === "simd"),
    whole: o.whole ?? true,
    kept: { ...readKept(null), used: true, ...o.kept },
    browser: { ...laptop, ...o.browser },
    use: "chat",
    day: "2026-12-30",
  })
  return [c.place, c.why, c.live]
}
const ms = (n: number) => ({ trials: { "en-ru-uk.simd.Chrome/161": { ms: n, right: true } } })
const only = (reason: "here" | "key" | "consent") =>
  place({ uses: { chat: { device: false, reason }, call: yes, phone: yes } })

test("who hears, by the rule", () => {
  const want: [Parameters<typeof chosen>[0], unknown[]][] = [
    [{ kept: ms(150) }, ["device", "device", true]],
    [{ kept: ms(150), browser: { cores: 2 } }, ["device", "device", false]],
    [{ kept: ms(151) }, ["device", "device", false]],
    [{ kept: ms(300) }, ["device", "device", false]],
    [{ kept: ms(301) }, ["server", "language", false]],
    [{ kept: ms(700) }, ["server", "slow", false]],
    [{ kept: { ...ms(100), slow: "2026-12-30" } }, ["server", "slow", false]],
    [{ kept: ms(100), browser: { version: "Chrome/162" } }, ["server", "other", false]],
    [{ kept: ms(100), whole: false }, ["server", "files", false]],
    [{ kept: ms(100), browser: { handset: true } }, ["server", "phone", false]],
    [{ kept: { ...ms(100), pressed: true }, browser: { handset: true } }, ["device", "device", true]],
    [{ kept: ms(100), browser: { saving: true } }, ["server", "other", false]],
    [{ kept: ms(100), offer: only("key") }, ["server", "key", false]],
    [{ kept: ms(100), offer: only("here") }, ["server", "here", false]],
    [{ kept: { ...ms(100), setting: "server" } }, ["server", "chosen", false]],
    [{ kept: { setting: "device" }, offer: only("here") }, ["device", "device", false]],
    [
      { kept: { ...ms(700), setting: "device" }, browser: { saving: true, handset: true } },
      ["device", "device", false],
    ],
    [{ kept: { setting: "device" }, offer: only("key") }, ["server", "key", false]],
    [{ kept: { setting: "device" }, offer: only("consent") }, ["server", "other", false]],
    [{ kept: ms(100), offer: place({ programs: [], models: [], worker: undefined }) }, ["server", "other", false]],
    [
      { kept: ms(100), offer: place({ models: [...place().models, model("lt-lv", "lt")] }) },
      ["server", "several", false],
    ],
  ]
  for (const [o, answer] of want) expect([o, chosen(o)] as unknown[]).toEqual([o, answer])
})

const kit = (offer: VoicePlace, language?: string) => {
  const k = kitOf(offer, () => true, language)
  return typeof k === "object" ? [k.model.name, k.program.file, k.tongue] : k
}

test("one language is named to the program, several are left to choose from", () => {
  const all = place({ models: [...place().models, model("lt-lv", "lt")] })
  expect(kit(place())).toEqual(["en-ru-uk", "relaxed", { among: ["en", "ru", "uk"] }])
  expect(kit(all)).toBe("several")
  expect(kit(all, "lt")).toEqual(["lt-lv", "relaxed", { language: "lt" }])
  expect(kit(all, "de")).toBeUndefined()
})

test("what the browser keeps survives nonsense", () => {
  const fresh = readKept(null)
  for (const raw of ["", "[]", "{", `{"setting":"x","trials":[1],"recent":"a","crashes":{"key":1}}`])
    expect(readKept(raw)).toEqual(fresh)
  const kept = afterCrash(afterPhrase({ ...fresh, setting: "device" }, 90, "a"), "k", "a")
  expect(readKept(JSON.stringify(kept))).toEqual(kept)
})

test("slow phrases and crashes are counted for a day", () => {
  let k = readKept(null)
  for (const n of [500, 100, 500, 100, 100, 390]) k = afterPhrase(k, n, "a")
  expect([k.recent, k.slow]).toEqual([[100, 500, 100, 100, 390], undefined])
  k = afterPhrase(afterPhrase(k, 401, "a"), 401, "a")
  expect(k.slow).toBeUndefined()
  k = afterPhrase(k, 401, "a")
  expect([k.slow, k.recent]).toEqual(["a", []])
  k = afterCrash(afterCrash(k, "k", "a"), "k", "b")
  expect(crashed(k, "k")).toBe(false)
  k = afterCrash(k, "k", "b")
  expect([crashed(k, "k"), crashed(afterCrash(k, "k", "c"), "k"), crashed(k, "new")]).toEqual([true, true, false])
})

test("a full or closed store is not filled again with every phrase, and nothing says that files are coming", async () => {
  const { t, device, open, second, clock } = setUp()
  t.full = true
  const ear = open()
  for (let i = 0; i < 3; i++) {
    ear.push(second)
    ear.end()
    await turns()
  }
  expect([t.fetched, device.choice("chat").why]).toEqual([1, "other"])
  clock.pass(STUCK_MS)
  t.full = false
  await device.prepare()
  expect([t.fetched, t.whole]).toEqual([2, true])
})

test("two who listen at once do not cut each other off", async () => {
  const { t, open, second, texts } = await ready()
  const captions = open()
  const talk = open()
  captions.push(second)
  await turns()
  talk.push(second)
  await turns()
  expect(t.server[0]!.got).toEqual([{ type: "start", phrase: 1, use: "chat" }, 16_000])
  captions.end()
  await turns()
  expect(texts()).toEqual(["said"])
  expect(FakeWorker.all[0]!.got.filter((m) => m.type === "start")).toHaveLength(1)
  talk.end()
  t.server[0]!.h.message(`{"type":"transcript","phrase":1,"text":"server"}`)
  expect(texts()).toEqual(["said", "server"])
})
