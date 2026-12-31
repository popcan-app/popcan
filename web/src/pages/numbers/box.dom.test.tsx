import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import type { ComponentProps } from "react"
import type { NumbersBox, NumbersOverview } from "../../api/api.gen"
import { boxNumber, boxServer, newBox, seconds } from "../../testing/boxes"
import { click, mount, settle, until, type Mounted } from "../../testing/dom"
import { serve } from "../../testing/server"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
Reflect.deleteProperty(Element.prototype, "animate")
const { StatusProvider } = await import("../../shell/status")
const { PhoneContext } = await import("../../shell/phone")
const { t } = await import("../../i18n")
const { clock } = await import("../../lib/format")
const { Composer } = await import("../calls/composer")
const { faultWords } = await import("./box-model")
const { default: Numbers } = await import("./index")

const phone = {
  dial: () => undefined,
  check: () => Promise.resolve("media"),
  snapshot: { connected: true, clockMs: 0 },
} as unknown as ComponentProps<typeof PhoneContext>["value"]

const account: NumbersOverview["accounts"][number] = {
  id: "ta_box",
  provider: "fritzbox",
  name: "FRITZ!Box",
  calls: false,
  checkedAt: 1,
  created: 1,
  hasSecret: true,
  hookPath: "/api/v1/hooks/numbers/abc",
  polls: true,
  releases: false,
  signsUrl: false,
}
const line: NumbersOverview["lines"][number] = {
  id: "tl_box",
  account: "ta_box",
  number: "+37060000000",
  label: "Home",
  accent: "primary",
  caps: ["sms"],
  created: 1,
  enabled: true,
  polledAt: 0,
  provider: "fritzbox",
  sms: true,
}
const usage = {
  accounts: [],
  lines: [],
  paused: false,
  sent: 0,
  since: 1_796_083_200,
  spend: [],
  stopAtCents: 0,
  stopAtMessages: 0,
}

let app: Mounted | undefined
let web: ReturnType<typeof serve>
let box: ReturnType<typeof boxServer>
let overview: NumbersOverview

const empty = (homeBoxes = true): NumbersOverview => ({
  accounts: [],
  lines: [],
  blocked: [],
  homeBoxes,
  paused: false,
  threads: 0,
  unread: 0,
})

beforeEach(() => {
  overview = empty()
})

afterEach(() => {
  app?.unmount()
  app = undefined
  web.stop()
})

function show(start?: NumbersBox, path = "/calls/numbers") {
  box = boxServer(start)
  web = serve({
    ...box.routes,
    "GET /numbers": () => overview,
    "GET /numbers/usage": () => usage,
    "GET /calls/overview": () => ({ trunks: [], routes: [], missed: 0, unheard: 0, toText: false }),
    "GET /calls/notice": () => ({ own: false, language: "en", kind: "recorded", phrases: [], scope: "on", version: 1 }),
    "GET /settings": () => [],
    "GET /models/roles": () => [],
    "DELETE /numbers/accounts/ta_box": () => undefined,
  })
  history.replaceState(null, "", path)
  app = mount(
    <StatusProvider>
      <PhoneContext value={phone}>
        <Numbers />
      </PhoneContext>
    </StatusProvider>,
  )
}

const connected = (start?: NumbersBox, path?: string) => {
  overview = { ...empty(), accounts: [account], lines: [line] }
  show(start, path)
}

const dialog = () => document.querySelector<HTMLElement>("[role=dialog], [role=alertdialog]")
const says = (words: string) => until(() => dialog()?.textContent?.includes(words), words)
const find = (name: string) =>
  [...(dialog()?.querySelectorAll<HTMLElement>("button, [role=radio]") ?? [])].find(
    (e) => e.textContent?.trim() === name || e.getAttribute("aria-label") === name,
  )
const press = async (name: string) =>
  click(
    await until(() => {
      const b = find(name)
      return b && !b.hasAttribute("disabled") && b
    }, name),
  )
const row = async (words: string) =>
  click(
    await until(
      () => [...document.querySelectorAll<HTMLElement>("button")].find((b) => b.textContent?.includes(words)),
      words,
    ),
  )
const field = (label: string) =>
  until(() => {
    const name = [...(dialog()?.querySelectorAll("label") ?? [])].find((l) => l.textContent?.trim() === label)
    return name && dialog()?.querySelector<HTMLInputElement>(`[id="${name.htmlFor}"]`)
  }, label)
