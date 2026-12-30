import { afterEach, expect, test } from "bun:test"
import { click, until } from "../../testing/dom"
import { control, field, openPage, says, there, type } from "../../testing/settings-page"
import { Activity } from "./activity"
import { Advanced } from "./advanced"
import { GitAccess } from "./git"
import { Integrations } from "./integrations"
import { PopcanLink } from "./popcan"

let page: ReturnType<typeof openPage> | undefined
afterEach(() => {
  page?.close()
  page = undefined
})

const at = (day: number, hour = 9) => new Date(2026, 11, day, hour, 12).getTime() / 1000
const link = { bundleVersion: 1, enabled: true, identity: false, pinned: true, receives: ["news-request"] }
const words = "amber basket canal drift ember forest garden harbour island jacket kettle ladder"
const hook = {
  id: "w1",
  name: "Home automation",
  host: "home.example.net",
  enabled: true,
  events: ["task.failed"],
  failures: 0,
  pending: 0,
  lastOk: at(4),
}
const git = {
  branch: "main",
  enabled: true,
  listening: true,
  path: "/skills",
  port: 2222,
  user: "popcan",
  fingerprint: "SHA256:sample",
  keys: [
    { id: "g1", name: "Laptop", fingerprint: "SHA256:laptop", type: "ssh-ed25519", createdAt: 1, lastUsedAt: at(2) },
  ],
}

for (const narrow of [false, true])
  test(`Advanced leads to every connection and forgets only after a question (${narrow ? "phone" : "desk"})`, async () => {
    page = openPage(
      Advanced,
      {
        "GET /api/v1/link": link,
        "GET /api/v1/webhooks": [hook],
        "GET /api/v1/git-access": git,
        "GET /api/v1/system/about": { version: "1.12.0", migration: 214, os: "linux", arch: "amd64", go: "go1.27" },
      },
      { narrow, settings: { "network.mitm": "false" } },
    )
    await says("Popcan 1.12.0")
    for (const to of ["popcan", "webhooks", "git", "activity"])
      expect(document.querySelector(`a[href="/settings/advanced/${to}"]`)).not.toBeNull()
    for (const to of ["/internet", "/phone/new-apps", "/support", "/settings/system/storage"])
      expect(document.querySelector(`a[href="${to}"]`)).not.toBeNull()
    await click(await there("Forget all"))
    await says("Their chats, files and notes are deleted.")
    expect(page.asked).toEqual([])
  })

test("apps on the server are off, and what they mean is said before they go on", async () => {
  page = openPage(Advanced, {
    "GET /api/v1/link": link,
    "GET /api/v1/webhooks": [],
    "GET /api/v1/git-access": git,
    "GET /api/v1/system/about": { version: "1.12.0", migration: 214, os: "linux", arch: "amd64", go: "go1.27" },
  })
  const flip = await until(() => {
    const found = control("Apps on the server")
    return found?.hasAttribute("disabled") ? undefined : found
  }, "the switch")
  expect(flip.getAttribute("aria-checked")).toBe("false")
  await click(flip)
  await says("These are programs of other people.")
  expect(page.asked).toEqual([])
  await click(await there("I understand, turn it on"))
  expect(page.asked).toEqual([{ method: "PUT", path: "/api/v1/settings/serverapps.enabled", body: { value: "true" } }])
})

test("popcan.app that is off as a whole says so and has nothing to turn on", async () => {
  page = openPage(PopcanLink, {
    "GET /api/v1/link": { ...link, enabled: false, receives: [] },
    "GET /api/v1/stats": { on: false, off: "link", erasing: false, firstAt: 1 },
  })
  await says("POPCAN_APP_LINK")
  const flip = await there("Send statistics")
  expect(flip.hasAttribute("disabled")).toBe(true)
  await click([...document.querySelectorAll("button")].find((b) => b.textContent?.startsWith("What popcan.app"))!)
  await says("Turning it off")
})

test("an ID is made, its words are saved and checked", async () => {
  page = openPage(PopcanLink, {
    "GET /api/v1/link": link,
    "POST /api/v1/link/id/create": { phrase: words, id: "x", shortId: "x" },
  })
  await says("No ID yet")
  await click(await there("Make an ID"))
  await click(await there("Make it"))
  await says("Your 12 words")
  expect(control("Next")).toHaveProperty("disabled", true)
  await click(document.querySelector("[role=dialog] [role=checkbox]")!)
  await click(await there("Next"))
  await says("Check your words")
  await click(await there("Done"))
  await says("Those words do not match.")
})

test("another ID comes back only with 12 words", async () => {
  page = openPage(PopcanLink, { "GET /api/v1/link": link })
  await says("No ID yet")
  await click(await there("Bring back"))
  await type(await field("12 words"), "one two three")
  await says("3 of 12 words")
  expect(control("Bring back")).toHaveProperty("disabled", true)
  await type(await field("12 words"), words)
  expect(control("Bring back")).toHaveProperty("disabled", false)
})

test("a webhook is added and its key is shown once", async () => {
  page = openPage(Integrations, { "GET /api/v1/webhooks": [hook], "POST /api/v1/webhooks": { key: "sign-me" } })
  await says("Works")
  await click(document.querySelector("button[data-slot=link-row]")!)
  await says("Empty keeps the one on home.example.net")
  await click(await there("Delete"))
  await says("Notes still waiting for it are dropped.")
  expect(page.asked).toEqual([])
})

test("a computer loses its access after a question", async () => {
  page = openPage(GitAccess, { "GET /api/v1/git-access": git }, { settings: { "git.port": "2222" }, narrow: true })
  await says("Last used")
  await click(await there("Remove Laptop"))
  await says("Git on that computer stops working here.")
  await click(await there("Remove"))
  expect(page.asked).toEqual([{ method: "DELETE", path: "/api/v1/git-access/keys/g1", body: undefined }])
})

test("the activity log says who did what and what was refused", async () => {
  page = openPage(Activity, {
    "GET /api/v1/tokens": [],
    "GET /api/v1/audit": {
      keepDays: 365,
      total: 2,
      entries: [
        { id: 2, actor: "owner", action: "settings-put", at: at(5), status: 204 },
        { id: 1, actor: "task", action: "stash-get", at: at(4), status: 403 },
      ],
    },
  })
  await says("Refused")
  await says("Yesterday")
  expect(document.body.textContent).toContain("You")
  expect(control("Show more")).toBeUndefined()
})
