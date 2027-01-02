import { afterEach, expect, mock, spyOn, test } from "bun:test"
import type { ServerAppMessages } from "../../api/api.gen"
import { appPosts } from "../../testing/app-posts"
import { click, mount, settle, until, type Mounted } from "../../testing/dom"
import { named, openPage, restore, serve, type Sent } from "../../testing/page"
import { detail } from "../../testing/server-apps"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { AppMessages } = await import("./messages")
const { default: Apps } = await import("../apps")

const { pages, job } = appPosts()
let app: Mounted | undefined
let sent: Sent[] = []

afterEach(() => {
  app?.unmount()
  app = undefined
  history.replaceState(null, "", "/")
  restore()
})

const text = () => document.body.textContent ?? ""
const has = (words: string) => until(() => text().includes(words), words)
const buttons = () => [...document.querySelectorAll("button:not([role])")].map((b) => b.textContent)
const choices = () => [...document.querySelectorAll("[role=radio]")]
const ben = () => document.querySelector("[role=switch][aria-label=Ben]:not(:disabled)")
const PAGE = "/server-apps/mealie/messages"

async function open(
  page: ServerAppMessages | (() => ServerAppMessages),
  more: Parameters<typeof serve>[0] = {},
  code = "",
) {
  app?.unmount()
  sent = serve({ [PAGE]: page, ...more })
  app = mount(<AppMessages detail={{ id: "mealie", title: "Mealie", code }} />)
  await has("Messages and mail")
}

const STATES: Record<keyof typeof pages, { says: string[]; choice: boolean; buttons: string[] }> = {
  begun: { says: ["Popcan is setting this up."], choice: false, buttons: [] },
  elsewhere: {
    says: ["Mealie is on another server. Apps there cannot write to Popcan yet."],
    choice: false,
    buttons: [],
  },
  hand: {
    says: ["http://popcan.internal:9002", "uptime-kuma", "Waiting for the first message from Mealie", "port 9003"],
    choice: false,
    buttons: ["Copy", "Copy"],
  },
  handWorking: {
    says: ["Working. The last one came", "What to enter in Mealie"],
    choice: true,
    buttons: ["Copy", "Copy"],
  },
  new: { says: ["Mealie restarts for that."], choice: false, buttons: ["Set up"] },
  newByHand: { says: ["First Mealie has to restart once."], choice: false, buttons: ["Restart and go on"] },
  none: { says: ["Mealie sends none by itself. There is nothing to set up."], choice: false, buttons: [] },
  off: { says: ["mail can still be read under Mail"], choice: true, buttons: ["Send a test"] },
  refused: {
    says: ["Messages do not work yet.", "Mealie did not accept the settings."],
    choice: true,
    buttons: ["Try again", "Send a test"],
  },
  silent: {
    says: ["Mail does not work yet.", "had Mealie send a test mail", "Mealie itself works as before."],
    choice: false,
    buttons: ["Try again"],
  },
  waiting: { says: ["Waiting for the first message"], choice: true, buttons: [] },
  waitingMail: { says: ["Waiting for the first mail"], choice: true, buttons: [] },
  working: { says: ["Working. The last one came", "Who gets them?"], choice: true, buttons: ["Send a test"] },
  yours: { says: ["You set this up yourself. Popcan changes nothing."], choice: false, buttons: [] },
}

for (const [name, want] of Object.entries(STATES))
  test(`the state ${name} in words, with what can be done`, async () => {
    await open(pages[name as keyof typeof pages])
    for (const words of want.says) expect(text()).toContain(words)
    expect(choices()).toHaveLength(want.choice ? 3 : 0)
    expect(buttons().map((b) => b || "Copy")).toEqual(want.buttons)
  })

for (const code of ["disk-away", "disk-trouble", "no-data"])
  test(`an app with ${code} is neither set up nor tested, and what it wrote still has its place`, async () => {
    await open(pages.working, {}, code)
    expect(choices()).toHaveLength(3)
    expect(ben()).not.toBeNull()
    expect(buttons()).toEqual([])
    expect(text()).not.toContain("Working.")
    app?.unmount()
    for (const page of [pages.new, pages.begun, pages.silent, pages.hand]) {
      let asked = false
      serve({ [PAGE]: () => ((asked = true), page) })
      app = mount(<AppMessages detail={{ id: "mealie", title: "Mealie", code }} />)
      await until(() => asked, "the question")
      await settle()
      expect(text()).toBe("")
      app.unmount()
    }
  })