const put = async (into: HTMLElement, value: string) => {
  Object.getOwnPropertyDescriptor(Object.getPrototypeOf(into), "value")?.set?.call(into, value)
  into.dispatchEvent(new Event("input", { bubbles: true }))
  await settle()
}
const type = async (label: string, value: string) => put(await field(label), value)
const fault = (f: keyof typeof faultWords, part: "short" | "next" = "short") =>
  t(`numbers.box.fault.${faultWords[f]}.${part}`)
const at = "/numbers/boxes"

const radio = (n: number) => until(() => dialog()?.querySelectorAll<HTMLElement>("[role=radio]")[n], `way ${n}`)
const send = () => document.querySelector<HTMLButtonElement>("button[type=submit]")

async function signIn() {
  await row(t("numbers.box.about"))
  await type(t("numbers.box.connect.password"), "x")
  await press(t("numbers.connect.action"))
}

const byHand = (more: Partial<NumbersBox> = {}) =>
  newBox({ own: false, user: "guest", confirm: { on: true, way: "phone", hasCode: false }, ...more })

test("a server that cannot connect a box does not offer it", async () => {
  overview = empty(false)
  show()
  await until(() => document.body.textContent?.includes(t("numbers.connect.sip.label")), "the choices")
  expect(document.body.textContent).not.toContain(t("numbers.box.about"))
})

test("the administrator password and one press connect a box", async () => {
  show()
  await row(t("numbers.box.about"))
  expect((await field(t("numbers.box.connect.address"))).value).toBe("192.168.178.1")
  await says(t("numbers.box.connect.about"))
  await says(t("numbers.box.connect.once"))
  expect(dialog()?.textContent).not.toContain(t("numbers.box.connect.user"))
  await press(t("numbers.connect.action"))
  await says(t("numbers.box.problem.password"))
  expect(web.sent("POST", at)).toEqual([])
  await type(t("numbers.box.connect.password"), "x")
  await press(t("numbers.connect.action"))
  await says(t("numbers.box.press.title"))
  await says(t("numbers.box.press.about"))
  expect(web.sent("POST", at)).toEqual([{ name: "FRITZ!Box", address: "192.168.178.1", password: "x" }])
  expect(dialog()?.querySelector("[role=meter]")?.getAttribute("aria-valuetext")).toMatch(/^(2:00|1:5\d)$/)
  box.press()
  await says(t("numbers.box.done.title", { number: "+37060000000" }))
  await says(t("numbers.box.done.calls"))
  await says(t("numbers.box.done.sms"))
  expect(web.sent("POST", `${at}/ta_box/phone`)).toEqual([])
  await press(t("common.action.done"))
  await says(t("numbers.firstCalls.title"))
})

test("a second press is asked for when the telephone needs one", async () => {
  show()
  box.twoPresses()
  await signIn()
  await says(t("numbers.box.press.about"))
  box.press()
  await says(t("numbers.box.press.again"))
  box.press()
  await says(t("numbers.box.done.calls"))
})

test("the user is asked for only when the box does not name it", async () => {
  show()
  box.refuse("user-name")
  await signIn()
  await says(fault("user-name", "next"))
  await press(t("numbers.connect.action"))
  await says(t("numbers.box.problem.user"))
  box.refuse(undefined)
  await type(t("numbers.box.connect.user"), "example")
  await press(t("numbers.connect.action"))
  await says(t("numbers.box.press.title"))
  expect(web.sent("POST", at).at(-1)).toEqual({
    name: "FRITZ!Box",
    address: "192.168.178.1",
    user: "example",
    password: "x",
  })
})

test("a box that lets Popcan make no user takes one the owner made", async () => {
  show()
  await signIn()
  await says(t("numbers.box.press.title"))
  box.fail("refused")
  await says(fault("refused"))
  await press(t("common.action.retry"))
  await press(t("numbers.box.connect.byHand"))
  await says(t("numbers.box.connect.own"))
  await says(t("numbers.box.connect.kept"))
  await type(t("numbers.box.connect.user"), "guest")
  await type(t("numbers.box.connect.passwordOf"), "y")
  await press(t("common.action.save"))
  await says(t("numbers.box.go.about"))
  expect(web.sent("PUT", `${at}/ta_box`)).toEqual([{ user: "guest", password: "y", keep: true }])
})

