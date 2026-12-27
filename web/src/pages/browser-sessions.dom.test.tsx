import { afterEach, expect, mock, test } from "bun:test"
import type { BrowserSession, BrowserSessions } from "../api/api.gen"
import { click, until, type Mounted } from "../testing/dom"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { heading, holding, named, openPage, restore, serve, setNarrow } = await import("../testing/page")
const { t } = await import("../i18n")
const { default: Page } = await import("./browser-sessions")

let app: Mounted | undefined

afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.replaceChildren()
  restore()
})

const session = (over: Partial<BrowserSession>): BrowserSession => ({
  id: "s_1",
  name: "work",
  shared: false,
  madeBy: { kind: "skill", id: "shop", name: "shop" },
  madeAt: 1_766_000_000,
  usedAt: 1_766_000_000,
  keep: "days",
  days: 30,
  byOwner: false,
  inUse: false,
  removing: false,
  known: true,
  bytes: 2048,
  sites: ["shop.example"],
  pages: [],
  ...over,
})
const shared = session({
  id: "shared",
  name: "",
  shared: true,
  madeBy: undefined,
  madeAt: undefined,
  usedAt: undefined,
  keep: "always",
  days: undefined,
  sites: ["mail.example", "shop.example"],
  pages: [{ id: "p", title: "Orders", url: "https://shop.example/orders", display: 0, shown: true }],
})

async function open(over: Partial<BrowserSessions>, more: Parameters<typeof serve>[0] = {}) {
  const sent = serve({ "/browser-sessions": { state: "ready", max: 16, sessions: [shared], ...over }, ...more })
  app = await openPage("/browser-sessions", Page)
  await until(() => holding(t("browsersessions.shared.name")), "the shared session")
  return sent
}

const text = () => document.body.textContent ?? ""
const question = () => until(() => document.querySelector('[role="alertdialog"]'), "the question")
async function fromMenu(label: string) {
  await click(
    await until(() => document.querySelector('[data-slot="page-header-extra"] [data-slot="more-menu"]'), "More"),
  )
  await click(await until(() => named(label, "[role=menuitem]"), label))
}

test("without separate sessions the page says when one is made, and shows the shared one", async () => {
  await open({})
  expect(text()).toContain(t("browsersessions.none.title"))
  expect(text()).toContain("https://shop.example/orders")
  expect(named(t("browsersessions.site.signOut.label", { site: "mail.example" }))).toBeDefined()
})

test("clearing the shared session says how much is lost before anything is sent", async () => {
  const sent = await open({}, { "POST /browser-sessions/shared/clear": {} })
  await fromMenu(t("browsersessions.clear.label"))
  const asked = await question()
  expect(asked.textContent).toContain("You lose the sign-ins at 2 sites.")
  expect(sent).toHaveLength(0)
  await click(named(t("browsersessions.clear.confirm"), "button", asked)!)
  await until(() => sent.length === 1, "cleared")
  expect(sent[0]).toEqual({ method: "POST", path: "/browser-sessions/shared/clear", body: {} })
})

test("one site is signed out of after a question", async () => {
  const sent = await open({}, { "POST /browser-sessions/shared/clear": {} })
  await click(named(t("browsersessions.site.signOut.label", { site: "mail.example" }))!)
  await click(named(t("browsersessions.clear.confirm"), "button", await question())!)
  await until(() => sent.length === 1, "signed out")
  expect(sent[0]?.body).toEqual({ site: "mail.example" })
})

test("on a phone a session takes the place of the list and is removed from its menu", async () => {
  setNarrow(true)
  const sent = await open({ sessions: [shared, session({})] }, { "DELETE /browser-sessions/s_1": {} })
  await click(holding("work")!)
  await until(() => heading() === "work", "the session in the top line")
  expect(text()).toContain("Skill shop")
  await fromMenu(t("browsersessions.remove.label"))
  await click(named(t("browsersessions.remove.confirm"), "button", await question())!)
  await until(() => sent.length === 1, "removed")
  await until(() => heading() === t("shell.section.browsersessions"), "the list")
})

test("a session in use says so and cannot be removed", async () => {
  setNarrow(true)
  await open({ sessions: [shared, session({ inUse: true })] })
  await click(holding("work")!)
  await until(() => text().includes(t("browsersessions.inUse.text")), "why")
  await click(
    await until(() => document.querySelector('[data-slot="page-header-extra"] [data-slot="more-menu"]'), "More"),
  )
  const item = await until(() => named(t("browsersessions.remove.label"), "[role=menuitem]"), "remove")
  expect(item.getAttribute("aria-disabled")).toBe("true")
})

test("only unused sessions are removed together, by name", async () => {
  const sent = await open(
    { sessions: [shared, session({}), session({ id: "s_2", name: "busy", inUse: true })] },
    { "POST /browser-sessions/remove-unused": {} },
  )
  await fromMenu(t("browsersessions.removeUnused.label"))
  const asked = await question()
  expect(asked.textContent).toContain("Remove 1 unused session?")
  expect(asked.textContent).not.toContain("busy")
  await click(named(t("browsersessions.remove.confirm"), "button", asked)!)
  await until(() => sent.length === 1, "removed")
})

test("a refusal is shown in words", async () => {
  await open(
    {},
    {
      "POST /browser-sessions/shared/show": () =>
        new Response(JSON.stringify({ detail: "raw", code: "phone-off" }), { status: 503 }),
    },
  )
  await click(named(t("browsersessions.open"))!)
  await until(() => document.querySelector('[role="alert"]')?.textContent === t("browsersessions.error.phone"), "why")
})

for (const [state, title] of [
  ["off", "browsersessions.phoneOff.title"],
  ["old", "browsersessions.phoneOld.title"],
  ["error", "browsersessions.phoneError.title"],
] as const)
  test(`the page works while the phone is ${state}`, async () => {
    const blank = { known: false, bytes: 0, sites: [], pages: [] }
    await open({ state, sessions: [{ ...shared, ...blank }, session({ ...blank, removing: true })] })
    expect(text()).toContain(t(title))
    expect(text()).toContain(t("browsersessions.unknown"))
    expect(text()).toContain(t("browsersessions.removing"))
    expect((named(t("browsersessions.open")) as HTMLButtonElement).disabled).toBe(true)
  })

test("a session the phone does not have offers nothing to sign out of", async () => {
  await open({ sessions: [shared, session({ known: false, bytes: 0, sites: [] })] })
  await click(holding("work")!)
  await until(() => text().includes("Skill shop"), "the session")
  expect(text()).not.toContain(t("browsersessions.unknown"))
  await click(
    await until(() => document.querySelector('[data-slot="page-header-extra"] [data-slot="more-menu"]'), "More"),
  )
  const item = await until(() => named(t("browsersessions.clear.label"), "[role=menuitem]"), "sign out")
  expect(item.getAttribute("aria-disabled")).toBe("true")
})

test("a page that could not be read offers to try again", async () => {
  serve({})
  app = await openPage("/browser-sessions", Page)
  await until(() => document.querySelector('[data-slot="load-error"]'), "the error")
})
