import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import type { WalletItem } from "../api/api.gen"
import { click, until, type Mounted } from "../testing/dom"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { heading, holding, named, openPage, restore, serve, setNarrow } = await import("../testing/page")
const { t } = await import("../i18n")
const { default: Wallet } = await import("./wallet")
const { dateFields, editedItem } = await import("./wallet-edit")

const item = (over: Partial<WalletItem> & Pick<WalletItem, "id" | "kind" | "title">): WalletItem => ({
  actionRefs: {},
  actions: [],
  by: { kind: "agent" },
  codeFormat: "none",
  createdAt: 1,
  data: {},
  hasAction: false,
  hasSecret: false,
  status: "active",
  updatedAt: 1,
  ...over,
})

const card = item({
  id: "wal_card",
  kind: "card",
  title: "Greenleaf Market",
  app: "Greenleaf Market",
  number: "4400 1234",
  codeFormat: "code128",
  codeValue: "44001234",
  code: { format: "code128", bars: [1, 2, 1, 3] },
  balance: "100",
  balanceValue: "€1",
  unit: "points",
  key: "card",
  data: { note: "Keep this" },
})
const old = item({ id: "wal_old", kind: "card", title: "Old Shop", app: "Old Shop", status: "archived" })
const ticket = item({ id: "wal_ticket", kind: "ticket", title: "Night train", deadline: 1_796_500_800 })

let app: Mounted | undefined
let sent: ReturnType<typeof serve>

beforeEach(() => {
  let cards = [card, old]
  sent = serve({
    "/wallet/summary": { counts: { card: 1, ticket: 1 }, needs: [ticket], total: 2 },
    "/wallet/items": (_: unknown, url: URL) => ({
      items: { card: cards, ticket: [ticket] }[url.searchParams.get("kind") ?? ""] ?? [],
    }),
    "/wallet/items/wal_card": () => cards.find((c) => c.id === "wal_card"),
    "/wallet/items/wal_ticket": ticket,
    "/wallet/items/wal_card/tx": [],
    "PUT /wallet/items/wal_card": (one: { body: object }) => ({ ...card, ...one.body }),
    "DELETE /wallet/items/wal_card": () => {
      cards = [old]
      return {}
    },
    "PUT /wallet/items/wal_card/status": (one: { body: { status: WalletItem["status"] } }) => {
      cards = [{ ...card, status: one.body.status }, old]
      return {}
    },
    "POST /wallet/items/wal_card/status": (one: { body: { status: WalletItem["status"] } }) => {
      cards = [{ ...card, status: one.body.status }, old]
      return {}
    },
  })
})

afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.replaceChildren()
  restore()
})

const cardButton = () => named("Greenleaf Market", '[data-slot="loyalty-card-stack"] button') ?? holding("Greenleaf")
const back = (label: string) => document.querySelector<HTMLElement>(`header [aria-label="${label}"]`)
async function fromMenu(label: string) {
  const more = await until(
    () => document.querySelector<HTMLElement>('header [data-slot="more-menu"], h2 + [data-slot="more-menu"]'),
    "More",
  )
  await click(more)
  await click(await until(() => named(label, "[role=menuitem]"), label))
}

test("on a narrow screen the list comes first and a card takes its place", async () => {
  setNarrow(true)
  app = await openPage("/wallet", Wallet)
  await click(await until(cardButton, "the card"))
  await until(() => heading() === "Greenleaf Market", "the card in the top line")
  expect(holding("Everything else", "h2")).toBeUndefined()
  const dock = await until(() => document.querySelector('[data-slot="page-dock"]'), "the main button")
  await click(named(t("wallet.cards.showAtTill"), "button", dock)!)
  const till = await until(() => document.querySelector('[role="dialog"]'), "the card at the till")
  expect(till.hasAttribute("data-full")).toBe(true)
  await click(named(t("common.action.done"), "button", till)!)
  await click(back(t("wallet.back.all"))!)
  await until(() => heading() === t("shell.section.wallet"), "the list again")
})

test("a kind opens as a list of its own, and its item leads back to it", async () => {
  setNarrow(true)
  app = await openPage("/wallet", Wallet)
  await click(await until(() => holding(t("wallet.nav.tickets"), "li button"), "the tickets"))
  await until(() => heading() === t("wallet.nav.tickets"), "the tickets")
  await click(await until(() => holding("Night train", "li button"), "the ticket"))
  await until(() => heading() === "Night train", "the ticket")
  await click(back(t("wallet.back.kind", { kind: t("wallet.nav.tickets") }))!)
  await until(() => heading() === t("wallet.nav.tickets"), "the tickets again")
})

