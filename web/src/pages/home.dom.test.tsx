import { afterEach, expect, mock, test } from "bun:test"
import { until, type Mounted } from "../testing/dom"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { openPage, restore, serve, setNarrow } = await import("../testing/page")
const { t } = await import("../i18n")
const { default: Home } = await import("./home")
const { offered, serverApp, shelf } = await import("../testing/server-apps")

let app: Mounted | undefined

afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.replaceChildren()
  restore()
})

const setup = { agentReady: true, finished: true, steps: [], phone: { off: false, ready: false, code: "host" } }

for (const path of ["/", "/?prompt=Order+milk"])
  test(`a phone that cannot start takes the task field from Home until it runs (${path})`, async () => {
    setNarrow(true)
    serve({ "/setup": setup, "/settings": [] })
    app = await openPage(path, Home)
    await until(() => document.body.textContent?.includes(t("home.phone.notYet")), "the sentence")
    expect(document.querySelector("textarea")).toBeNull()
    app.unmount()
    serve({ "/setup": { ...setup, phone: { off: false, ready: true } }, "/settings": [] })
    app = await openPage(path, Home)
    await until(() => document.querySelector("textarea"), "the task field")
    expect(document.body.textContent).not.toContain(t("home.phone.notYet"))
  })

const shared = (on: boolean) => ({
  "/setup": setup,
  "/settings": [{ key: "serverapps.enabled", value: String(on), kind: "string", group: "x", isSet: true }],
  "/server-shelf": shelf({ apps: [offered(), offered({ app: "songs", title: "Songs" })], start: ["songs", "gone"] }),
})
const yours = () => document.querySelector<HTMLElement>('section[aria-labelledby="home-apps"]')
const tiles = () =>
  [...(yours()?.querySelectorAll("li a") ?? [])].map((a) => [
    a.querySelector("[dir=auto]")?.textContent,
    a.getAttribute("href"),
  ])

test("Home shows the apps on the server, those that run open at once", async () => {
  const apps = [
    serverApp({ id: "wiki", title: "Wiki", state: "stopped" }),
    serverApp(),
    serverApp({ id: "old", title: "Old", state: "removed" }),
  ]
  serve({ ...shared(true), "/server-apps": apps })
  app = await openPage("/", Home)
  await until(yours, "your apps")
  expect(tiles().map(([, to]) => to)).toEqual(["/apps/server/app/notes/open", "/apps/server/app/wiki"])
  expect(yours()?.querySelector('a[href="/apps/server/mine"]')?.textContent).toBe("All")
})

test("Home leads to the list of pages of an app that has several", async () => {
  const pages = [{ service: "shows", title: "Series", path: "/open/films?page=shows", up: true }]
  serve({ ...shared(true), "/server-apps": [serverApp({ id: "films", title: "Films", pages })] })
  app = await openPage("/", Home)
  await until(yours, "your apps")
  expect(tiles()).toEqual([["Films", "/apps/server/app/films"]])
})

test("Home offers a few apps to begin with while none is installed", async () => {
  serve({ ...shared(true), "/server-apps": [] })
  app = await openPage("/", Home)
  await until(() => tiles().length > 0, "the first apps")
  expect(tiles()).toEqual([["Songs", "/apps/server/shop/songs"]])
  expect(yours()?.textContent).toContain("Nothing is installed yet. These are a good start.")
})

test("Home says nothing of apps while they are off", async () => {
  serve({ ...shared(false), "/server-apps": [serverApp()] })
  app = await openPage("/", Home)
  await until(() => document.querySelector("textarea"), "the task field")
  expect(yours()).toBeNull()
})
