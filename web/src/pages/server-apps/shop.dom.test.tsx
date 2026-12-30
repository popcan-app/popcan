import { afterEach, expect, mock, test } from "bun:test"
import { serverAppsRemove } from "../../api/api.gen"
import { button, byText, click, type Mounted, press, type, until } from "../../testing/dom"
import { named, openPage, restore, serve, setNarrow } from "../../testing/page"
import {
  check,
  COMPOSE,
  detail,
  job,
  moreOffered,
  moreShelf,
  offered,
  plan,
  serverApp,
  shelf,
} from "../../testing/server-apps"
import { cloud, home, offerOf } from "../../testing/storage"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { default: Apps } = await import("../apps")

let page: Mounted | undefined
afterEach(async () => {
  page?.unmount()
  page = undefined
  serve({ "DELETE /server-apps/none": {} })
  await serverAppsRemove({ app: "none" })
  restore()
})

type Answers = Parameters<typeof serve>[0]
const GB = 2 ** 30
const settings = [{ key: "serverapps.enabled", value: "true", kind: "string", group: "x", isSet: true }]
const picture = { path: "/api/v1/server-shelf/album/pictures/1", width: 1600, height: 1000 }
const wishes = [{ code: "shared-folder", service: "web", subject: "Gallery", write: true }]
const says = (text: string) => until(() => document.body.textContent?.includes(text), text)
const has = (text: string) => document.body.textContent?.includes(text) ?? false
const at = (path: string) => until(() => location.pathname + location.search === path, path)
const ready = (name: string) => until(() => byText("button:not(:disabled):not([aria-busy=true])", name), name)
const inDialog = (name: string) => until(() => byText('[role$="dialog"] button', name), name)
const list = (name: string) => until(() => document.querySelector<HTMLElement>(`ul[aria-label="${name}"]`), name)
const titles = (of: ParentNode) => [...of.querySelectorAll("h3")].map((h) => h.textContent)
const shots = () => [...document.querySelectorAll<HTMLImageElement>('[data-slot="screenshot"] img')]

const APPS = [
  offered({ pictures: [picture] }),
  offered({ app: "songs", title: "Songs", category: "music", text: "Plays your music.", words: [], replaces: [] }),
  offered({ app: "films", title: "Reel", text: "Shows films.", missing: ["memory"], memory: 8 * GB }),
]

async function shop(answers: Answers = {}, path = "/apps/server") {
  const sent = serve({
    "/settings": settings,
    "/server-apps": [],
    "/server-shelf": shelf({ apps: APPS }),
    "/server-shelf/more": moreShelf(),
    "/server-shelf/album": offered(),
    "/server-shelf/more/radio": moreOffered(),
    "POST /server-apps/check": check({ app: "album", title: "Album" }),
    "PUT /server-apps/album/draft": check({ app: "album", title: "Album" }),
    "POST /server-apps/album/apply": { asks: false, job: job({ app: "album" }) },
    ...answers,
  })
  page = await openPage(path, Apps)
  return sent
}

for (const narrow of [false, true])
  test(`the shop shows one app first, then the checked, the others and what does not fit, narrow: ${narrow}`, async () => {
    setNarrow(narrow)
    await shop()
    const first = await until(() => document.querySelector('section[aria-label="Popcan\'s pick: Album"]'), "the first")
    expect(first.querySelector("img")?.getAttribute("src")).toBe(picture.path)
    expect(titles(await list("Checked by Popcan"))).toEqual(["Album", "Songs"])
    expect(titles(await list("More apps, Not checked by Popcan"))).toEqual(["Radio"])
    const bad = await list("Not for this server")
    expect(titles(bad)).toEqual(["Reel"])
    expect(bad.textContent).toContain("Needs 8.0 GB of memory, 2.0 GB is free")
    expect(bad.querySelector("button")).toBeNull()
    expect(document.querySelector('a[href="https://list.example"]')?.textContent).toContain("Example list, Apache-2.0")
    for (const img of document.querySelectorAll("img")) expect(img.getAttribute("alt")).toBe("")
  })

test("every control of the shop has a name, and an app is reached by the keyboard", async () => {
  await shop()
  await list("Checked by Popcan")
  for (const e of document.querySelectorAll<HTMLElement>("main button, button, a, input"))
    expect((e.getAttribute("aria-label") ?? e.textContent ?? "").trim()).not.toBe("")
  expect(named("Install Album", "button")).toBeUndefined()
  expect(named("Set up Album", "a")?.getAttribute("href")).toBe("/apps/server/shop/album")
  await until(() => named("Install Album", "button"), "the button without an agent")
  named("Songs", "h3 a")?.focus()
  await press("Enter")
  await at("/apps/server/shop/songs")
})

