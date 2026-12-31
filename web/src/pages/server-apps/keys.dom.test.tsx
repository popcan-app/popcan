import { afterEach, expect, mock, test } from "bun:test"
import type { DeviceKey } from "../../api/api.gen"
import { button, click, type, until, type Mounted } from "../../testing/dom"
import { named, openPage, restore, serve } from "../../testing/page"
import { detail, signIn } from "../../testing/server-apps"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { default: Apps } = await import("../apps")

let page: Mounted | undefined
afterEach(() => {
  page?.unmount()
  page = undefined
  restore()
})

const says = (text: string) => until(() => document.body.textContent?.includes(text), text)
const has = (text: string) => document.body.textContent?.includes(text) ?? false
const PHONE: DeviceKey = { id: "key_1", name: "Tablet", person: "Mara", created: 1, used: 0 }

async function shown(more: Parameters<typeof detail>[0] = {}, keys: DeviceKey[] = [PHONE]) {
  const data = { keys, address: "https://notes.apps.example.org", header: "X-Popcan-Key", phones: "Look in Advanced." }
  const sent = serve({
    "/settings": [{ key: "serverapps.enabled", value: "true", kind: "string", group: "x", isSet: true }],
    "/server-apps/notes": detail(more),
    "/server-apps/notes/signin": signIn({ always: true, login: "ann" }),
    "/server-apps/notes/keys": data,
    "POST /server-apps/notes/keys": { key: { ...PHONE, id: "key_2", name: "Phone", person: "" }, value: "pck_x" },
    "DELETE /server-apps/notes/keys/key_1": {},
  })
  page = await openPage("/apps/server/app/notes", Apps)
  await says("Look after it")
  return sent
}

test("a key is made for one device and shown once with what to enter", async () => {
  await shown()
  await says("Tablet, for Mara")
  await click(await button("Connect a device"))
  await says("Look in Advanced.")
  await type("[name=device-name]", " Phone ")
  await click(await button("Make a key"))
  await says("Enter this on “Phone”")
  for (const text of ["X-Popcan-Key", "https://notes.apps.example.org"]) expect(has(text)).toBe(true)
  await click(await button("Done"))
  await until(() => !has("Enter this on"), "the key is gone")
})

test("ending a key asks first", async () => {
  const sent = await shown()
  await click(await until(() => named("End the key for Tablet"), "end"))
  await says("End the key for “Tablet”?")
  expect(JSON.stringify(sent)).not.toContain("DELETE")
  const dialog = document.querySelector("[role=alertdialog]")!
  await click([...dialog.querySelectorAll("button")].find((b) => b.textContent === "End")!)
  await until(() => JSON.stringify(sent).includes("DELETE"), "it ends")
})

test("an app that everybody reaches needs no keys", async () => {
  const web = detail().web
  expect(web).toBeDefined()
  await shown({ web: { ...web!, signIn: "app", outside: true } })
  expect(has("Devices with a key")).toBe(false)
})