test("a further number is connected with a code, and one without its country is asked for", async () => {
  show(
    newBox({
      numbers: [boxNumber(), boxNumber({ number: "030123", full: undefined, sim: false, line: undefined })],
    }),
  )
  await signIn()
  await says(t("numbers.box.press.title"))
  box.press()
  await press(t("numbers.box.done.another"))
  await says(t("numbers.box.choose.sim"))
  await row("030123")
  await press(t("numbers.box.choose.next"))
  await says(t("numbers.box.go.codes"))
  await press(t("numbers.box.numbers.connect"))
  await says(t("numbers.box.problem.number"))
  expect(web.sent("POST", `${at}/ta_box/phone`)).toEqual([])
  await type(t("numbers.box.go.full"), "+370 600 00001")
  await press(t("numbers.box.numbers.connect"))
  await until(() => web.sent("POST", `${at}/ta_box/phone`).length === 1, "the telephone")
  expect(web.sent("POST", `${at}/ta_box/phone`)).toEqual([{ number: "030123", full: "+37060000001" }])
  box.press()
  await says(t("numbers.box.done.noSms"))
})

test("a box without a number says where to set one up", async () => {
  show(newBox({ numbers: [] }))
  await signIn()
  await says(t("numbers.box.press.title"))
  box.press()
  await says(t("numbers.box.none.about"))
  box.change({ numbers: [boxNumber()] })
  await press(t("numbers.box.check"))
  await says(t("numbers.box.go.codes"))
})

test("every fault at the sign-in says what to do, and nothing is lost", async () => {
  show()
  box.refuse("auth")
  await signIn()
  await says(fault("auth", "next"))
  for (const f of Object.keys(faultWords) as (keyof typeof faultWords)[]) {
    box.refuse(f)
    await type(t("numbers.box.connect.password"), `for ${f}`)
    if (find(t("numbers.connect.action")) && dialog()?.textContent?.includes(t("numbers.box.connect.user")))
      await type(t("numbers.box.connect.user"), "example")
    await press(t("numbers.connect.action"))
    await says(fault(f))
    await says(fault(f, "next"))
  }
  box.refuse("exists")
  await type(t("numbers.box.connect.password"), "again")
  await press(t("numbers.connect.action"))
  await says(t("numbers.box.taken.exists"))
  box.refuse(undefined)
  await type(t("numbers.box.connect.password"), "right")
  await press(t("numbers.connect.action"))
  await says(t("numbers.box.press.title"))
})

test("Stop ends the wait, and the next try begins with the password", async () => {
  show()
  await signIn()
  await press(t("common.action.stop"))
  await says(fault("confirm-expired"))
  expect(web.sent("POST", `${at}/ta_box/phone/stop`)).toHaveLength(1)
  await press(t("common.action.retry"))
  await type(t("numbers.box.connect.password"), "x")
  await press(t("common.action.save"))
  await says(t("numbers.box.press.title"))
  expect(web.sent("PUT", `${at}/ta_box`)).toEqual([{ password: "x" }])
})

test("no confirmation is started while Popcan waits so that the box does not lock", async () => {
  const later = seconds() + 1800
  connected(byHand({ confirm: { on: true, way: "phone", hasCode: false, heldUntil: later } }))
  await row(t("numbers.box.accounts.about", { count: 1 }))
  await press(t("numbers.box.numbers.connectOf", { number: "+37060000000" }))
  await says(fault("confirm-held", "next"))
  await says(t("numbers.box.again", { time: clock(later) }))
  expect(find(t("numbers.box.go.start"))?.hasAttribute("disabled")).toBe(true)
})

test("a telephone that does not sign in is checked again without another press", async () => {
  show()
  await signIn()
  await says(t("numbers.box.press.title"))
  box.press({ state: "failed", fault: "sip" })
  await says(fault("sip"))
  box.step("calls", { state: "done" })
  await press(t("common.action.retry"))
  await says(t("numbers.box.done.calls"))
  expect(web.sent("POST", at)).toHaveLength(1)
  expect(web.sent("POST", `${at}/ta_box/refresh`)).toHaveLength(1)
})

