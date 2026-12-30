import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import { click, until } from "../../testing/dom"
import { control, openPage, says, there } from "../../testing/settings-page"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { Voice } = await import("./voice")
const { placeLine } = await import("./hearing-place")
const { thisDevice } = await import("../../lib/hearing/browser")

const MB = 2 ** 20
const PROBE = btoa("\0asm\u0001\0\0\0")
const asset = (file: string, bytes: number) => ({ file, bytes, sha256: file.padEnd(64, "0") })
const yes = { device: true }
const place = (patch: object = {}) => ({
  here: false,
  live: false,
  uses: { chat: yes, call: yes, phone: yes },
  worker: asset("a", 10),
  programs: [{ ...asset("b", MB), needs: [], probe: PROBE }],
  models: [
    { name: "vad", kind: "speech", files: [asset("c", 2 * MB)] },
    { name: "lid", kind: "language", files: [asset("d", 4 * MB)] },
    {
      name: "en-ru-uk",
      kind: "recognizer",
      languages: ["en", "ru", "uk"].map((code) => ({ code, codes: [code] })),
      files: [asset("e", 38 * MB)],
      clip: { ...asset("f", MB), language: "en", text: "said" },
    },
  ],
  ...patch,
})
const side = { ready: true, local: true }
const voice = { captionSeconds: 0, cloud: true, listen: side, speak: side }

let page: ReturnType<typeof openPage> | undefined
let ranges: string[] = []
let cleared = 0
const realAgent = navigator.userAgent

const agent = (value: string) => Object.defineProperty(navigator, "userAgent", { value, configurable: true })

beforeEach(() => {
  ranges = []
  cleared = 0
  globalThis.fetch = (() => Promise.resolve(new Response("{}", { status: 503 }))) as unknown as typeof fetch
  localStorage.clear()
  thisDevice().reload()
  const kept = new Map<string, Response>()
  const cache = {
    keys: async () => [...kept.keys()].map((path) => new Request(`http://localhost${path}`)),
    match: async (path: string) => kept.get(path)?.clone(),
    put: async (path: string, r: Response) => void kept.set(path, r),
    delete: async (path: string) => kept.delete(path),
  }
  Object.assign(globalThis, {
    caches: { open: async () => cache, delete: async () => (kept.clear(), ++cleared > 0) },
    Worker: EventTarget,
  })
  Object.defineProperty(window, "isSecureContext", { value: true, configurable: true })
  Object.defineProperty(navigator, "locks", {
    configurable: true,
    value: { request: (_: string, __: object, run: (lock: object) => unknown) => Promise.resolve(run({})) },
  })
})

afterEach(() => {
  page?.close()
  page = undefined
  agent(realAgent)
})

function open(offer: object, listen: object = side) {
  page = openPage(
    Voice,
    {
      "GET /api/v1/speech/place": offer,
      "GET /api/v1/voice": { ...voice, listen },
      "GET /api/v1/voice/phrases": { items: [] },
    },
    { settings: { "voice.mode": "pushToTalk" } },
  )
  const answer = globalThis.fetch
  globalThis.fetch = (async (input: string, init?: RequestInit) => {
    if (!input.includes("/speech/files/")) return answer(input, init)
    ranges.push((init!.headers as Record<string, string>)["Range"]!)
    if (ranges.length > 3) return new Promise<Response>(() => {})
    const [, from = 0, to = 0] = /(\d+)-(\d+)/.exec(ranges.at(-1)!)!.map(Number)
    return new Response(new Uint8Array(to - from + 1), { status: 206 })
  }) as typeof fetch
}

const chosen = () => until(() => document.querySelector("[aria-label='Where speech is recognised']"), "the choice")
const pressed = (name: string) =>
  ["true", "on"].includes(control(name)?.getAttribute("aria-checked") ?? control(name)?.dataset["state"] ?? "")

test("a computer uses the server until it was used once, and nothing is fetched", async () => {
  open(place())
  await says("Now: on the server.")
  await chosen()
  expect(pressed("Automatic")).toBe(true)
  expect(document.body.textContent).not.toContain("Use this device")
  expect(ranges).toEqual([])
})

test("a phone shows the button with the size and fetches only after it was pressed", async () => {
  agent("Mozilla/5.0 (iPhone; CPU iPhone OS 27_2 like Mac OS X) Version/27.2 Mobile/15E148 Safari/604.1")
  open(place())
  const use = await there("Use this device (46 MB)")
  expect(ranges).toEqual([])
  await click(use)
  await says("The files are still on their way")
  expect(ranges.length).toBeGreaterThan(0)
  expect(control("Use this device (46 MB)")).toBeUndefined()
})

test("the choice is kept in this browser, and Server deletes the files", async () => {
  open(place({ here: true, uses: { chat: { device: false, reason: "here" }, call: yes, phone: yes } }))
  await says("Now: on the server. It runs on this computer.")
  await click(await there("This device"))
  await says("The files are still on their way")
  expect(JSON.parse(localStorage.getItem("popcan.hearing")!)).toMatchObject({ setting: "device" })
  await click(await there("Server"))
  await until(() => cleared > 0, "deleted")
  expect(JSON.parse(localStorage.getItem("popcan.hearing")!)).toMatchObject({ setting: "server" })
  expect(page!.asked.filter((a) => a.method === "PUT")).toEqual([])
})

test("a model by key is named", async () => {
  open(place({ uses: { chat: { device: false, reason: "key" }, call: yes, phone: yes } }), {
    ...side,
    local: false,
    address: "api.example.com",
  })
  await says("Now: by the model you chose, at api.example.com.")
})

const line = (why: Parameters<typeof placeLine>[0]["why"], languages?: string[]) =>
  placeLine({ place: "server", live: false, why, languages }, { bytes: 12 * MB, total: 46 * MB }, undefined)

test("each reason has its line", () => {
  expect([
    line("device"),
    line("slow"),
    line("language", ["lt"]),
    line("files"),
    line("several"),
    line("phone"),
    line("key"),
    line("other"),
  ]).toEqual([
    "Now: on this device.",
    "Now: on the server. This device is too slow for it.",
    "Now: on the server. This device cannot do Lithuanian fast enough.",
    "Now: on the server. The files are still on their way, 12 of 46 MB.",
    "Now: on the server. This device can hold only one speech model, and your languages need more.",
    "Now: on the server.",
    "Now: on the server.",
    "Now: on the server.",
  ])
})
