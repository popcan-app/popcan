import { afterEach, expect, test } from "bun:test"
import type { StatsStatus } from "../../api/api.gen"
import { click, press, settle, until } from "../../testing/dom"
import { control, openPage, Refusal, says, there } from "../../testing/settings-page"
import { PopcanLink } from "./popcan"
import { Sent } from "./sent"
import { EXAMPLE } from "./sent-model"

let page: ReturnType<typeof openPage> | undefined
afterEach(() => {
  page?.close()
  page = undefined
})

const now = new Date(2026, 11, 5, 15, 0).getTime() / 1000
const words = "amber basket canal drift ember forest garden harbour island jacket kettle ladder"
const link = {
  bundleVersion: 1,
  enabled: true,
  identity: true,
  id: "pop1sample",
  shortId: "pop1…mple",
  pinned: true,
  receives: ["news-request", "id-request", "statistics"],
  wordsKept: false,
}

function server(first: Partial<StatsStatus> = {}, more: Record<string, unknown> = {}) {
  let stats: StatsStatus = { on: true, erasing: false, firstAt: now - 90_000, ...first }
  return {
    "GET /api/v1/link": link,
    "GET /api/v1/stats": () => stats,
    "PUT /api/v1/stats": (body: { on: boolean }) =>
      (stats = { ...stats, on: body.on, off: body.on ? undefined : "owner" }),
    "POST /api/v1/stats/erase": () => (stats = { ...stats, erasing: true }),
    ...more,
  }
}

const flip = () => until(() => control("Send statistics"), "the switch")

for (const narrow of [false, true])
  test(`statistics are turned off with one press and say what that means (${narrow ? "phone" : "desk"})`, async () => {
    page = openPage(PopcanLink, server({ sentAt: now - 3600 }), { narrow })
    const before = await flip()
    expect(before.getAttribute("aria-checked")).toBe("true")
    await says("use brings no new achievements")
    await says("Last sent")
    before.focus()
    await click(before)
    await until(() => control("Send statistics")?.getAttribute("aria-checked") === "false", "off")
    await says("Popcan counts and sends nothing")
    expect(page.asked).toEqual([{ method: "PUT", path: "/api/v1/stats", body: { on: false } }])
  })

test("a new server says until when it is silent", async () => {
  page = openPage(PopcanLink, server({ firstAt: now + 3600 }))
  await says("Nothing is sent before today, 16:00.")
})

for (const [off, text] of [
  ["server", "POPCAN_APP_LINK=no-statistics"],
  ["link", "so no statistics are sent"],
] as const)
  test(`the switch cannot be moved when the ${off} turned it off, and the page says why`, async () => {
    page = openPage(PopcanLink, server({ on: false, off }))
    const found = await flip()
    expect(found.hasAttribute("disabled")).toBe(true)
    await says(text)
    expect(control("Delete what was sent")?.hasAttribute("disabled")).toBe(off === "link")
  })

test("a file that cannot be read has no switch", async () => {
  page = openPage(PopcanLink, server({}, { "GET /api/v1/stats": new Refusal(503) }))
  await says("Popcan cannot read its statistics")
  expect(document.querySelector("[role=switch]")).toBeNull()
})

test("what was sent is deleted only after a question", async () => {
  page = openPage(PopcanLink, server({ sentAt: now - 3600 }))
  await click(await there("Delete what was sent"))
  await says("This cannot be undone.")
  await says("Statistics stay on.")
  await press("Escape")
  await settle()
  expect(page.asked).toEqual([])
  await click(await there("Delete what was sent"))
  await says("This cannot be undone.")
  await click(await until(() => control("Delete", document.querySelector("[role=alertdialog]")!), "yes"))
  await says("popcan.app has not taken the request yet.")
  expect(page.asked).toEqual([{ method: "POST", path: "/api/v1/stats/erase", body: undefined }])
})

test("the 12 words are shown again until the owner says that they are kept", async () => {
  let kept = false
  page = openPage(
    PopcanLink,
    server(
      {},
      {
        "GET /api/v1/link": () => ({ ...link, wordsKept: kept }),
        "POST /api/v1/link/id/words": { id: "pop1sample", shortId: "x", phrase: words },
        "POST /api/v1/link/id/kept": () => void (kept = true),
      },
    ),
  )
  await says("You have not said yet that you kept them")
  await click(await there("Show the 12 words"))
  await says("harbour")
  await click(await there("Later"))
  await until(() => !document.body.textContent?.includes("harbour"), "closed")
  expect(kept).toBe(false)
  await click(await there("Show the 12 words"))
  await click(await there("I kept them"))
  await says("With them you get this ID back")
  expect(document.body.textContent).not.toContain("harbour")
})

test("before the first batch the page has an example that says it is one", async () => {
  page = openPage(Sent, server({}, { "GET /api/v1/stats/sent": { items: [] } }))
  await says("Nothing was sent yet")
  await says("The numbers are made up.")
  await says("What is never sent")
  expect(document.querySelector("pre")?.textContent).toBe(EXAMPLE)
})

test("batches stand in words and letter for letter, the newest open", async () => {
  const odd = '{"v":2, "instance":"in_a","seq":2,"server":{"version":"1","arch":"arm64","kind":"pc"},"days":[]}'
  page = openPage(
    Sent,
    server(
      {},
      {
        "GET /api/v1/stats/sent": {
          items: [
            { seq: 2, sentAt: now, body: odd },
            { seq: 1, sentAt: now - 86_400, body: "no batch" },
          ],
        },
      },
    ),
  )
  await says("Popcan 1 on arm64")
  expect(document.querySelector("pre")?.textContent).toBe(odd)
  expect(document.body.textContent).not.toContain("The numbers are made up.")
  const [, older] = document.querySelectorAll<HTMLElement>("button[aria-expanded]")
  older!.focus()
  await press("Enter")
  await says("Popcan has no words for this batch.")
  expect([...document.querySelectorAll("pre")].map((p) => p.textContent)).toEqual([odd, "no batch"])
})