test("a telephone that signs in after all is seen without a press", async () => {
  const real = globalThis.setTimeout
  globalThis.setTimeout = ((run: () => void, ms?: number) => real(run, ms === 10_000 ? 20 : ms)) as typeof setTimeout
  try {
    show()
    await signIn()
    await says(t("numbers.box.press.title"))
    box.press({ state: "failed", fault: "sip" })
    await says(fault("sip"))
    box.step("calls", { state: "done" })
    await says(t("numbers.box.done.calls"))
    expect(web.sent("POST", `${at}/ta_box/refresh`)).toHaveLength(0)
  } finally {
    globalThis.setTimeout = real
  }
})

test("the page of a number shows the state of its box and leads to its telephone", async () => {
  connected(undefined, "/calls/numbers?line=tl_box")
  await says(t("numbers.box.line.needPhone"))
  await says(t("numbers.box.state.ok"))
  app?.unmount()
  web.stop()
  connected(newBox({ steps: [{ step: "sign-in", state: "failed", fault: "away" }] }), "/calls/numbers?line=tl_box")
  await says(fault("away", "next"))
  await press(t("numbers.box.state.open"))
  await says(t("numbers.box.numbers.title"))
})

test("from the page of a number its telephone is made", async () => {
  connected(undefined, "/calls/numbers?line=tl_box")
  await press(t("numbers.box.numbers.connect"))
  await says(t("numbers.box.go.codes"))
})

test("the page of a number shows a wait for a press, with Stop", async () => {
  const later = seconds() + 60
  connected(
    newBox({
      numbers: [boxNumber({ phone: "making" })],
      steps: [{ step: "phone", state: "waiting", until: later }],
      confirm: { on: true, way: "phone", hasCode: false, pressBy: later },
    }),
    "/calls/numbers?line=tl_box",
  )
  await says(t("numbers.box.state.waiting"))
  await press(t("common.action.stop"))
  await says(fault("confirm-expired"))
})

test("the account of a box says what holds SMS back", async () => {
  const later = seconds() + 1800
  connected(newBox({ confirm: { on: false, way: "phone", hasCode: false, heldUntil: later } }))
  await row(t("numbers.box.accounts.about", { count: 1 }))
  await says(t("numbers.box.state.held", { time: clock(later) }))
  await says(t("numbers.box.state.off"))
})

test("the account of a box says when SMS are not encrypted at home, and only then", async () => {
  connected()
  await row(t("numbers.box.accounts.about", { count: 1 }))
  await says(t("numbers.box.sms.done"))
  expect(dialog()?.textContent).not.toContain(t("numbers.box.sms.plain"))
  app?.unmount()
  web.stop()
  connected(newBox({ plain: true }))
  await row(t("numbers.box.accounts.about", { count: 1 }))
  await says(t("numbers.box.sms.plain"))
})

test("a telephone somebody removed on the box is made again from its account", async () => {
  connected()
  box.step("phone", { state: "failed", fault: "phone-gone" })
  await row(t("numbers.box.accounts.about", { count: 1 }))
  await says(fault("phone-gone", "next"))
  await press(t("numbers.box.numbers.connectOf", { number: "+37060000000" }))
  await says(fault("phone-gone"))
  await press(t("common.action.retry"))
  await press(t("numbers.box.numbers.connect"))
  await says(t("numbers.box.press.title"))
})

test("the way to confirm an SMS is chosen, a code only with its secret", async () => {
  connected(byHand())
  await row(t("numbers.box.accounts.about", { count: 1 }))
  await says(t("numbers.box.confirm.phone.need"))
  await click(await radio(1))
  await press(t("common.action.save"))
  await says(t("numbers.box.problem.secret"))
  expect(web.sent("PUT", `${at}/ta_box/confirm`)).toEqual([])
  await type(t("numbers.box.confirm.secret"), "JBSWY3DPEHPK3PXP")
  await press(t("common.action.save"))
  await until(() => web.sent("PUT", `${at}/ta_box/confirm`).length === 1, "the code")
  await until(() => dialog()?.querySelectorAll("[role=radio]")[1]?.getAttribute("aria-checked") === "true", "code")
  await click(await radio(2))
  await until(() => web.sent("PUT", `${at}/ta_box/confirm`).length === 2, "the press")
  expect(web.sent("PUT", `${at}/ta_box/confirm`)).toEqual([
    { way: "code", secret: "JBSWY3DPEHPK3PXP" },
    { way: "press" },
  ])
})