test("an app is found by what it does, and its search stays in the address", async () => {
  await shop()
  await list("Checked by Popcan")
  await type('input[type="search"]', "music")
  await says("1 app for “music”")
  await at("/apps/server?q=music")
  expect(titles(document)).toEqual(["Songs"])
  expect(has("Popcan's pick")).toBe(false)
  await type('input[type="search"]', "songs")
  await says("2 apps for “songs”")
  expect(titles(document)).toEqual(["Songs", "Radio"])
})

test("a kind of apps is chosen", async () => {
  await shop()
  await list("Checked by Popcan")
  await click(await until(() => named("Music and audiobooks", "button, [role=radio]"), "the kind"))
  await at("/apps/server?kind=listen")
  await until(() => titles(document).join() === "Songs,Radio", "the music")
})

test("nothing found leads to an agent or back to all apps", async () => {
  await shop({}, "/apps/server?q=submarine")
  await says("No app for “submarine”")
  await click(await button("Show all apps"))
  await at("/apps/server")
  await list("Checked by Popcan")
  await type('input[type="search"]', "submarine")
  await click(await button("Ask an agent"))
  await until(() => location.pathname !== "/apps/server", "the task")
  expect(decodeURIComponent(location.href.replaceAll("+", " "))).toContain("prepare it for me to look at: submarine")
})

test("without the public list the checked apps stay", async () => {
  await shop({ "/server-shelf/more": undefined })
  expect(titles(await list("Checked by Popcan"))).toEqual(["Album", "Songs"])
})

test("an app without anything to ask is installed from the list, and shows how far it is", async () => {
  let here = false
  const going = serverApp({ id: "album", title: "Album", state: "installing", job: job({ bytes: 1, total: 4 }) })
  const sent = await shop({
    "/server-shelf": shelf({ apps: APPS, featured: "" }),
    "/server-apps": () => (here ? [going] : []),
    "POST /server-apps/album/apply": () => {
      here = true
      return { asks: false, job: job({ app: "album" }) }
    },
  })
  await click(await until(() => named("Install Album", "button"), "the button"))
  const line = await until(() => document.querySelector('[role="progressbar"]'), "the line")
  expect(line.getAttribute("aria-label")).toBe("Installing Album")
  expect(line.getAttribute("aria-valuenow")).toBe("25")
  expect(sent.map((s) => s.path)).toEqual([
    "/server-apps/check",
    "/server-apps/album/draft",
    "/server-apps/album/apply",
  ])
  expect(sent.at(-1)?.body).toEqual({ plan: "h1" })
  expect(location.pathname).toBe("/apps/server")
})

test("an app that wants a shared folder says so on its page before it is installed", async () => {
  const answer = check({ app: "album", title: "Album", plan: plan({ wishes, needsOwner: true }) })
  const sent = await shop({
    "/server-shelf": shelf({ apps: APPS, featured: "" }),
    "POST /server-apps/check": answer,
    "PUT /server-apps/album/draft": answer,
    "/server-apps/album": detail({ id: "album", title: "Album", state: "installing", plan: "", job: job() }),
  })
  await click(await until(() => named("Install Album", "button"), "the button"))
  await at("/apps/server/shop/album")
  await says("Installing it allows this")
  await says("files in the shared folder “Gallery”")
  expect(sent.some((s) => s.path.endsWith("/apply"))).toBe(false)
  await click(await button("Install"))
  await at("/apps/server/app/album")
  expect(sent.at(-1)?.body).toEqual({ plan: "h1", yes: true })
})

test("an app that keeps files asks where they go before it is installed", async () => {
  const answer = check({
    app: "album",
    title: "Album",
    storage: {
      asks: [{ ask: "Uploads", folder: false, needed: false, slot: "files" }],
      offers: [offerOf(home()), offerOf(cloud())],
    },
  })
  const sent = await shop({
    "/server-shelf": shelf({ apps: APPS, featured: "" }),
    "POST /server-apps/check": answer,
    "PUT /server-apps/album/draft": answer,
    "/server-apps/album": detail({ id: "album", title: "Album", state: "installing", plan: "", job: job() }),
  })
  await click(await until(() => named("Install Album", "button"), "the button"))
  await at("/apps/server/shop/album")
  await says("Uploads")
  expect(sent.some((s) => s.path.endsWith("/apply"))).toBe(false)
  await click(await button("Install"))
  await at("/apps/server/app/album")
  expect(sent.at(-1)?.body).toEqual({ plan: "h1", storage: { files: "sto_home" } })
})

test("an app that was removed with its data kept leads to the way back", async () => {
  const sent = await shop({
    "/server-shelf": shelf({ apps: APPS, featured: "" }),
    "/server-shelf/album": offered({ kept: true }),
  })
  await click(await until(() => named("Install Album", "button"), "the button"))
  await at("/apps/server/shop/album")
  await says("You had this app before")
  expect(sent).toEqual([])
})

