import { afterEach, expect, mock, test } from "bun:test"
import type { ServerAppSimilar } from "../../api/api.gen"
import { button, type Mounted, until } from "../../testing/dom"
import { openPage, restore, serve } from "../../testing/page"
import { check, offered, serverApp, shelf } from "../../testing/server-apps"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { default: Apps } = await import("../apps")

let page: Mounted | undefined
afterEach(() => {
  page?.unmount()
  page = undefined
  restore()
})

const has = (text: string) => document.body.textContent.includes(text)
const link = (title: string) =>
  [...document.querySelectorAll("a")].find((a) => a.querySelector("bdi")?.textContent === title)

const papers: ServerAppSimilar = {
  pack: "papers",
  title: "Papers",
  text: "Album is for photos; Papers is for letters.",
  here: false,
  checked: true,
}

async function open(similar: ServerAppSimilar[], more: Parameters<typeof offered>[0] = {}) {
  const offer = offered({ similar, ...more })
  serve({
    "/settings": [{ key: "serverapps.enabled", value: "true", kind: "string", group: "x", isSet: true }],
    "/server-apps": [serverApp()],
    "/server-shelf": shelf({ apps: [offer], featured: "" }),
    "/server-shelf/album": offer,
    "POST /server-apps/check": check({ app: "album" }),
  })
  page = await openPage("/apps/server/shop/album", Apps)
  await until(() => has("Keeps your photos"), "the app")
}

test("similar apps lead to their page, with the line of the pack and who checked them", async () => {
  await open([papers, { pack: "stranger", title: "Stranger", here: false, checked: false }])
  await button("Install")
  expect(has("Similar apps")).toBe(true)
  expect(link("Papers")?.getAttribute("href")).toBe("/apps/server/shop/papers")
  expect(link("Papers")?.textContent).toEndWith("PapersAlbum is for photos; Papers is for letters.")
  expect(link("Stranger")?.textContent).toEndWith("StrangerNot checked by Popcan")
  expect(has("You already have")).toBe(false)
})

test("one that is installed is said before the installation and stops nothing", async () => {
  await open([{ ...papers, here: true }])
  expect((await button("Install")).hasAttribute("disabled")).toBe(false)
  expect(has("You already have Papers, which does much the same.")).toBe(true)
  expect(link("Papers")?.getAttribute("href")).toBe("/apps/server/app/papers")
  expect(link("Papers")?.textContent).toContain("You have it")
})

test("several installed ones are one line, also for a pack with more than its app", async () => {
  const here = [
    { ...papers, here: true },
    { pack: "letters", title: "Letters", here: true, checked: true },
  ]
  await open(here, { source: "community" })
  expect(has("You already have Papers and Letters, which do much the same.")).toBe(true)
  expect(has("Similar apps")).toBe(true)
})

test("an app without similar ones says nothing of them", async () => {
  await open([])
  expect(has("Similar apps")).toBe(false)
  expect(has("You already have")).toBe(false)
})
