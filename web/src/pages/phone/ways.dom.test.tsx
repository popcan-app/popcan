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
const left = { machine: "m_attic", state: "stopped" as const, known: true, same: true, copies: 0 }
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
