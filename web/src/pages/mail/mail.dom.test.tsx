import { afterEach, beforeEach, expect, test } from "bun:test"
import type { MailAccount, MailMessage, MailMessageSummary } from "../../api/api.gen"
import { click, mount, settle, until, type Mounted } from "../../testing/dom"

Reflect.deleteProperty(Element.prototype, "animate")
const { t } = await import("../../i18n")
const { StatusProvider } = await import("../../shell/status")
const { default: Mail } = await import("./index")

const now = Math.floor(Date.now() / 1000)

const box = (over: Partial<MailAccount>): MailAccount => ({
  id: "ma_a",
  name: "Personal",
  address: "alex@example.com",
  accent: "primary",
  hasPassword: true,
  canSend: false,
  displayName: "",
  enabled: true,
  agents: "yes",
  syncedAt: now,
  created: 1,
  ...over,
})

const summary: MailMessageSummary = {
  id: "m1",
  account: "ma_a",
  from: { name: "Corner Shop", address: "shop@shop.example" },
  subject: "Confirm your address",
  preview: "Press the link",
  at: now,
  attachments: 0,
  junk: false,
}

const mail = (over: Partial<MailMessage>): MailMessage => ({
  ...summary,
  to: [],
  cc: [],
  body: "Press the link",
  references: [],
  received: now,
  ...over,
})

interface Sent {
  method: string
  path: string
  body: unknown
}
type Answer = (sent: Sent) => { status?: number; body?: unknown }

let answers: Record<string, Answer>
let sent: Sent[]
let boxes: MailAccount[]
let app: Mounted | undefined
const realFetch = globalThis.fetch

const wide = (width: number) =>
  (window as unknown as { happyDOM: { setViewport: (v: { width: number }) => void } }).happyDOM.setViewport({ width })

beforeEach(() => {
  sent = []
  boxes = [box({})]
  wide(1440)
  history.replaceState(null, "", "/mail")
  answers = {
    "GET /api/v1/mail/accounts": () => ({ body: { items: boxes } }),
    "GET /api/v1/mail/messages": () => ({ body: { items: [summary] } }),
    "GET /api/v1/mail/messages/m1": () => ({ body: mail({}) }),
    "GET /api/v1/codes": () => ({ body: { items: [] } }),
    "GET /api/v1/settings": () => ({ body: [] }),
    "GET /api/v1/aliases": () => ({ body: { service: "none" } }),
  }
  globalThis.fetch = ((input: RequestInfo | URL, init?: RequestInit) => {
    const { pathname } = new URL(input instanceof Request ? input.url : input, "http://localhost")
    const one = {
      method: init?.method ?? "GET",
      path: pathname,
      body: typeof init?.body === "string" ? (JSON.parse(init.body) as unknown) : undefined,
    }
    sent.push(one)
    const answer = answers[`${one.method} ${pathname}`]?.(one) ?? { status: 404, body: { detail: "not here" } }
    return Promise.resolve(
      new Response(answer.body === undefined ? null : JSON.stringify(answer.body), {
        status: answer.status ?? (answer.body === undefined ? 204 : 200),
        headers: { "Content-Type": "application/json" },
      }),
    )
  }) as typeof fetch
})

afterEach(() => {
  app?.unmount()
  app = undefined
  globalThis.fetch = realFetch
})

const start = () => {
  app = mount(
    <StatusProvider>
      <Mail />
    </StatusProvider>,
  )
}
const all = (selector: string) => [...document.querySelectorAll<HTMLElement>(selector)]
const button = (name: string) =>
  until(
    () =>
      all("button, [role=menuitem], [role=radio], [role=tab]").find(
        (b) => (b.getAttribute("aria-label") ?? b.textContent ?? "").trim() === name,
      ),
    `the button ${name}`,
  )
const press = async (name: string) => click(await button(name))
const text = () => document.body.textContent ?? ""
const shows = (what: string) => until(() => text().includes(what), what)
const made = (method: string, path: string) => sent.filter((s) => s.method === method && s.path === path)
const layout = () => document.querySelector("[data-slot=phone-layout]")
const row = () => until(() => all("li button").find((b) => b.textContent?.includes("Confirm your address")), "the mail")
const choice = (value: string) =>
  until(() => all("[role=radio]").find((r) => r.getAttribute("value") === value), `the choice ${value}`)
const labelled = (name: string) =>
  until(() => {
    const label = all("label").find((l) => l.textContent?.trim() === name) as HTMLLabelElement | undefined
    return label?.htmlFor ? document.querySelector<HTMLInputElement>(`#${CSS.escape(label.htmlFor)}`) : undefined
  }, `the field ${name}`)

async function type(field: HTMLInputElement, value: string) {
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")?.set?.call(field, value)
  field.dispatchEvent(new Event("input", { bubbles: true }))
  await settle()
}

