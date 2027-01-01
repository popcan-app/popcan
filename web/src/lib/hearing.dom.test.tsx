import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import { byText, click, mount, settle, until, type Mounted } from "../testing/dom"
import type { Ear, EarOptions, Heard } from "./hearing/types"

let speaks: (samples?: number) => void = () => {}
let place = "server"
let sounds: { begins: () => void; samples: (b: Float32Array, rate: number) => void; end: (why: "error") => void }[] = []

class FakeEar implements Ear {
  static last: FakeEar
  readonly did: string[] = []
  samples = 0
  readonly o: EarOptions
  constructor(o: EarOptions) {
    this.o = o
    FakeEar.last = this
  }
  push(pcm: Int16Array) {
    this.samples += pcm.length
  }
  end() {
    this.did.push("end")
  }
  cancel() {
    this.did.push("cancel")
  }
  again() {
    this.did.push("again")
    return true
  }
  close() {
    this.did.push("close")
  }
  tells(e: Heard) {
    this.o.on(e)
  }
}

const device = {
  known: () => Promise.resolve(),
  choice: () => ({ place }),
  allows: () => true,
  opened: () => {},
}

void mock.module("./capture.worklet.ts?worker&url", () => ({ default: "" }))
void mock.module("./hearing/browser", () => ({
  thisDevice: () => device,
  thisHearing: () => ({ open: (o: EarOptions) => new FakeEar(o) }),
}))
void mock.module("./voice-capture", () => ({
  captureAvailable: () => true,
  startCapture: (o: { onSamples: (samples: Float32Array, rate: number) => void }) => {
    speaks = (samples = 1600) => o.onSamples(new Float32Array(samples).fill(0.5), 16_000)
    return () => undefined
  },
}))
void mock.module("./device-audio", () => ({
  audioAvailable: () => true,
  readDeviceAudio: (l: (typeof sounds)[number]) => {
    sounds.push(l)
    return () => {}
  },
}))

const { useVoice } = await import("./use-voice")
const { usePhoneCaptions } = await import("./phone-captions")
const { ChatVoice, VoiceBar } = await import("../pages/voice-bar")
const { StatusProvider } = await import("../shell/status")
const { t } = await import("../i18n")

const realFetch = globalThis.fetch
let app: Mounted | undefined
let prefs: Record<string, string> = {}
let said: string[] = []

beforeEach(() => {
  said = []
  sounds = []
  prefs = {}
  place = "server"
  globalThis.fetch = (() =>
    Promise.resolve(
      new Response(JSON.stringify({ prefs }), { status: 200, headers: { "Content-Type": "application/json" } }),
    )) as unknown as typeof fetch
})
afterEach(() => {
  app?.unmount()
  app = undefined
  globalThis.fetch = realFetch
})

function Talk() {
  const voice = useVoice({ onPhrase: (text) => said.push(text) })
  return (
    <>
      <button onClick={voice.start}>talk</button>
      <button onClick={voice.end}>done</button>
      <output>{`${voice.mode} ${voice.state}`}</output>
      <VoiceBar voice={voice} />
    </>
  )
}

const press = async (name: string) => click(await until(() => byText("button", name), name))
const is = (state: string) => until(() => document.querySelector("output")?.textContent === state, state)
const slot = (name: string) => until(() => document.querySelector<HTMLElement>(`[data-slot=${name}]`), name)
const says = (text: string) => until(() => document.body.textContent?.includes(text), text)

async function talk() {
  app = mount(
    <StatusProvider>
      <Talk />
    </StatusProvider>,
  )
  await settle()
}

test("push to talk gives the whole press as one phrase and shows the words so far", async () => {
  await talk()
  await press("talk")
  speaks(3200)
  const ear = FakeEar.last
  expect([ear.o.cut, ear.o.use, ear.samples]).toEqual([undefined, "chat", 3200])
  ear.tells({ type: "words", phrase: 1, text: "open the" })
  await says("open the")
  await press("done")
  await is("pushToTalk thinking")
  ear.tells({ type: "phrase", phrase: 1, text: "Open the door" })
  await is("pushToTalk idle")
  expect(said).toEqual(["Open the door"])
})

test("a press without a sound waits for nothing", async () => {
  await talk()
  await press("talk")
  await press("done")
  await is("pushToTalk idle")
})

