import { afterEach, expect, mock, test } from "bun:test"
import { click, until, type Mounted } from "../testing/dom"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { heading, holding, named, openPage, restore, serve, setNarrow } = await import("../testing/page")
const { t } = await import("../i18n")
const { default: Usage } = await import("./usage")
const { default: Skills } = await import("./skills")

let app: Mounted | undefined

afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.replaceChildren()
  restore()
})

const chat = (subject: string, label?: string) => ({
  kind: "chat",
  subject,
  label,
  model: "large",
  requests: 1,
  input: 1000,
  output: 100,
  cached: 0,
  written: 0,
  cost: 1000,
  saved: 0,
  plan: 0,
  failed: 0,
  seconds: 0,
})

const usage = () =>
  serve({
    "/settings": [],
    "/usage": {
      from: "2026-12-01",
      today: "2026-12-07",
      daily: [],
      dailyBudget: 0,
      tokensToday: 0,
      monthlyBudget: 0,
      monthCost: 0,
      pricesInvalid: false,
      prices: [
        { model: "large", name: "Large", input: 4e6, output: 2e7, cacheRead: 0, cacheWrite5m: 0, cacheWrite1h: 0 },
      ],
      rows: [
        {
          kind: "model",
          subject: "Example",
          model: "large",
          requests: 96,
          input: 1_100_000,
          output: 160_000,
          cached: 0,
          written: 0,
          cost: 11_380_000,
          saved: 0,
          plan: 0,
          failed: 0,
          seconds: 0,
        },
        chat("chat_kept", "Parcels"),
        chat("chat_gone"),
      ],
    },
  })

test("a deleted chat is named as one", async () => {
  setNarrow(false)
  usage()
  app = await openPage("/usage", Usage)
  await until(() => holding("Large", "table"), "the page")
  if (!holding("Parcels", "td")) await click(await until(() => named(t("usage.group.chats"), "button"), "Chats"))
  await until(() => holding("Parcels", "td"), "the chats")
  expect(holding(t("usage.where.deletedChat"), "td")).toBeTruthy()
  expect(document.body.textContent).not.toContain("chat_gone")
})

test("on a narrow screen a model is a row that opens its other numbers", async () => {
  setNarrow(true)
  usage()
  app = await openPage("/usage", Usage)
  const row = await until(() => holding("Large", "button[aria-expanded]"), "the model")
  expect(row.textContent).toContain("$11.38")
  expect(document.querySelector("table")).toBeNull()
  expect(row.getAttribute("aria-expanded")).toBe("false")
  await click(row)
  expect(row.getAttribute("aria-expanded")).toBe("true")
  expect(row.closest("li")?.querySelector("dl")?.textContent).toContain("96")
})

test("in a wide window the models are a table", async () => {
  setNarrow(false)
  usage()
  app = await openPage("/usage", Usage)
  await until(() => [...document.querySelectorAll("table")].find((x) => x.textContent?.includes("Large")), "the table")
  expect(document.querySelector("button[aria-expanded] ~ dl")).toBeNull()
})

const skill = {
  slug: "shop",
  kind: "app",
  app: "com.example.greenleaf",
  commit: "c",
  installed: true,
  treeHash: "abcdef0123456789",
  state: "active",
  updatedAt: 0,
  functions: [{ name: "promos", why: "", status: "approved", needs: [], newNeeds: [], newHosts: [] }],
  meta: { name: "Greenleaf", hosts: [], needs: [] },
}

const dock = () => document.querySelector<HTMLElement>('[data-slot="page-dock"]')

test("on a narrow screen the code is read first, is changed from the menu and runs from below", async () => {
  setNarrow(true)
  serve({
    "/skills": [skill],
    "/skills/shop/files": { treeHash: skill.treeHash, files: [{ path: "index.ts", content: "export {}" }] },
    "/skills-status": {},
    "/runs": [],
  })
  app = await openPage("/skills/shop/index.ts", Skills)
  await until(() => heading() === "index.ts", "the file")
  await click(await until(() => dock() && named(t("skillsp.runTitle"), "button", dock()!), "Run"))
  const box = await until(() => document.querySelector('[role="dialog"]'), "what to run")
  expect(box.textContent).toContain(t("tasks.script.parameters"))
  await click(named(t("common.action.close"), "button", box)!)
  await until(() => !document.querySelector('[role="dialog"]'), "the page")
  await click(document.querySelector('[data-slot="page-header-extra"] [data-slot="more-menu"]')!)
  await click(await until(() => named(t("skillsp.edit"), "[role=menuitem]"), "Edit"))
  await until(() => named(t("common.action.save"), "button", dock()!), "Save")
  await click(named(t("common.action.cancel"), "button", dock()!)!)
  await until(() => named(t("skillsp.runTitle"), "button", dock()!), "Run again")
})
