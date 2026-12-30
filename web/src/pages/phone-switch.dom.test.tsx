import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import { useEffect, useState } from "react"
import { click, mount, settle, until, type Mounted } from "../testing/dom"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
void mock.module("../lib/voice-capture", () => ({
  captureAvailable: () => true,
  startCapture: (o: { onSamples: (samples: Float32Array, rate: number) => void }) => {
    speaks = () => o.onSamples(new Float32Array(1600).fill(0.5), 16_000)
    return () => undefined
  },
}))
const { announcer } = await import("../lib/announcer")
const { useVoice } = await import("../lib/use-voice")
const { useAnnounceNew } = await import("../shell/announcer")
const { StatusProvider } = await import("../shell/status")

let speaks = () => {}

class Server extends EventTarget {
  static readonly CONNECTING = 0
  static readonly OPEN = 1
  static last: Server
  readyState = 1
  sent: unknown[] = []
  constructor() {
    super()
    Server.last = this
  }
  send(data: unknown) {
    this.sent.push(data)
  }
  close() {
    this.readyState = 3
  }
  says(message: object) {
    if (this.readyState === 1) this.dispatchEvent(new MessageEvent("message", { data: JSON.stringify(message) }))
  }
}

const realFetch = globalThis.fetch
let app: Mounted | undefined
beforeEach(() => {
  globalThis.fetch = (() => Promise.resolve(new Response("{}", { status: 503 }))) as unknown as typeof fetch
  Object.assign(globalThis, { WebSocket: Server })
})
afterEach(() => {
  app?.unmount()
  app = undefined
  globalThis.fetch = realFetch
})

const titleOf = (ask: { title: string }) => ask.title

const button = (name: string) =>
  until(() => [...document.querySelectorAll("button")].find((b) => b.textContent === name), name)

test("what was said for one screen is not done on the one chosen after it", async () => {
  const done: string[] = []
  function Phone() {
    const [screen, setScreen] = useState("1")
    const voice = useVoice({ place: screen, onPhrase: (said) => done.push(`${said} on ${screen}`) })
    return (
      <>
        <button onClick={voice.start}>talk</button>
        <button onClick={voice.end}>end</button>
        <button onClick={() => setScreen("2")}>other</button>
        <output>{voice.state}</output>
      </>
    )
  }
  app = mount(
    <StatusProvider>
      <Phone />
    </StatusProvider>,
  )
  const say = async () => {
    await click(await button("talk"))
    speaks()
    await click(await button("end"))
    return Server.last
  }
  ;(await say()).says({ type: "transcript", phrase: 1, text: "back" })
  const late = await say()
  await until(() => document.querySelector("output")?.textContent === "thinking", "thinking")
  await click(await button("other"))
  await until(() => document.querySelector("output")?.textContent === "idle", "idle")
  late.says({ type: "transcript", phrase: 2, text: "home" })
  ;(await say()).says({ type: "transcript", phrase: 1, text: "open" })
  await settle()
  expect(done).toEqual(["back on 1", "open on 2"])
})

test("a second question on the same screen is said, and an answered one is not said again", async () => {
  const said: string[] = []
  const stop = announcer.subscribe((s) => said.push(s.text))
  const pay = { id: "a", title: "Pay?" }
  const send = { id: "b", title: "Send?" }
  let set = (next: { place: string; asks: (typeof pay)[] }): void => {
    throw new Error(`not drawn: ${next.place}`)
  }
  let shown: object | undefined
  function Asks() {
    const [now, setNow] = useState({ place: "1", asks: [pay] })
    set = setNow
    useAnnounceNew(now.place, now.asks, titleOf)
    useEffect(() => {
      shown = now
    }, [now])
    return null
  }
  app = mount(<Asks />)
  await until(() => shown, "the first question")
  for (const next of [
    { place: "1", asks: [pay, send] },
    { place: "1", asks: [send] },
    { place: "2", asks: [] },
    { place: "1", asks: [pay] },
  ]) {
    set(next)
    await until(() => shown === next, "the next questions")
  }
  stop()
  expect(said).toEqual(["Send?", "Pay?"])
})