test("what could not be written down can be tried again", async () => {
  await talk()
  await press("talk")
  speaks()
  await press("done")
  FakeEar.last.tells({ type: "failed", phrase: 1, code: "closed" })
  await says(t("a11y.voice.error.failed"))
  await press(t("common.action.retry"))
  await is("pushToTalk thinking")
  expect(FakeEar.last.did).toContain("again")
  FakeEar.last.tells({ type: "phrase", phrase: 1, text: "Open the door" })
  await is("pushToTalk idle")
  expect(said).toEqual(["Open the door"])
  expect(byText("button", t("common.action.retry"))).toBeUndefined()
})

test("conversation has the page find the phrases, with the pause of the owner", async () => {
  prefs = { "voice.mode": "conversation", "voice.endOfSpeechMs": "900" }
  await talk()
  await is("conversation idle")
  await press("talk")
  speaks()
  expect(FakeEar.last.o.cut).toEqual({ endMs: 900 })
  FakeEar.last.tells({ type: "phrase", phrase: 1, text: "Hello" })
  FakeEar.last.tells({ type: "phrase", phrase: 2, text: "" })
  await is("conversation listening")
  expect(said).toEqual(["Hello"])
})

function Captions() {
  const c = usePhoneCaptions(true)
  return <output>{[c.status, ...c.lines.map((l) => l.text), c.words ?? "-", c.problem ?? "-"].join(" | ")}</output>
}

test("captions of the phone are written here where the device may", async () => {
  place = "device"
  app = mount(<Captions />)
  await until(() => sounds.length === 1, "the phone's sound")
  sounds[0]!.begins()
  await is("live | - | -")
  sounds[0]!.samples(new Float32Array(960), 48_000)
  const ear = FakeEar.last
  expect([ear.o.use, ear.o.cut, ear.samples]).toEqual(["phone", { endMs: 500, maxMs: 8000 }, 320])
  ear.tells({ type: "words", phrase: 1, text: "the bus" })
  await is("live | the bus | -")
  ear.tells({ type: "phrase", phrase: 1, text: "The bus is late" })
  await is("live | The bus is late | - | -")
  ear.tells({ type: "failed", phrase: 2, code: "consent" })
  await is("live | The bus is late | - | off")
  sounds[0]!.end("error")
  await is("closed | The bus is late | - | off")
  app.unmount()
  app = undefined
  expect(ear.did.at(-1)).toBe("close")
})

test("else the server writes them", async () => {
  const paths: string[] = []
  const silent = globalThis.WebSocket
  Object.assign(globalThis, {
    WebSocket: class extends EventTarget {
      constructor(url: string) {
        super()
        paths.push(new URL(url).pathname)
      }
      close() {}
    },
  })
  app = mount(<Captions />)
  await until(() => paths.length > 0, "the server's captions")
  expect([paths, sounds]).toEqual([["/api/v1/device/captions"], []])
  Object.assign(globalThis, { WebSocket: silent })
})

test("a phrase that fails with the end of the press does not leave the bar waiting", async () => {
  await talk()
  await press("talk")
  speaks()
  const ear = FakeEar.last
  ear.end = () => ear.tells({ type: "failed", phrase: 1, code: "consent" })
  await press("done")
  await is("pushToTalk error")
})

test("where a message starts a chat, pauses only gather the words until the owner sends them", async () => {
  globalThis.fetch = ((u: RequestInfo | URL) => {
    const url = u instanceof Request ? u.url : String(u)
    const body = url.endsWith("/api/v1/voice")
      ? { listen: { ready: true } }
      : url.includes("phrases")
        ? []
        : { prefs: { "voice.mode": "conversation" } }
    return Promise.resolve(
      new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } }),
    )
  }) as unknown as typeof fetch
  let sends = 0
  app = mount(
    <StatusProvider>
      <ChatVoice onDraft={(text) => said.push(text)} onSaidSend={() => sends++} />
    </StatusProvider>,
  )
  await settle()
  await click(await slot("voice-control-talk"))
  const ear = FakeEar.last
  expect(ear.o.cut).toBeDefined()
  ear.tells({ type: "phrase", phrase: 1, text: "Show my purchases" })
  ear.tells({ type: "phrase", phrase: 2, text: "and the balance of the card" })
  expect([said, sends]).toEqual([["Show my purchases", "and the balance of the card"], 0])
  ear.tells({ type: "phrase", phrase: 3, text: "Send it." })
  expect([said.length, sends]).toEqual([2, 1])
  await settle()
  await click(await slot("voice-control-stop"))
  expect(ear.did).toEqual(["end"])
  ear.tells({ type: "phrase", phrase: 4, text: "and the coupons" })
  expect(said.at(-1)).toBe("and the coupons")
})