test("a mail opens beside the list on a wide page and instead of it on a narrow one", async () => {
  start()
  await click(await row())
  await until(() => layout()?.getAttribute("data-view") === "detail", "the mail")
  expect(layout()?.getAttribute("data-mode")).toBe("wide")
  app?.unmount()
  wide(390)
  start()
  await row()
  expect(layout()?.getAttribute("data-mode")).toBe("narrow")
  expect(layout()?.getAttribute("data-view")).toBe("list")
  await click(await row())
  await until(() => layout()?.getAttribute("data-view") === "detail", "the mail")
  expect(all("[role=tab]")).toHaveLength(0)
})

test("an empty mailbox does not ask to choose a mail", async () => {
  answers["GET /api/v1/mail/messages"] = () => ({ body: { items: [] } })
  start()
  await shows(t("mailp.list.empty.title"))
  expect(text()).not.toContain(t("mailp.reader.empty.title"))
})

test("a link opens on the phone with one press", async () => {
  answers["GET /api/v1/mail/messages/m1"] = () => ({ body: mail({ linkSite: "shop.example" }) })
  answers["POST /api/v1/mail/messages/m1/open-link"] = () => ({ body: {} })
  start()
  await click(await row())
  await press(t("mailp.link.open"))
  await shows(t("mailp.link.opened"))
})

test("a link in a mail that looks like phishing asks first", async () => {
  answers["GET /api/v1/mail/messages/m1"] = () => ({ body: mail({ linkSite: "shop.example", lure: "strong" }) })
  answers["POST /api/v1/mail/messages/m1/open-link"] = () => ({ body: {} })
  start()
  await click(await row())
  await press(t("mailp.link.open"))
  await until(() => document.querySelector("[role=alertdialog]"), "the question")
  expect(sent.some((s) => s.method === "POST")).toBe(false)
})

test("a new mailbox is asked about agents, and a refused password is said at its field", async () => {
  boxes = []
  answers["POST /api/v1/mail/accounts"] = () => ({ status: 422, body: { detail: "no", code: "auth" } })
  start()
  await press(t("mailp.dialog.connect"))
  await press(t("mailp.dialog.go"))
  const address = await labelled(t("mailp.dialog.address"))
  await until(() => document.activeElement === address, "the address in focus")
  await type(address, "alex@example.com")
  await type(await labelled(t("mailp.account.field.password.label")), "app-password")
  await press(t("mailp.dialog.go"))
  await shows(t("mailp.dialog.agents.missing"))
  await until(() => document.activeElement?.getAttribute("value") === "yes", "the question in focus")
  expect(all("[role=dialog] [role=radio][aria-checked=true]")).toHaveLength(0)
  expect(made("POST", "/api/v1/mail/accounts")).toHaveLength(0)
  await click(await choice("no"))
  await press(t("mailp.dialog.go"))
  await shows(t("mailp.dialog.password.refused"))
  expect(made("POST", "/api/v1/mail/accounts")[0]?.body).toMatchObject({
    address: "alex@example.com",
    agents: false,
    imap: { host: "imap.example.com", port: 993 },
  })
})

test("the choice for agents names the mailboxes there are now", async () => {
  boxes = [box({}), box({ id: "ma_b", name: "Work", address: "alex@work.example", agents: "new" })]
  answers["PUT /api/v1/mail/agent-mailboxes"] = () => ({ body: { items: boxes } })
  start()
  await press(t("mailp.tabs.setup"))
  await press(t("mailp.box.answer"))
  await shows(t("mailp.agents.later"))
  await click(await choice("every"))
  await press(t("common.action.save"))
  await until(() => sent.find((s) => s.method !== "GET"), "the answer")
  expect(sent.find((s) => s.method !== "GET")?.body).toEqual({ see: "every" })
})

test("a mailbox that lost its password says so in the list and in the set-up", async () => {
  boxes = [box({ error: "auth" })]
  start()
  await press(t("mailp.lost.see", { count: 1 }))
  await shows(t("mailp.box.auth.title"))
  await press(t("mailp.box.enterPassword"))
  await until(() => document.querySelector("[role=dialog] input[type=password]"), "the password")
  await press(t("common.action.cancel"))
  await until(() => !document.querySelector("[role=dialog]"), "the closed dialog")
})

test("a key the alias service refuses is said at its field", async () => {
  answers["POST /api/v1/aliases"] =
    answers["PUT /api/v1/aliases"] =
    answers["POST /api/v1/aliases/connect"] =
      () => ({ status: 422, body: { detail: "no", code: "key" } })
  start()
  await press(t("mailp.tabs.setup"))
  await press(t("mailp.aliases.none.connect"))
  const field = await until(() => document.querySelector<HTMLInputElement>("[role=dialog] input[type=password]"), "key")
  await type(field, "alias-key")
  await press(t("mailp.dialog.go"))
  await shows(t("mailp.aliases.connect.refused", { name: "SimpleLogin" }))
  expect(sent.find((s) => s.method !== "GET")?.body).toEqual({ service: "simplelogin", key: "alias-key" })
  await press(t("common.action.cancel"))
  await until(() => !document.querySelector("[role=dialog]"), "the closed dialog")
})
