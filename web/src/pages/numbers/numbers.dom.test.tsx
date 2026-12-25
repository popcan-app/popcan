import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import type { ComponentProps } from "react"
import { click, mount, press as pressKey, settle, until, type Mounted } from "../../testing/dom"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
Reflect.deleteProperty(Element.prototype, "animate")
const { StatusProvider } = await import("../../shell/status")
const { PhoneContext } = await import("../../shell/phone")
const { t } = await import("../../i18n")
const { shortDate } = await import("../../lib/format")
const { default: Numbers } = await import("./index")

const phone = {
  dial: () => undefined,
  check: () => Promise.resolve("media"),
  snapshot: { connected: true },
} as unknown as ComponentProps<typeof PhoneContext>["value"]

const account = {
  id: "ta_1",
  provider: "plivo",
  name: "Provider One",
  calls: false,
  checkedAt: 1,
  created: 1,
  hasSecret: true,
  account: "MA1",
  hookPath: "/api/v1/hooks/numbers/abc",
  polls: false,
  releases: true,
  signsUrl: true,
}
const sipAccount = { ...account, id: "tr_1", provider: "sip", name: "Calls for Work", releases: false }
const line = {
  id: "tl_1",
  account: "ta_1",
  number: "+12025550143",
  label: "Work",
  accent: "primary",
  caps: ["sms"],
  created: 1,
  enabled: true,
  polledAt: 0,
  provider: "plivo",
  sms: true,
}
const trunk = {
  id: "tr_1",
  name: "Calls for Work",
  host: "sip.example.net",
  port: 0,
  username: "201",
  created: 1,
  hasPassword: true,
  srtp: true,
  state: "registered",
  transport: "tls",
  line: "tl_1",
}
const overview = {
  lines: [line],
  accounts: [account, sipAccount],
  blocked: [],
  paused: false,
  unread: 0,
  threads: 1,
  hookOrigin: "https://lab.example.net",
}
const calls = {
  trunks: [trunk],
  routes: [{ line: "tl_1", voice: true, voicemail: true }],
  missed: 0,
  unheard: 0,
  toText: false,
}
const usage = {
  accounts: [
    {
      account: "ta_1",
      balance: { currency: "USD", micros: 11_300_000 },
      checkedAt: 1,
      hasBalance: true,
      hasSpend: true,
      monthSpend: { currency: "USD", micros: 7_420_000 },
      priceUnknown: false,
    },
  ],
  lines: [{ line: "tl_1", sent: 17, cost: [{ currency: "USD", micros: 1_120_000 }] }],
  paused: false,
  sent: 17,
  since: Date.parse("2026-12-01T00:00:00Z") / 1000,
  spend: [],
  stopAtCents: 1000,
  stopAtMessages: 0,
}
const notice = {
  own: false,
  language: "en",
  kind: "recorded",
  phrases: [
    { language: "en", recorded: "This call is recorded.", transcribed: "This call is recorded and transcribed." },
    { language: "de", recorded: "Dieses Gespräch wird aufgezeichnet.", transcribed: "Aufgezeichnet." },
  ],
  scope: "on",
  start: "after",
  version: 3,
}
const setting = (key: string, value: string) => ({
  key,
  value,
  default: value,
  group: "calls",
  isSet: true,
  kind: "enum",
})
const settings = [
  setting("calls.record", "manual"),
  setting("calls.transcribe", "off"),
  setting("calls.captions", "false"),
  setting("calls.recordStart", "after"),
  setting("calls.noticeLanguage", "en"),
  setting("calls.keepDays", "30"),
  setting("calls.soundPort", "20000"),
  setting("calls.publicAddress", ""),
  setting("numbers.blockSpam", "true"),
]
const away = {
  id: "mc_1",
  name: "Example Speech",
  kind: "model",
  provider: "openai",
  model: "",
  keySet: true,
  default: true,
  createdAt: 1,
  testOk: true,
}

const answers: Record<string, unknown> = {}
const sent: { method: string; path: string; body: unknown }[] = []
const realFetch = globalThis.fetch
let app: Mounted | undefined

