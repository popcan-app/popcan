import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import type { Call } from "../../lib/call-wire"
import type { PhoneClient, PhoneSnapshot } from "../../lib/phone"
import { click, mount, settle, until, type Mounted } from "../../testing/dom"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { t } = await import("../../i18n")
const { Calls } = await import("./card")

const T0 = Date.now()
const line = { id: "tl_1", account: "ta_1", number: "+15550100", label: "Work", enabled: true }
const answers: Record<string, unknown> = {}
const sent: { method: string; path: string; body: string }[] = []
const told: unknown[][] = []
const client = new Proxy(
  {},
  {
    get:
      (_, name) =>
      (...args: unknown[]) => {
        told.push([String(name), ...args])
        return true
      },
  },
) as unknown as PhoneClient

const realFetch = globalThis.fetch
let app: Mounted | undefined

beforeEach(() => {
  told.length = 0
  sent.length = 0
  Object.defineProperty(globalThis, "isSecureContext", { value: true, configurable: true })
  Object.assign(answers, {
    "/api/v1/numbers": { lines: [line], accounts: [], blocked: [], unread: 0, threads: 0, hookOrigin: "" },
    "/api/v1/settings": [],
    "/api/v1/calls": { items: [] },
    "/api/v1/calls/waits": { items: [] },
    "/api/v1/calls/notice": { own: false, language: "en", kind: "waits", phrases: [], scope: "on", version: 1 },
  })
  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const r = input instanceof Request ? input : new Request(new URL(String(input), "http://localhost"), init)
    const { pathname } = new URL(r.url)
    if (r.method !== "GET") sent.push({ method: r.method, path: pathname, body: await r.text() })
    const body = answers[pathname]
    return new Response(JSON.stringify(body ?? {}), { status: 200, headers: { "Content-Type": "application/json" } })
  }) as typeof fetch
})

afterEach(() => {
  app?.unmount()
  app = undefined
  globalThis.fetch = realFetch
})

const call = (extra: Partial<Call> = {}): Call => ({
  id: "tc_1",
  line: "tl_1",
  direction: "in",
  state: "ringing",
  number: "+15550142",
  started: T0,
  held: false,
  muted: false,
  recording: "off",
  notice: "none",
  may: ["answer", "decline"],
  ...extra,
})
const mine = (extra: Partial<Call> = {}) =>
  call({
    state: "active",
    answered: T0,
    name: "Marta Diaz",
    by: { kind: "device", you: true },
    may: ["hangup", "mute", "hold", "keys", "say", "record"],
    ...extra,
  })
const snap = (extra: Partial<PhoneSnapshot> = {}): PhoneSnapshot => ({
  connected: true,
  clockMs: 0,
  calls: [],
  waits: [],
  captions: [],
  ...extra,
})

const narrow = (width: number) =>
  (window as unknown as { happyDOM: { setViewport: (v: { width: number }) => void } }).happyDOM.setViewport({ width })
const text = () => document.body.textContent ?? ""
const button = (name: string) =>
  [...document.querySelectorAll<HTMLElement>("button, a[href]")].find(
    (e) => e.textContent?.trim() === name || e.getAttribute("aria-label") === name,
  )
const says = (words: string) => until(() => text().includes(words), words)
async function show(s: PhoneSnapshot) {
  app?.unmount()
  app = mount(<Calls client={client} snapshot={s} />)
  await settle()
}
const press = async (name: string) => click(await until(() => button(name), name))

test("nothing is shown without a call", async () => {
  await show(snap())
  expect(document.querySelector("[data-slot=call-card]")).toBeNull()
})

test("a call rings with its line, is answered and declined, and can be made small", async () => {
  await show(snap({ calls: [call()] }))
  await says(t("callcard.incoming", { line: "Work" }))
  expect(text()).toContain(t("callcard.notInContacts"))
  await press(t("callcard.answer"))
  await press(t("callcard.decline"))
  expect(told).toEqual([
    ["answer", "tc_1"],
    ["decline", "tc_1"],
  ])
  await press(t("callcard.small"))
  expect(text()).not.toContain(t("callcard.notInContacts"))
  await press(t("callcard.answer"))
  expect(told.at(-1)).toEqual(["answer", "tc_1"])
})