test("an installation that is refused says why and can be tried again", async () => {
  const sent = await shop({
    "/server-shelf": shelf({ apps: APPS, featured: "" }),
    "POST /server-apps/album/apply": () =>
      new Response(JSON.stringify({ code: "busy", detail: "no" }), { status: 409 }),
  })
  const install = await until(() => named("Install Album", "button"), "the button")
  await click(install)
  await until(() => sent.some((s) => s.path.endsWith("/apply")), "the try")
  await until(() => named("Install Album", "button:not([aria-busy=true])"), "the button again")
  expect(location.pathname).toBe("/apps/server")
})

test("the page of an app says what it does, reaches, needs and who makes it", async () => {
  await shop({ "/server-shelf/album": offered({ pictures: [picture] }) }, "/apps/server/shop/album")
  for (const text of [
    "What it does",
    "Your phones send their photos here by themselves.",
    "What it may reach",
    "Your phone, mail, Stash, agents",
    "What it needs",
    "About 2.0 GB, 2.0 GB is free",
    "Who makes it",
    "2.1.0, the one Popcan tested",
    "Album makers",
    "MIT",
    "read on",
  ])
    await says(text)
  for (const path of [
    "code.example/album",
    "album.example/docs",
    "code.example/album/issues",
    "code.example/album/licence",
  ])
    expect(document.querySelector(`a[href="https://${path}"]`)?.getAttribute("rel")).toContain("noreferrer")
  expect(document.querySelector('a[href="https://album.example"]')?.getAttribute("target")).toBe("_blank")
  expect(document.querySelector(`img[src="${picture.path}"]`)).not.toBeNull()
})

test("a picture that does not come leaves nothing behind", async () => {
  const other = { ...picture, path: "/api/v1/server-shelf/album/pictures/2" }
  await shop({ "/server-shelf/album": offered({ pictures: [picture, other] }) }, "/apps/server/shop/album")
  await until(() => shots().length === 2, "both")
  for (const left of [1, 0]) {
    shots()[0]?.dispatchEvent(new Event("error"))
    await until(() => shots().length === left, `${left} left`)
  }
  expect(document.querySelector('[data-slot="screenshot-strip"]')).toBeNull()
  expect(has("did not load")).toBe(false)
})

const unread = () => new Response(JSON.stringify({ code: "notice", detail: "no" }), { status: 409 })

const withNotice = (answer: unknown) => {
  let agreed = false
  return {
    "/packs/notice": () => ({ agreed, version: 1 }),
    "POST /packs/notice": () => {
      agreed = true
      return { agreed, version: 1 }
    },
    "POST /server-apps/check": () => (agreed ? answer : unread()),
  }
}

const NOTICE = { method: "POST", path: "/packs/notice", body: { version: 1 } }

test("the shop is free to look at, and the notice comes with the first install", async () => {
  const sent = await shop(withNotice(check({ app: "album", title: "Album" })))
  await says("Album")
  expect(has("at your own risk")).toBe(false)
  await click(await until(() => named("Install Album", "button"), "the button"))
  await says("at your own risk")
  expect(sent.filter((x) => x.path.endsWith("/apply"))).toEqual([])
  await click(await inDialog("I agree"))
  await until(() => sent.some((x) => x.path.endsWith("/apply")), "the install")
  expect(sent).toContainEqual(NOTICE)
})

test("without a yes nothing is installed", async () => {
  const sent = await shop(withNotice(check({ app: "album", title: "Album" })))
  await click(await until(() => named("Install Album", "button"), "the button"))
  await click(await inDialog("Cancel"))
  await until(() => !has("at your own risk"), "the end of the notice")
  expect(sent).not.toContainEqual(NOTICE)
  expect(sent.filter((x) => x.path.endsWith("/apply"))).toEqual([])
})

test("the page of an app shows the notice at its button, then what the app asks for", async () => {
  const sent = await shop(
    withNotice(check({ app: "album", title: "Album", plan: plan({ wishes }) })),
    "/apps/server/shop/album",
  )
  await click(await until(() => named("Install", "button"), "the button"))
  await click(await inDialog("I agree"))
  await until(() => has("Installing it allows this"), "what it allows")
  expect(sent).toContainEqual(NOTICE)
  expect(sent.filter((x) => x.path.endsWith("/apply"))).toEqual([])
})

test("an app nobody checked says so, and is installed step by step with a tick", async () => {
  const answer = check({ app: "radio", title: "Radio", plan: plan({ wishes, needsOwner: true }) })
  const sent = await shop({ "POST /server-apps/check": answer })
  await click(await until(() => named("Radio", "h3 a"), "the app"))
  await at("/apps/server/more/radio")
  await says("Nobody at Popcan tried this app")
  expect(has("Checked by Popcan")).toBe(false)
  expect(document.querySelector('a[href="https://list.example/radio"]')).not.toBeNull()
  await click(await ready("Install"))
  await until(() => document.querySelector('[role="checkbox"]'), "the tick")
  await click(await button("Install"))
  await says("Tick this first if you agree.")
  expect(sent.every((s) => s.path === "/server-apps/check")).toBe(true)
  expect(sent[0]?.body).toEqual({ compose: COMPOSE })
})