beforeEach(() => {
  sent.length = 0
  Object.assign(answers, {
    "/api/v1/numbers": overview,
    "/api/v1/numbers/usage": usage,
    "/api/v1/calls/overview": calls,
    "/api/v1/calls/notice": notice,
    "/api/v1/settings": settings,
    "/api/v1/models/roles": [{ role: "stt", local: false, problem: "unset" }],
    "/api/v1/agent/connections": [away],
  })
  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(input instanceof Request ? input.url : String(input), "http://localhost")
    const method = init?.method ?? "GET"
    if (method !== "GET") {
      const body: unknown = typeof init?.body === "string" ? JSON.parse(init.body) : undefined
      sent.push({ method, path: url.pathname + url.search, body })
    }
    const body = method === "GET" ? answers[url.pathname] : {}
    return new Response(JSON.stringify(body ?? { detail: "not here" }), {
      status: body ? 200 : 404,
      headers: { "Content-Type": "application/json" },
    })
  }) as typeof fetch
})

afterEach(() => {
  app?.unmount()
  app = undefined
  globalThis.fetch = realFetch
  narrow(1280)
})

const narrow = (width: number) =>
  (window as unknown as { happyDOM: { setViewport: (v: { width: number }) => void } }).happyDOM.setViewport({ width })
const text = () => document.body.textContent ?? ""
const dialog = () => document.querySelector<HTMLElement>("[role=dialog], [role=alertdialog]")
const inside = (root: ParentNode, name: string) =>
  [...root.querySelectorAll<HTMLElement>("button, a[href], [role=radio], [role=switch], [role=checkbox]")].find(
    (e) => e.textContent?.trim() === name || e.getAttribute("aria-label") === name,
  )
const says = (words: string) => until(() => text().includes(words), words)
const press = async (name: string) => click(await until(() => inside(document, name), name))
const pressIn = async (name: string) =>
  click(await until(() => dialog() && inside(dialog() ?? document, name), `${name} in the dialog`))
const row = async (words: string) =>
  click(
    await until(
      () => [...document.querySelectorAll<HTMLElement>("button")].find((b) => b.textContent?.includes(words)),
      words,
    ),
  )
async function type(label: string, value: string) {
  const field = await until(() => {
    const name = [...(dialog()?.querySelectorAll("label") ?? [])].find((l) => l.textContent?.trim() === label)
    return name && dialog()?.querySelector<HTMLInputElement>(`[id="${name.htmlFor}"]`)
  }, label)
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")?.set?.call(field, value)
  field.dispatchEvent(new Event("input", { bubbles: true }))
  await settle()
}
const sends = (method: string, path: string) =>
  until(() => sent.find((s) => s.method === method && s.path === path), `${method} ${path}`)

function show(path = "/calls/numbers") {
  history.replaceState(null, "", path)
  app = mount(
    <StatusProvider>
      <PhoneContext value={phone}>
        <Numbers />
      </PhoneContext>
    </StatusProvider>,
  )
}

test("without an account the page offers the services and an own server", async () => {
  answers["/api/v1/numbers"] = { ...overview, lines: [], accounts: [] }
  answers["/api/v1/calls/overview"] = { ...calls, trunks: [], routes: [] }
  show()
  await says(t("numbers.empty.title"))
  expect(text()).toContain(t("numbers.connect.sip.label"))
  expect(text()).not.toContain(t("numbers.recording.title"))
  await row(t("numbers.connect.service.about", { service: "Twilio" }))
  await until(() => dialog()?.textContent?.includes("Account SID"), "the sign-in")
})

test("a wide page has every part, with what lines do and what was spent", async () => {
  show()
  await says("+12025550143")
  await says(t("numbers.line.voicemail", { what: t("numbers.line.does.both") }))
  await says(t("numbers.accounts.noHook"))
  await says("$7.42")
  await says(t("numbers.month.of", { limit: "$10.00" }))
  await says(t("numbers.notice.hears", { phrase: "This call is recorded." }))
  for (const title of ["listening", "recording", "calling"] as const)
    expect(document.querySelector(`[data-part=${title}]`)).not.toBeNull()
})