test("an answer that failed says why and can be tried again", async () => {
  await show(snap({ calls: [call()], error: "sound", about: { why: "answer", call: "tc_1" } }))
  await says(t("callcard.error.sound"))
  await press(t("callcard.answer"))
  await press(t("callcard.dismiss"))
  expect(told).toEqual([["answer", "tc_1"], ["clearError"]])
})

test("dismissing a call for a code ends listening to it", async () => {
  await show(
    snap({
      hearing: "tc_1",
      waits: [{ id: "cw_1", line: "tl_1", mode: "voice", for: "owner", until: T0 - 1000 }],
      calls: [call({ wait: "cw_1", state: "active", by: { kind: "wait", you: false }, may: ["listen", "hangup"] })],
    }),
  )
  await press(t("callcard.dismiss"))
  expect(told).toEqual([["stopListening"]])
})

test("a conversation has its controls, and the keypad sends tones", async () => {
  await show(snap({ calls: [mine()] }))
  await press(t("callcard.mute"))
  await press(t("callcard.hold"))
  await press(t("callcard.record.label"))
  await press(t("callcard.keypad"))
  await click(await until(() => document.querySelector("[data-slot=dialpad-key]"), "a key"))
  await press(t("callcard.hangUp"))
  expect(told).toEqual([
    ["mute", "tc_1", true],
    ["hold", "tc_1", true],
    ["record", "tc_1", true],
    ["digit", "tc_1", "1"],
    ["hangup", "tc_1"],
  ])
})

test("a recording that could not be told says so and can be stopped", async () => {
  await show(snap({ calls: [mine({ recording: "on", notice: "failed" })] }))
  await says(t("callcard.record.untold"))
  await press(t("callcard.record.stop"))
  expect(told).toEqual([["record", "tc_1", false]])
})

test("a second call is answered by ending the first", async () => {
  await show(snap({ calls: [mine(), call({ id: "tc_2", name: "Ana Ruiz" })] }))
  await says(t("callcard.also", { line: "Work" }))
  await press(t("callcard.endAndAnswerName", { name: "Ana" }))
  expect(told).toEqual([["answer", "tc_2"]])
})

test("a call to a wait of a task takes the code", async () => {
  const wait = {
    id: "cw_1",
    line: "tl_1",
    mode: "voice" as const,
    for: "agent" as const,
    site: "bank.example",
    until: T0 + 90_000,
  }
  await show(
    snap({
      waits: [wait],
      calls: [
        call({ wait: "cw_1", state: "active", by: { kind: "wait", you: false }, may: ["listen", "take", "hangup"] }),
      ],
    }),
  )
  await says(t("callcard.code.answered"))
  const field = await until(
    () =>
      document.querySelector<HTMLInputElement>(
        `input[aria-label="${t("callcard.code.field", { site: "bank.example" })}"]`,
      ),
    "the field",
  )
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")?.set?.call(field, "4821")
  field.dispatchEvent(new Event("input", { bubbles: true }))
  await settle()
  await press(t("callcard.code.give"))
  await says(t("callcard.code.given"))
  const code = sent.find((s) => s.path.startsWith("/api/v1/calls/waits/cw_1"))
  expect(JSON.parse(code?.body ?? "{}")).toEqual({ code: "4821", call: "tc_1" })
})