const going = (more: Parameters<typeof job>[0] = {}) =>
  detail({
    id: "album",
    title: "Album",
    checked: "checked",
    state: "installing",
    plan: "",
    address: "",
    job: job({ bytes: 50, total: 100, ...more }),
  })

test("an installation says its step and is stopped after a question", async () => {
  const sent = await shop(
    { "/server-apps/album": going(), "POST /server-jobs/j1/stop": job({ stopping: true }) },
    "/apps/server/app/album",
  )
  await says("50 B of 100 B")
  const now = document.querySelector('li[aria-current="step"]')
  expect(now?.textContent).toContain("Download")
  await click(await button("Cancel"))
  await says("Stop installing?")
  expect(sent).toEqual([])
  await click(await inDialog("Stop installing"))
  await until(() => sent.length === 1, "the stop")
  expect(sent[0]?.path).toBe("/server-jobs/j1/stop")
})

test("an installation that failed says why and leads to another try", async () => {
  await shop(
    { "/server-apps/album": { ...going({ status: "back", code: "registry" }), state: "draft" } },
    "/apps/server/app/album",
  )
  await says("The app was not installed")
  await click(await button("Try again"))
  await at("/apps/server/app/album/change")
  await button("Install")
})

const mine = { "/server-apps": [serverApp({ id: "album", title: "Album", newer: true })] }
const version = { service: "web", image: "example.org/notes:2", tag: "2.1", digest: "d", looked: 1 }

test("a small update is made from the list at once", async () => {
  const sent = await shop(
    {
      ...mine,
      "/server-apps/album/versions": { alone: false, versions: [version], plan: plan({ hash: "h2" }) },
      "POST /server-apps/album/update": job({ kind: "update" }),
    },
    "/apps/server/mine",
  )
  await click(await until(() => named("Update Album", "button"), "the update"))
  await until(() => sent.length === 1, "the update")
  expect(sent).toEqual([{ method: "POST", path: "/server-apps/album/update", body: { plan: "h2" } }])
  expect(location.pathname).toBe("/apps/server/mine")
})

test("an update with something to agree to is shown first", async () => {
  const risk = { what: "outside", service: "web", subject: "", old: "false", new: "true", weight: "more" as const }
  const found = { alone: false, versions: [version], plan: plan({ hash: "h2", changes: [risk], needsOwner: true }) }
  const sent = await shop(
    { ...mine, "/server-apps/album": detail({ id: "album" }), "/server-apps/album/versions": found },
    "/apps/server/mine",
  )
  await click(await until(() => named("Update Album", "button"), "the update"))
  await at("/apps/server/app/album/versions")
  expect(sent).toEqual([])
})

test("the page of an app offers its new version, small ones with one press", async () => {
  const sent = await shop(
    {
      "/server-apps/album": detail({ id: "album", title: "Album", newer: true }),
      "/server-apps/album/versions": { alone: false, versions: [version], plan: plan({ hash: "h2" }) },
      "POST /server-apps/album/update": job({ kind: "update" }),
    },
    "/apps/server/app/album",
  )
  await says("Version 2.1 is ready")
  await click(await ready("Update"))
  await until(() => sent.length > 0, "the update")
  expect(sent[0]?.body).toEqual({ plan: "h2" })
})

test("what is installed is searched, and an empty list leads to the shop", async () => {
  await shop({ "/server-apps": [serverApp(), serverApp({ id: "wiki", title: "Wiki" })] }, "/apps/server/mine")
  await until(() => titles(document).length === 2, "both")
  await type('input[type="search"]', "wik")
  await until(() => titles(document).join() === "Wiki", "one")
  await type('input[type="search"]', "songs")
  await says("No installed app for “songs”")
  await click(await button("Look in the shop"))
  await at("/apps/server?q=songs")
  page?.unmount()
  await shop({}, "/apps/server/mine")
  await says("Nothing is installed yet")
})

test("an app that is here opens from the shop", async () => {
  await shop({
    "/server-shelf": shelf({ apps: [offered({ installed: true })], featured: "" }),
    "/server-apps": [serverApp({ id: "album", title: "Album" })],
  })
  const open = await until(() => named("Open Album", "a"), "Open")
  expect(open.getAttribute("href")).toBe("/apps/server/app/album/open")
  expect(named("Album", "h3 a")?.getAttribute("href")).toBe("/apps/server/app/album")
})
