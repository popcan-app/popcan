import { afterEach, expect, mock, test } from "bun:test"
import { click, until, type Mounted } from "../testing/dom"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { heading, holding, named, openPage, restore, serve, setNarrow } = await import("../testing/page")
const { t } = await import("../i18n")
const { default: Phone } = await import("./phone")

class Quiet extends EventTarget {
  static readonly OPEN = 1
  readyState = 0
  send() {}
  close() {}
}
Object.assign(globalThis, { WebSocket: Quiet })

let app: Mounted | undefined

afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.replaceChildren()
  restore()
})

const shop = {
  app: "com.example.shop",
  package: "com.example.shop",
  label: "Shop",
  user: 0,
  asks: [{ at: 1, id: "ask_1", item: "inb_1", kind: "ask", title: "Pay?" }],
  enabled: true,
  state: "ask",
  system: false,
  unread: 0,
  versionCode: 1,
  use: { display: 2, kind: "agent", chat: "c1", title: "Order the basket" },
}

const pay = {
  id: "inb_1",
  kind: "approval",
  status: "pending",
  source: "agent",
  sender: "Assistant",
  senderKey: "agent",
  title: "Pay the shop",
  body: "",
  nonce: "n0",
  createdAt: 1_800_000_000,
  asker: { kind: "agent" },
  actions: [],
  options: [],
  thread: [],
  allowText: false,
  canAlways: false,
  needsYou: true,
  reply: false,
  unread: false,
  warning: "pays",
  payment: { amount: "12.50", currency: "EUR", to: "Shop" },
}

const phone = (work?: object) =>
  serve({
    "/inbox/inb_1": pay,
    "/device": { name: "Phone", kind: "phone", state: "running", connected: true, ready: true, features: [], work },
    "/apps/workspaces": {
      apps: [shop],
      asks: 1,
      at: 0,
      auto: true,
      incoming: [],
      phone: { state: "running", connected: true, off: false, usedBytes: 50, allBytes: 100 },
      updates: 0,
    },
    "POST /device/restart": {},
    "POST /device/stop": {},
  })

const more = () => document.querySelector<HTMLElement>('[data-slot="page-header-extra"] [data-slot="more-menu"]')
const item = (label: string) => until(() => named(label, "[role=menuitem]"), label)

for (const [narrow, label, path] of [
  [true, t("common.action.restart"), "/device/restart"],
  [false, t("apps.phone.stop.action"), "/device/stop"],
] as const)
  test(`"${label}" is in the menu and asks first, narrow: ${narrow}`, async () => {
    setNarrow(narrow)
    const sent = phone()
    app = await openPage("/phone", Phone)
    await click(await until(more, "More"))
    await click(await item(label))
    const box = await until(() => document.querySelector('[role="dialog"]'), "the question")
    expect(sent.some((s) => s.path === path)).toBe(false)
    await click(named(label, "button", box)!)
    await until(() => sent.some((s) => s.path === path), "the request")
    await until(() => !document.querySelector('[role="dialog"], [role="menu"]'), "the end of the question")
  })

test("the phone cannot be turned off or restarted while a copy is saved", async () => {
  setNarrow(true)
  phone({ kind: "copy", since: 1 })
  app = await openPage("/phone", Phone)
  await click(await until(more, "More"))
  for (const label of [t("common.action.restart"), t("apps.phone.stop.action")])
    expect((await item(label)).hasAttribute("data-disabled")).toBe(true)
})

test("on a narrow screen the other screens are chosen from a list below", async () => {
  setNarrow(true)
  phone()
  app = await openPage("/phone", Phone)
  const row = await until(() => holding(t("apps.phone.screens.other")), "the screens")
  expect(row.textContent).toContain(t("apps.phone.screens.own"))
  await click(row)
  const box = await until(() => document.querySelector('[role="dialog"]'), "the list")
  await click(holding("Order the basket", "button", box)!)
  await until(() => location.search === "?display=2", "the other screen")
  expect(document.querySelector('[role="dialog"]')).toBeNull()
  const now = await until(() => holding("Order the basket"), "the row of the screen")
  expect(now.textContent).toContain("Shop")
  expect(now.textContent).toContain("Needs you")
  expect(document.querySelectorAll('a[href="/agent/c1"]')).toHaveLength(1)
})

for (const narrow of [true, false])
  test(`the question of a screen is whole beside the phone and short in its picture, narrow: ${narrow}`, async () => {
    setNarrow(narrow)
    phone()
    app = await openPage("/phone?display=2", Phone)
    const card = await until(() => document.querySelector('section[aria-label="Pay the shop"]'), "the question")
    expect(card.closest('[data-slot="screen-preview"]') !== null).toBe(narrow)
    expect(card.querySelector(".text-3xl") !== null).toBe(!narrow)
  })

test("on a narrow screen a part of the phone has its name and the way back in the top line", async () => {
  setNarrow(true)
  phone()
  app = await openPage("/phone/notifications", Phone)
  await until(() => heading() === t("apps.phone.notes.title"), "the name")
  expect(document.querySelectorAll("h1")).toHaveLength(1)
  await click(named(t("apps.phone.toPhone"))!)
  await until(() => heading() === t("shell.section.phone"), "the phone")
})
