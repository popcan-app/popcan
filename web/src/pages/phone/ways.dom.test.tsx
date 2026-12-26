import { afterEach, expect, mock, test } from "bun:test"
import { click, mount, until, type Mounted } from "../../testing/dom"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { named, restore, serve } = await import("../../testing/page")
const { t } = await import("../../i18n")
const { OtherPhones } = await import("./others")
const { PhoneWayBack } = await import("./move")

let app: Mounted | undefined

afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.replaceChildren()
  restore()
})

const NOW = new Date(2026, 11, 26, 12, 0).getTime()
const left = { machine: "m_attic", state: "stopped" as const, known: true, same: true, half: false, copies: 0 }
const others = (more: object) =>
  mount(<OtherPhones others={[{ ...left, ...more }]} nameOf={() => "Attic"} reload={() => undefined} />)
const says = (text: string) => until(() => document.body.textContent?.includes(text), text)

test("an old side with copies says that it stays, and deleting it says that they go too", async () => {
  serve({})
  app = others({ copies: 2 })
  await says(t("machines.phone.other.leftCopies", { count: 2 }))
  await click(named(t("machines.phone.other.ask", { name: "Attic" }))!)
  await says(t("machines.phone.other.askCopies", { count: 2 }))
})

test("copies that cannot be counted are not said to be none", async () => {
  serve({})
  app = others({ copies: -1 })
  await says(t("machines.phone.other.leftUnknown"))
  await click(named(t("machines.phone.other.ask", { name: "Attic" }))!)
  await says(t("machines.phone.other.askCopiesUnknown"))
})

test("a state of this phone that no move left can be used instead, after a question", async () => {
  const sent = serve({ "POST /device/move/m_attic/take": {} })
  app = others({ known: false })
  await says(t("machines.phone.other.same"))
  await click(named(t("machines.phone.other.useAsk", { name: "Attic" }))!)
  await says(t("machines.phone.other.useText"))
  expect(sent).toEqual([])
  await click(named(t("machines.phone.other.use"), '[role="alertdialog"] button')!)
  await until(() => sent.length === 1, "the order")
})

test("a phone of somebody else or a known one is only deleted", async () => {
  serve({})
  for (const more of [{ known: false, same: false }, {}]) {
    app?.unmount()
    app = others(more)
    await says(t(`machines.phone.other.${more.same === false ? "unknown" : "left"}`))
    expect(named(t("machines.phone.other.useAsk", { name: "Attic" }))).toBeUndefined()
  }
})

test("half a copy is never offered as the owner's phone", async () => {
  serve({})
  app = others({ known: false, same: true, half: true })
  await says(t("machines.phone.other.unfinished"))
  expect(document.body.textContent).not.toContain(t("machines.phone.other.same"))
  expect(named(t("machines.phone.other.useAsk", { name: "Attic" }))).toBeUndefined()
  await click(named(t("machines.phone.other.askDelete", { name: "Attic" }))!)
  await says(t("machines.phone.other.askUnfinished"))
})

test("an old side without copies goes by itself", async () => {
  serve({})
  app = others({})
  await says(t("machines.phone.other.left"))
  await click(named(t("machines.phone.other.ask", { name: "Attic" }))!)
  await says(t("machines.phone.other.askLeft"))
  expect(document.body.textContent).not.toContain(t("machines.phone.other.askCopies", { count: 0 }))
})

test("a way back whose week is over names no date", async () => {
  serve({})
  const back = { machine: "m_attic", since: NOW / 1000 - 9 * 24 * 3600, until: 0, loses: false }
  app = mount(<PhoneWayBack back={back} name="Attic" now={NOW} reload={() => undefined} />)
  await says(t("machines.phone.back.hintOpen"))
  expect(document.body.textContent).not.toContain("1970")
})