test("on a narrow page three parts have a page of their own", async () => {
  narrow(390)
  show()
  await says(t("numbers.how.title"))
  expect(document.querySelector("[data-part=recording]")).toBeNull()
  await row(t("numbers.recording.title"))
  await until(() => location.search === "?part=recording", "the address")
  await until(() => document.querySelector("[data-part=recording]"), "the part")
  expect(text()).not.toContain("+12025550143")
})

test("a broken account shows on the line and offers the certificate", async () => {
  answers["/api/v1/calls/overview"] = {
    ...calls,
    trunks: [{ ...trunk, state: "failed", error: "certificate", certificate: "4f".repeat(32) }],
  }
  show()
  await says(t("numbers.line.broken.callsOnly", { why: t("numbers.trouble.certificate.short") }))
  await row("Calls for Work")
  await pressIn(t("callsp.trunk.certificate.review"))
  await until(() => dialog()?.textContent?.includes(t("numbers.certificate.known")), "the certificate")
  await pressIn(t("callsp.trunk.certificate.accept"))
  const s = await sends("POST", "/api/v1/calls/trunks/tr_1/certificate")
  expect(s.body).toEqual({ fingerprint: "4f".repeat(32) })
})

test("an account whose server does not say where it sees Popcan says what to do", async () => {
  answers["/api/v1/calls/overview"] = { ...calls, trunks: [{ ...trunk, addressUnknown: true }] }
  show()
  await row("Calls for Work")
  await until(() => dialog()?.textContent?.includes(t("numbers.account.deaf.next")), "the advice")
  expect(dialog()?.textContent).toContain(t("numbers.account.deaf.short"))
})

test("a line is opened by its address, renamed, and its voicemail turned off", async () => {
  show("/calls/numbers?line=tl_1")
  await pressIn(t("inbox.calls.settings.voicemail.label"))
  expect((await sends("PUT", "/api/v1/calls/routes/tl_1")).body).toEqual({ voicemail: false })
  await type(t("numbers.line.name"), "Codes")
  await pressIn(t("numbersp.lineSettings.save"))
  expect((await sends("PUT", "/api/v1/numbers/lines/tl_1")).body).toEqual({
    label: "Codes",
    accent: "primary",
    enabled: true,
    sms: true,
  })
  await until(() => location.search === "", "the page without the line")
})

test("a number is released only after it was typed", async () => {
  show("/calls/numbers?line=tl_1")
  await pressIn(t("numbers.release.open"))
  await until(() => dialog()?.textContent?.includes(t("numbers.release.deleted")), "the question")
  expect(inside(dialog() ?? document, t("numbersp.release.action"))?.hasAttribute("disabled")).toBe(true)
  await type(t("numbersp.release.confirm"), "+1 202 555 0143")
  await pressIn(t("numbersp.release.action"))
  expect((await sends("POST", "/api/v1/numbers/lines/tl_1/release")).body).toEqual({ confirm: "+1 202 555 0143" })
})

test("a provider is disconnected together with the SIP accounts of its numbers", async () => {
  show()
  await row("Provider One")
  await until(() => dialog()?.textContent?.includes("https://lab.example.net/api/v1/hooks/numbers/abc"), "the webhook")
  await pressIn(t("numbersp.account.remove.action"))
  await until(() => dialog()?.textContent?.includes(t("numbers.disconnect.sip")), "the question")
  await pressIn(t("numbersp.account.remove.action"))
  await sends("DELETE", "/api/v1/numbers/accounts/ta_1?sip=true")
})