for (const narrow of [true, false])
  test(`an item is archived and brought back, ${narrow ? "narrow" : "wide"}`, async () => {
    setNarrow(narrow)
    app = await openPage("/wallet?item=wal_card", Wallet)
    await fromMenu(t("wallet.status.archive"))
    await until(() => document.body.textContent?.includes("Greenleaf Market is in the archive."), "the word")
    expect(sent.at(-1)?.body).toEqual({ status: "archived" })
    await click(named(t("wallet.archive.undo"))!)
    await until(() => sent.length === 2, "back")
    expect(sent.at(-1)?.body).toEqual({ status: "active" })
  })

test("an archived item stands apart from the others", async () => {
  setNarrow(false)
  app = await openPage("/wallet", Wallet)
  const title = await until(() => holding(t("wallet.archive.title"), "h2"), "the archive")
  expect(title.closest("section")?.textContent).toContain("Old Shop")
  expect(document.querySelector('[data-slot="loyalty-card-stack"]')?.textContent ?? "").not.toContain("Old Shop")
})

test("a card is deleted only after a question that says what goes with it", async () => {
  setNarrow(true)
  app = await openPage("/wallet?item=wal_card", Wallet)
  await fromMenu(t("common.action.delete"))
  const question = await until(() => document.querySelector('[role="alertdialog"]'), "the question")
  expect(question.textContent).toContain(t("wallet.delete.card"))
  expect(sent).toEqual([])
  await click(named(t("common.action.delete"), "button", question)!)
  await until(() => sent.length === 1, "deleted")
  expect(sent[0]).toMatchObject({ method: "DELETE", path: "/wallet/items/wal_card" })
  await until(() => heading() === t("shell.section.wallet"), "the list")
})

test("the form of an item keeps what it does not show", async () => {
  setNarrow(true)
  app = await openPage("/wallet?item=wal_card", Wallet)
  await fromMenu(t("common.action.edit"))
  const dialog = await until(() => document.querySelector('[role="dialog"]'), "the form")
  const field = dialog.querySelector<HTMLInputElement>('input[name="balance"]')!
  field.value = "250"
  dialog.querySelector("form")!.requestSubmit()
  await until(() => sent.length === 1, "saved")
  expect(sent[0]?.body).toMatchObject({
    title: "Greenleaf Market",
    number: "4400 1234",
    codeValue: "44001234",
    balance: "250",
    unit: "points",
    data: { note: "Keep this" },
  })
  expect(sent[0]?.body).not.toHaveProperty("balanceValue")
})

test("what an agent wrote while the form was open stays", async () => {
  setNarrow(true)
  app = await openPage("/wallet?item=wal_card", Wallet)
  await fromMenu(t("common.action.edit"))
  const dialog = await until(() => document.querySelector('[role="dialog"]'), "the form")
  serve({
    "/wallet/items/wal_card": { ...card, balance: "180", data: { note: "New" } },
    "PUT /wallet/items/wal_card": (one: { body: object }) => {
      sent.push(one as (typeof sent)[number])
      return card
    },
  })
  dialog.querySelector<HTMLInputElement>('input[name="title"]')!.value = "Greenleaf"
  dialog.querySelector("form")!.requestSubmit()
  await until(() => sent.length === 1, "saved")
  expect(sent[0]?.body).toMatchObject({ title: "Greenleaf", balance: "180", data: { note: "New" } })
})

test("a new number drops the old code, a new day moves the ticket and an empty one takes the day away", () => {
  expect(editedItem(card, { title: "A", number: "9" }).codeValue).toBeUndefined()
  expect(editedItem(card, { title: "A", number: card.number }).codeValue).toBe("44001234")
  const { date, time } = dateFields(ticket.deadline)
  expect(editedItem(ticket, { title: "A", date, time }).deadline).toBe(ticket.deadline)
  expect(editedItem(ticket, { title: "A" }).deadline).toBe(ticket.deadline)
  expect(editedItem(ticket, { title: "A", date: "", time: "" }).deadline).toBeUndefined()
})