test("another certificate is taken only after the owner saw it", async () => {
  const offered = "4f".repeat(32)
  connected(newBox({ offered }))
  await row(t("numbers.box.accounts.about", { count: 1 }))
  await says(fault("certificate"))
  await press(t("callsp.trunk.certificate.review"))
  await says(t("numbers.box.certificate.usual"))
  expect(web.sent("PUT", `${at}/ta_box`)).toEqual([])
  await press(t("callsp.trunk.certificate.accept"))
  await until(() => web.sent("PUT", `${at}/ta_box`).length === 1, "the word")
  expect(web.sent("PUT", `${at}/ta_box`)).toEqual([{ certificate: offered }])
})

test("a refused password is entered again, and only that is sent", async () => {
  connected(newBox({ steps: [{ step: "sign-in", state: "failed", fault: "auth" }] }))
  await row(t("numbers.box.accounts.about", { count: 1 }))
  await press(t("numbers.account.edit"))
  await type(t("numbers.box.connect.password"), "new")
  await press(t("common.action.save"))
  await until(() => web.sent("PUT", `${at}/ta_box`).length === 1, "the change")
  expect(web.sent("PUT", `${at}/ta_box`)).toEqual([{ password: "new" }])
})

test("a box from before gets a user of Popcan's own", async () => {
  connected(byHand({ numbers: [boxNumber({ phone: "ready" })] }))
  await row(t("numbers.box.accounts.about", { count: 1 }))
  await says(t("numbers.box.own.offer"))
  await press(t("numbers.box.own.action"))
  await says(t("numbers.box.connect.passwordAgain"))
  await type(t("numbers.box.connect.password"), "x")
  await press(t("common.action.save"))
  await says(t("numbers.box.press.title"))
  expect(web.sent("PUT", `${at}/ta_box`)).toEqual([{ password: "x" }])
  box.press()
  await until(() => !dialog()?.textContent?.includes(t("numbers.box.press.title")), "the end of the press")
})

test("a setup that was cut off asks for the password again", async () => {
  connected()
  box.step("user", { state: "failed", fault: "owner" })
  await row(t("numbers.box.accounts.about", { count: 1 }))
  await says(fault("owner", "next"))
  await press(t("numbers.account.edit"))
  await press(t("common.action.save"))
  await says(t("numbers.box.problem.password"))
})

test("the account says why there are no codes, and nothing when there are", async () => {
  connected()
  await row(t("numbers.box.accounts.about", { count: 1 }))
  await says(t("numbers.box.state.ok"))
  expect(dialog()?.textContent).not.toContain(t("numbers.box.confirm.title"))
  expect(find(t("numbers.box.own.action"))).toBeUndefined()
  app?.unmount()
  web.stop()
  connected(newBox({ confirm: { on: true, way: "phone", hasCode: false, noCode: "clock" } }))
  await row(t("numbers.box.accounts.about", { count: 1 }))
  await says(fault("clock", "next"))
  await says(t("numbers.box.confirm.title"))
})

test("a box is disconnected together with its telephones", async () => {
  connected()
  await row(t("numbers.box.accounts.about", { count: 1 }))
  await press(t("numbersp.account.remove.action"))
  await says(t("numbers.box.disconnect", { count: 1 }))
  await press(t("numbersp.account.remove.action"))
  await until(() => web.asked.find((a) => a.method === "DELETE"), "the end")
  expect(web.asked.find((a) => a.method === "DELETE")?.query).toBe("?sip=true")
})

test("a long text says how many SMS it becomes, and one too long is not sent", async () => {
  show()
  app?.unmount()
  const sent: string[] = []
  app = mount(
    <Composer
      name="Ona"
      peer="+37060000001"
      line={line}
      onSend={(text) => {
        sent.push(text)
        return Promise.resolve(undefined)
      }}
    />,
  )
  const area = await until(() => document.querySelector("textarea"), "the field")
  await put(area, "a".repeat(71))
  await until(() => document.body.textContent?.includes(t("numbers.box.parts.count", { count: 2 })), "two")
  await put(area, "a".repeat(281))
  await until(() => document.body.textContent?.includes(t("numbers.box.parts.long")), "too long")
  expect(send()?.disabled).toBe(true)
  await put(area, "Hello")
  await click(await until(() => send()?.disabled === false && send(), "Send"))
  expect(sent).toEqual(["Hello"])
})
