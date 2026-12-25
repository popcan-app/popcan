import { afterEach, expect, mock, test } from "bun:test"
import { click } from "../../testing/dom"
import { control, field, openPage, says, there, type } from "../../testing/settings-page"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { Account } = await import("./account")
const { Keys } = await import("./keys")
const { Accessibility } = await import("./accessibility")

let page: ReturnType<typeof openPage> | undefined
afterEach(() => {
  page?.close()
  page = undefined
})

const at = (day: number, hour = 9) => new Date(2026, 11, day, hour, 12).getTime() / 1000
const account = {
  "GET /api/v1/session": { hasOwner: true, hasPassword: true, passkeys: 1, signedIn: true, passwordAt: at(2) },
  "GET /api/v1/session/passkeys": [{ id: "p1", name: "Laptop", created: at(1), lastUsed: at(5) }],
  "GET /api/v1/session/recovery-codes": { left: 8, total: 10 },
  "GET /api/v1/sessions": [
    { id: "a", current: true, created: at(5), expires: at(30), userAgent: "Firefox/140.0 Linux" },
    { id: "b", current: false, created: at(4), expires: at(30), userAgent: "Safari/604.1 iPhone" },
  ],
  "GET /api/v1/tokens": [],
}

test("the account says how one signs in and asks before it signs others out", async () => {
  page = openPage(Account, account)
  await says("used today, 09:12")
  await says("8 of 10 left")
  await says("Safari on iPhone")
  await click(await there("Sign out all others"))
  await says("They have to sign in again")
  await click(await there("Sign them out"))
  expect(page.asked.map((a) => a.method)).toEqual(["DELETE"])
})

test("a passkey gets a new name", async () => {
  page = openPage(Account, account, { narrow: true })
  await click(await there("Rename Laptop"))
  await type(await field("Name"), "Desk")
  await click(await there("Save"))
  expect(page.asked).toEqual([{ method: "PATCH", path: "/api/v1/session/passkeys/p1", body: { name: "Desk" } }])
})

test("new recovery codes stay until they are saved", async () => {
  page = openPage(Account, {
    ...account,
    "POST /api/v1/session/recovery-codes": { codes: ["aaaa-bbbb"], left: 10, total: 10 },
  })
  await says("8 of 10 left")
  await click(await there("Make new ones"))
  await says("The 8 you have left stop working at once.")
  await click(await there("Make new codes"))
  await says("aaaa-bbbb")
  expect(control("Done")).toHaveProperty("disabled", true)
  await click(document.querySelector("[role=dialog] [role=checkbox]")!)
  await click(await there("Done"))
  expect(document.body.textContent).not.toContain("aaaa-bbbb")
})

test("without a password the only passkey stays", async () => {
  page = openPage(Account, {
    ...account,
    "GET /api/v1/session": { hasOwner: true, hasPassword: false, passkeys: 1, signedIn: true },
  })
  await says("It is your only way in")
  expect(control("Remove Laptop")).toHaveProperty("disabled", true)
  expect(control("Set a password")).toBeDefined()
})

const key = {
  id: "k1",
  name: "Claude",
  created: at(1),
  expires: at(21),
  lastUsed: at(5),
  mode: "lite",
  scopes: ["mcp.use", "agent.chat"],
  chatRights: "token",
  autonomous: false,
  cards: false,
}

test("a key shows what it may do and is taken back after a question", async () => {
  page = openPage(Keys, { "GET /api/v1/tokens": [key] })
  await says("Chat or agent app, everyday tools. Ends")
  await click(document.querySelector("button[data-slot=link-row]")!)
  await says("Give tasks to your agent")
  await click(await there("Works on its own"))
  await click(await there("Take this key back"))
  await says("It stops working at once")
  await click(await there("Take it back"))
  expect(page.asked).toEqual([
    { method: "PUT", path: "/api/v1/tokens/k1/autonomous", body: { autonomous: true } },
    { method: "DELETE", path: "/api/v1/tokens/k1", body: undefined },
  ])
})

test("the first choice of Accessibility mode sends what the server takes", async () => {
  page = openPage(Accessibility, {}, { settings: { "a11y.mode": "off", "a11y.reading": "off" } })
  await says("Pictures show them to agents too")
  await click(await there("Accessibility mode"))
  expect(page.asked).toEqual([{ method: "PUT", path: "/api/v1/settings/a11y.mode", body: { value: "on" } }])
})
