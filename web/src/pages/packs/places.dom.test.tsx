import { afterEach, expect, mock, test } from "bun:test"
import { packsAdd, serverAppsRemove } from "../../api/api.gen"
import { click, mount, until, type Mounted } from "../../testing/dom"
import { named, openPage, restore, serve } from "../../testing/page"
import { header, row, share } from "../../testing/packs"
import { detail, moreShelf, offered, shelf } from "../../testing/server-apps"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { default: Apps } = await import("../apps")
const { OriginLine, PausedNotice, ShareSkill } = await import("./links")
const { MadeByOthers } = await import("./made")
const { PackUpdates } = await import("./shelf")

let page: Mounted | undefined

afterEach(async () => {
  page?.unmount()
  page = undefined
  serve({ "DELETE /server-apps/none": {} })
  await serverAppsRemove({ app: "none" })
  restore()
})

const settings = [{ key: "serverapps.enabled", value: "true", kind: "string", group: "x", isSet: true }]
const has = (text: string) => document.body.textContent?.includes(text) ?? false
const says = (text: string) => until(() => has(text), text)
const names = (label: string) =>
  [...document.querySelectorAll(`ul[aria-label="${label}"] h3`)].map((h) => h.textContent)
const server = { disk: 0, download: {}, madeBy: [], processors: ["amd64"], purpose: "photos" }
const own = row({
  header: header({ app: undefined, id: "cellar", name: "Cellar", server }),
  mark: "source",
  source: "s1",
  sourceName: "Ada",
})

test("the shop shows packs for the phone and apps of the owner's places, never as checked", async () => {
  serve({
    "/settings": settings,
    "/server-apps": [],
    "/server-shelf": shelf({ apps: [offered(), offered({ app: "cellar", title: "Cellar", checked: false })] }),
    "/server-shelf/more": moreShelf(),
    "/packs": [row(), own, row({ header: header({ id: "album", name: "Album", server }), mark: "checked" })],
  })
  page = await openPage("/apps/server", Apps)
  await says("From your own sources")
  expect(names("Checked by Popcan")).toEqual(["Album"])
  expect(names("For your phone")).toEqual(["Pizza"])
  expect(names("From your own sources")).toEqual(["Cellar"])
  expect(named("Cellar", "h3 a")?.getAttribute("href")).toBe("/apps/packs/s1/cellar")
})

for (const [misfit, words, link, href] of [
  ["changes", "Your change of the setup does not fit any more", "Edit the setup", "/apps/server/app/notes/file"],
  ["answers", "The new version has a question", "Edit the setup", "/apps/server/app/notes/file"],
  ["file", "You and the authors changed the same file", "Open the pack", "/apps/packs/s1/notes"],
] as const)
  test(`an update of a server app that does not fit the own changes says so: ${misfit}`, async () => {
    serve({
      "/settings": settings,
      "/server-apps/notes": detail({ id: "notes" }),
      "/server-apps/notes/versions": { alone: false, include: [], misfit, versions: [] },
      "/packs": [{ ...own, header: { ...own.header, id: "notes" }, state: "added" }],
    })
    page = await openPage("/apps/server/app/notes/versions", Apps)
    await says(words)
    await until(() => named(link, "a")?.getAttribute("href") === href, href)
  })

test("the page of an app shows what others made for it, and nothing without that", async () => {
  serve({ "/packs": [row()] })
  page = mount(<MadeByOthers app="app.pizza" />)
  await says("Made by others")
  expect(named("Pizza", "h3 a")?.getAttribute("href")).toBe("/apps/packs/community/pizza")
  page.unmount()
  serve({ "/packs": [] })
  page = mount(<MadeByOthers app="app.other" />)
  expect(has("Made by others")).toBe(false)
})

test("a paused skill says why and leads to its pack", async () => {
  serve({ "/packs": [row({ state: "stopped" })] })
  page = mount(<PausedNotice slug="pizza" why="it stole" />)
  await says("The source of this skill took it back: it stole")
  await until(() => named("See the pack", "a"), "the way to the pack")
})

test("a review says whose work it is", async () => {
  serve({ "/packs": [row({ state: "added" })] })
  page = mount(<OriginLine origin={{ authors: [{ name: "Ada" }], pack: "pizza", sourceName: "Friends", version: 3 }} />)
  await says("From Friends, by Ada, version 3")
  await until(() => named("See the pack", "a"), "the way to the pack")
})

test("an own skill is shared, one of a pack leads to its page", async () => {
  history.replaceState(null, "", "/skills/mine")
  const sent = serve({ "/packs": [], "POST /packs/share": share() })
  page = mount(<ShareSkill slug="mine" />)
  await click(await until(() => named("Share"), "share"))
  await until(() => location.pathname === "/apps/packs/share/sh1", "the page of the share")
  expect(sent[0]?.body).toEqual({ slug: "mine" })
})

test("versions that wait stand under the updates", () => {
  serve({})
  page = mount(<PackUpdates rows={[row({ state: "added", waiting: 3 }), row()]} />)
  return until(
    () => has("Pizza: version 3") && named("Pizza: version 3From Popcan community. You decide when it comes.", "a"),
    "the version",
  )
})

test("a refusal of the server is said in words of the panel", async () => {
  const { refusal } = await import("./model")
  for (const [code, words] of [
    ["changed", "Something changed since you looked."],
    ["own-skill", "There is something of yours for this app"],
    ["busy", "Popcan still works on it."],
    ["not-built", "This version of Popcan cannot do this yet."],
    ["behind", "Your copy is older than the source."],
    ["settings", "Fill in what is needed first."],
  ] as const) {
    serve({ "POST /packs/a/b/add": () => new Response(JSON.stringify({ code }), { status: 409 }) })
    const error = await packsAdd({ source: "a", pack: "b" }, { digest: "", cardHash: code }).catch((e: unknown) => e)
    expect(refusal(error)).toStartWith(words)
  }
})