test("only what the app has is shown", async () => {
  await open(pages.waitingMail)
  expect([...document.querySelectorAll("h4")].map((h) => h.textContent)).toEqual(["Where do they reach you?", "Mail"])
})

test("where they go and who gets them is changed at once, and nobody is lost", async () => {
  let page = structuredClone(pages.working)
  const take = ({ body }: Sent) => {
    const { place, people } = body as { place?: ServerAppMessages["place"]; people?: string[] }
    page = {
      ...page,
      ...(place && { place }),
      ...(people && { people: page.people.map((p) => ({ ...p, on: people.includes(p.id) })) }),
    }
    return page
  }
  await open(() => page, { [`PATCH ${PAGE}`]: take })
  await click(choices()[2]!)
  await until(() => choices()[2]?.getAttribute("aria-checked") === "true", "off")
  await click(await until(ben, "Ben"))
  await until(() => ben()?.getAttribute("aria-checked") === "true", "Ben on")
  await click(document.querySelector("[role=switch][aria-label=You]")!)
  await until(() => sent.length === 3, "the last change")
  expect(sent.map((s) => s.body)).toEqual([
    { place: "off" },
    { people: ["", "per_anna", "per_ben"] },
    { people: ["per_anna", "per_ben"] },
  ])
})

test("with nobody else there is nobody to choose", async () => {
  await open({ ...pages.working, people: pages.working.people.slice(0, 1) })
  expect(text()).not.toContain("Who gets them?")
})

test("setting up is followed until it ends, then the page says how it went", async () => {
  let page = pages.new
  const running = { id: job.job, kind: "arrange", status: "running" }
  await open(() => page, { [`POST ${PAGE}/setup`]: job, "/server-jobs/job_1": running })
  await click(named("Set up")!)
  await has("Popcan is setting this up.")
  expect(named("Set up")).toBeUndefined()
  app?.unmount()
  page = pages.new
  await open(() => page, {
    [`POST ${PAGE}/setup`]: job,
    "/server-jobs/job_1": () => {
      page = pages.working
      return { ...running, status: "done" }
    },
  })
  await click(named("Set up")!)
  await has("Working. The last one came")
})

test("a test that did not arrive is tried again, and refused settings are set up again", async () => {
  const done = { id: job.job, kind: "arrange", status: "done" }
  const routes = { [`POST ${PAGE}/try`]: job, [`POST ${PAGE}/setup`]: job, "/server-jobs/job_1": done }
  await open(pages.silent, routes)
  await click(named("Try again")!)
  await until(() => sent.length === 1, "the test")
  expect(sent[0]?.path).toBe(`${PAGE}/try`)
  await open(pages.refused, routes)
  await click(named("Try again")!)
  await until(() => sent.length === 1, "the settings")
  expect(sent[0]?.path).toBe(`${PAGE}/setup`)
})

test("the Inbox leads to this part of the page", async () => {
  const seen: string[] = []
  const scroll = spyOn(Element.prototype, "scrollIntoView").mockImplementation(function scroll(this: Element) {
    seen.push(this.id)
  })
  await open(pages.working)
  await settle()
  expect(seen).toEqual([])
  app?.unmount()
  history.replaceState(null, "", "/apps/server/app/mealie#messages")
  await open(pages.working)
  await until(() => seen.length > 0, "the part in view")
  expect(seen).toEqual(["messages"])
  scroll.mockRestore()
})

test("the page of an app has this part", async () => {
  const on = { key: "serverapps.enabled", value: "true", kind: "string", group: "x", isSet: true }
  sent = serve({
    "/settings": [on],
    "/server-apps": [],
    "/server-apps/jellyfin": detail({ id: "jellyfin" }),
    "/server-apps/jellyfin/messages": pages.working,
  })
  app = await openPage("/apps/server/app/jellyfin", Apps)
  await has("Where do they reach you?")
})