test("a wait is stopped together with its call", async () => {
  const wait = { id: "cw_1", line: "tl_1", mode: "voice" as const, for: "owner" as const, until: T0 + 90_000 }
  await show(
    snap({
      waits: [wait],
      calls: [
        call({ wait: "cw_1", state: "active", by: { kind: "wait", you: false }, may: ["listen", "take", "hangup"] }),
      ],
    }),
  )
  await press(t("callcard.code.stop"))
  expect(told).toEqual([["hangup", "tc_1"]])
  await until(() => sent.some((s) => s.path.startsWith("/api/v1/calls/waits/cw_1")), "the wait's end")
})

test("a lost connection counts down, lost sound asks for a press", async () => {
  await show(snap({ calls: [mine({ state: "reconnecting", until: T0 + 12_000 })] }))
  await says(t("callcard.lost.title"))
  await show(snap({ calls: [mine()], silent: "tc_1" }))
  await says(t("callcard.silent.title"))
  await press(t("callcard.silent.action"))
  expect(told).toEqual([["reconnect", "tc_1"]])
})

test("a refused microphone tries again, and without https there is a way to set it up", async () => {
  const refused = snap({ error: "microphone", about: { why: "dial", line: "tl_1", to: "+15550142" } })
  await show(refused)
  await says(t("callcard.mic.blocked"))
  await press(t("callcard.tryAgain"))
  expect(told).toEqual([["dial", "tl_1", "+15550142"]])
  Object.defineProperty(globalThis, "isSecureContext", { value: false, configurable: true })
  await show(refused)
  await says(t("callcard.mic.https"))
  expect(await until(() => button(t("callcard.mic.setUp")), "the way to the address")).toBeDefined()
  expect(button(t("callcard.tryAgain"))).toBeUndefined()
})

test("a costly number asks first, and a number being called can be given up", async () => {
  await show(snap({ confirm: { line: "tl_1", to: "+19005550142", reason: "premium" } }))
  await says(t("callcard.cost.premium"))
  await press(t("callcard.cost.leave"))
  await press(t("callcard.cost.go"))
  await show(snap({ pending: "dial", about: { why: "dial", line: "tl_1", to: "+15550142" } }))
  await press(t("callcard.stopCalling"))
  expect(told).toEqual([["confirmDial", false], ["confirmDial", true], ["cancelDial"]])
})

test("voicemail, a task and another device each show who has the call", async () => {
  await show(snap({ calls: [call({ state: "active", by: { kind: "voicemail", you: false }, may: ["hangup"] })] }))
  await says(t("callcard.voicemail"))
  await show(
    snap({
      calls: [
        call({
          state: "active",
          by: { kind: "agent", you: false, site: "bank.example" },
          may: ["listen", "take", "hangup"],
        }),
      ],
    }),
  )
  await says(t("callcard.taskSite", { site: "bank.example" }))
  await press(t("callcard.listen"))
  await show(
    snap({
      calls: [
        call({ state: "active", answered: T0, by: { kind: "device", you: false, name: "Firefox" }, may: ["take"] }),
      ],
    }),
  )
  await says(t("callcard.elsewhereNamed", { device: "Firefox" }))
  await press(t("callcard.useHere"))
  expect(told).toEqual([
    ["listen", "tc_1"],
    ["take", "tc_1"],
  ])
})

test("a failed call stays with what to do, and leaves when dismissed", async () => {
  await show(
    snap({ calls: [mine({ direction: "out", state: "ended", reason: "busy", ended: T0 + 1, answered: undefined })] }),
  )
  await says(t("callcard.ended.busy"))
  await press(t("callcard.again"))
  expect(told).toEqual([["dial", "tl_1", "+15550142"]])
  await until(() => !document.querySelector("[data-slot=call-card]"), "an empty corner")
})

test("an open conversation keeps the card small on a narrow screen", async () => {
  narrow(390)
  history.replaceState(null, "", "/calls/talk/th_1")
  try {
    await show(snap({ calls: [mine()] }))
    await until(() => button(t("callcard.hangUp")), "the small card")
    expect(button(t("callcard.keypad"))).toBeUndefined()
  } finally {
    narrow(1280)
    history.replaceState(null, "", "/")
  }
})