test("the notice goes off only after the text was read", async () => {
  show()
  await says(t("callsp.notice.label"))
  const select = await until(
    () => document.querySelector<HTMLElement>(`[data-part=recording] [aria-label="${t("callsp.notice.label")}"]`),
    "the choice",
  )
  await click(select)
  const never = await until(
    () =>
      [...document.querySelectorAll<HTMLElement>("[role=option]")].find(
        (o) => o.textContent?.trim() === t("numbers.notice.choice.off"),
      ),
    "never",
  )
  never.focus()
  await pressKey("Enter")
  await until(() => dialog()?.textContent?.includes(t("callsp.notice.dialog.law")), "the text")
  expect(inside(dialog() ?? document, t("callsp.notice.dialog.off"))?.hasAttribute("disabled")).toBe(true)
  await click(await until(() => dialog()?.querySelector("[role=checkbox]"), "the box"))
  await pressIn(t("callsp.notice.dialog.off"))
  expect((await sends("PUT", "/api/v1/calls/notice")).body).toEqual({ scope: "off", version: 3, accepted: true })
})

test("a company listens only after the owner agreed, and nothing is sent before", async () => {
  show()
  const key = await until(
    () => document.querySelectorAll<HTMLElement>("[data-part=listening] [role=radio]")[2],
    "a model by key",
  )
  await click(key)
  await until(
    () => dialog()?.textContent?.includes(t("numbers.consent.goes", { address: "api.openai.com" })),
    "the host",
  )
  expect(sent).toEqual([])
  await click(await until(() => dialog()?.querySelector("[role=checkbox]"), "the box"))
  await pressIn(t("numbers.consent.action"))
  expect((await sends("PUT", "/api/v1/models/roles/stt")).body).toEqual({ connection: "mc_1" })
  expect((await sends("PUT", "/api/v1/settings/calls.transcribe")).body).toEqual({ value: "any" })
})

test("the date the owner agreed is told", async () => {
  const at = 1_790_000_000
  answers["/api/v1/settings"] = [{ ...setting("calls.transcribe", "any"), changed: at }]
  answers["/api/v1/models/roles"] = [
    { role: "stt", local: false, address: "api.openai.com", connectionName: "Example Speech", usedModel: "speech-1" },
  ]
  show()
  await says(t("numbers.listening.since", { date: shortDate(at) }))
})

test("without a model at home nothing is turned on", async () => {
  show()
  await click(
    await until(() => document.querySelectorAll<HTMLElement>("[data-part=listening] [role=radio]")[1], "a home model"),
  )
  await says(t("numbers.listening.none"))
  expect(sent).toEqual([])
})

test("limits are saved, and a reached one says until when", async () => {
  answers["/api/v1/numbers/usage"] = { ...usage, paused: true }
  show()
  await says(t("numbers.month.note.limit", { date: "January 1" }))
  await press(t("numbers.month.raise"))
  await type(t("numbers.limits.money.label"), "20,5")
  await pressIn(t("common.action.save"))
  expect((await sends("PUT", "/api/v1/settings/numbers.stopAtCents")).body).toEqual({ value: "2050" })
})

test("the check of the sound says what to open", async () => {
  show()
  await row(t("numbers.calling.sound.about"))
  await pressIn(t("numbers.sound.check"))
  await until(() => dialog()?.textContent?.includes(t("numbers.sound.none", { port: "20000" })), "what to open")
})

test("a new SIP account carries the calls of a number", async () => {
  answers["/api/v1/calls/overview"] = { ...calls, trunks: [], routes: [] }
  answers["/api/v1/numbers"] = { ...overview, accounts: [account] }
  show("/calls/numbers?line=tl_1")
  await pressIn(t("numbers.line.addCalls"))
  await type(t("callsp.trunk.field.host"), "sip.example.net")
  await type(t("callsp.trunk.field.username"), "201")
  await pressIn(t("numbers.connect.action"))
  await until(() => dialog()?.textContent?.includes(t("callsp.trunk.problem.password")), "what is missing")
  await type(t("callsp.trunk.field.password"), "x")
  await pressIn(t("numbers.connect.action"))
  expect((await sends("POST", "/api/v1/calls/trunks")).body).toEqual({
    name: "Calls for Work",
    host: "sip.example.net",
    transport: "tls",
    srtp: true,
    username: "201",
    password: "x",
    line: "tl_1",
  })
  await until(() => dialog()?.textContent?.includes(t("numbers.firstCalls.title")), "before the first call")
})
