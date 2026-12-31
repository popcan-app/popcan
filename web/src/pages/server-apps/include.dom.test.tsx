import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import type { ServerAppDetail, ServerAppInclude, ServerAppPage } from "../../api/api.gen"
import { request } from "../../api/request"
import { button, byText, click, type Mounted, type, until } from "../../testing/dom"
import { named, openPage, restore, serve, type Sent } from "../../testing/page"
import { write } from "../../testing/editor"
import {
  check,
  COMPOSE,
  copy,
  detail,
  included,
  job,
  offered,
  plan,
  serverApp,
  setup,
  shelf,
} from "../../testing/server-apps"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { default: Apps } = await import("../apps")

let page: Mounted | undefined
beforeEach(async () => {
  localStorage.clear()
  // The same POST again within half a second gets the answer of the first, also from the test before.
  serve({ "PUT /nothing": {} })
  await request("PUT", "/api/v1/nothing", undefined, undefined)
})
afterEach(() => {
  page?.unmount()
  page = undefined
  restore()
})

type Answers = Parameters<typeof serve>[0]
const MB = 2 ** 20
const settings = [{ key: "serverapps.enabled", value: "true", kind: "string", group: "x", isSet: true }]
const PARTS = [
  included({ id: "torrents", name: "Torrents", program: "Seed", services: ["seed"] }),
  included({ id: "usenet", name: "Usenet", services: ["news"], use: false }),
  included({ id: "series", name: "Series", services: ["shows"], needs: ["torrents", "usenet"] }),
]
const PAGES: ServerAppPage[] = [
  { service: "shows", title: "Series", program: "Shows", path: "/open/films?page=shows", up: true },
  { service: "seed", title: "Torrents", path: "/open/films?page=seed", up: false },
]
const has = (text: string) => document.body.textContent?.includes(text) ?? false
const says = (text: string) => until(() => has(text), text)
const flip = (name: string) =>
  until(() => document.querySelector<HTMLElement>(`[role=switch][aria-label="${name}"]`), name)
const isOn = (name: string) =>
  document.querySelector(`[role=switch][aria-label="${name}"]`)?.getAttribute("aria-checked") === "true"
const ready = (name: string) => until(() => byText("button:not(:disabled):not([aria-busy=true])", name), name)
const partsOf = (sent: Sent) => (sent.body as { parts?: Record<string, boolean> }).parts
const chosen = (was: readonly ServerAppInclude[], sent: Sent) =>
  was.map((x) => ({ ...x, use: partsOf(sent)?.[x.id] ?? x.use }))
const memoryOf = (all: readonly ServerAppInclude[]) => all.reduce((n, x) => n + (x.use ? x.memory : 0), 0)
const answer = (was: readonly ServerAppInclude[]) => (sent: Sent) => {
  const include = chosen(was, sent)
  return check({
    app: "films",
    title: "Films",
    checked: "checked",
    include,
    plan: plan({ memory: memoryOf(include), changes: changes(was, include) }),
  })
}
const changes = (was: readonly ServerAppInclude[], now: readonly ServerAppInclude[]) =>
  now.flatMap((x, i) =>
    x.use === was[i]?.use
      ? []
      : [
          {
            what: x.use ? "service-added" : "service-removed",
            service: x.services[0] ?? "",
            old: "",
            new: "",
            subject: "",
            weight: "more",
          } as const,
        ],
  )

const films = (more: Partial<ServerAppDetail> = {}) =>
  detail({ id: "films", title: "Films", include: PARTS, pages: PAGES, ...more })

async function open(path: string, answers: Answers = {}) {
  const offer = offered({
    app: "films",
    title: "Films",
    include: PARTS,
    parts: 3,
    memory: memoryOf(PARTS),
    download: 208 * MB,
    know: ["Everything stays on your server."],
    steps: ["Open Series and look for a show."],
    goesWith: [
      { pack: "photos", title: "Photos", text: "Shows your pictures.", here: true },
      { pack: "player", title: "Player", text: "Plays what is in Media.", here: false },
    ],
  })
  const sent = serve({
    "/settings": settings,
    "/server-apps": [],
    "/server-shelf": shelf({ apps: [offer], featured: "" }),
    "/server-shelf/films": offer,
    "POST /server-apps/check": answer(PARTS),
    "PUT /server-apps/films/draft": answer(PARTS),
    "POST /server-apps/films/apply": { asks: false, job: job({ app: "films" }) },
    ...answers,
  })
  page = await openPage(path, Apps)
  return sent
}

const by = (name: string) => ({
  name,
  site: `https://${name}.example`,
  code: `https://code.example/${name}`,
  maker: `${name} makers`,
  licence: "MIT",
})

const SHOP = "/apps/server/shop/films"

test("the card in the shop counts the parts", async () => {
  await open("/apps/server")
  await says("3 parts to choose from")
})

test("the sum follows the switches, and the choice goes along with the installation", async () => {
  const sent = await open(SHOP)
  await says("Together: 1.0 GB of memory, 208 MB to download. Your server has 2.0 GB free.")
  await click(await flip("Usenet"))
  await says("Together: 1.5 GB of memory, 312 MB to download.")
  expect(isOn("Usenet")).toBe(true)
  await click(await ready("Install"))
  await until(() => sent.some((s) => s.path.endsWith("/apply")), "the start")
  expect(sent.filter((s) => s.path === "/server-apps/check").map(partsOf)).toEqual([undefined, { usenet: true }])
  expect(sent.filter((s) => s.method === "PUT").map(partsOf)).toEqual([{ usenet: true }])
})

test("an unmet need takes the place of the button and leads to the switch", async () => {
  const sent = await open(SHOP)
  await ready("Install")
  await click(await flip("Torrents"))
  await says("Needs Torrents or Usenet")
  expect(byText("button", "Install")).toBeUndefined()
  await click(await button("Choose what Series needs"))
  expect(document.activeElement?.getAttribute("aria-label")).toBe("Torrents")
  document.querySelector("form")?.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }))
  expect(sent.filter((s) => s.path !== "/server-apps/check")).toEqual([])
  await click(await flip("Usenet"))
  await ready("Install")
  expect(has("Needs Torrents or Usenet")).toBe(false)
})

test("a refused choice keeps its switches, so it can be taken back", async () => {
  await open(SHOP, {
    "POST /server-apps/check": (sent: Sent) =>
      partsOf(sent) ? new Response(JSON.stringify({ code: "parts" }), { status: 422 }) : answer(PARTS)(sent),
  })
  await ready("Install")
  await click(await flip("Usenet"))
  await until(() => byText("button", "Install") === undefined || has("again"), "the refusal")
  expect(isOn("Usenet")).toBe(true)
  await click(await flip("Usenet"))
  expect(isOn("Usenet")).toBe(false)
})

test("the page before the installation says what is good to know, first and beside it", async () => {
  await open(SHOP)
  await says("Everything stays on your server.")
  expect(has("Open Series and look for a show.")).toBe(true)
  expect(named("Look at Player", "a")?.getAttribute("href")).toBe("/apps/server/shop/player")
  expect(named("Look at Photos", "a")).toBeUndefined()
  expect(has("You have it")).toBe(true)
  const order = [...document.querySelectorAll("h2")].map((h) => h.textContent)
  const at = (title: string) => order.indexOf(title)
  expect(at("What to include")).toBeGreaterThanOrEqual(0)
  expect(at("What to include")).toBeLessThan(at("Good to know"))
  expect(at("Good to know")).toBeLessThan(at("First steps"))
  expect(at("First steps")).toBeLessThan(at("Goes well with"))
})

const HERE = "/apps/server/app/films"

test("an app of several pages opens them from a list, not from one button", async () => {
  await open(HERE, { "/server-apps/films": films() })
  await says("Seed")
  expect(document.querySelector("a[href='/open/films?page=shows']")?.getAttribute("target")).toBe("_blank")
  expect(document.querySelector("a[href='/open/films?page=seed']")).toBeNull()
  expect(document.querySelector("a[href='/apps/server/app/films/open']")).toBeNull()
})

test("first steps stay until they are closed, and are still found below", async () => {
  let seen = false
  const now = () => films({ steps: ["Open Series and look for a show."], stepsSeen: seen })
  const app = {
    "/server-apps/films": now,
    "POST /server-apps/films/steps/seen": () => {
      seen = true
      return now()
    },
  }
  await open(HERE, app)
  await click(await button("Got it"))
  const folded = await until(() => document.querySelector("details:has(ol)"), "the steps below")
  expect(folded.textContent).toContain("Open Series and look for a show.")
  await until(() => seen, "the server knows")
  page?.unmount()
  await open(HERE, app)
  await until(() => document.querySelector("details:has(ol)"), "the steps below again")
  expect(byText("button", "Got it")).toBeUndefined()
})

test("a part is switched on after one look with one button", async () => {
  const sent = await open(HERE, { "/server-apps/films": films({ know: ["It talks to a news server."] }) })
  await click(await flip("Usenet"))
  await until(() => location.pathname.endsWith("/include"), "the look")
  await says("Downloads 104 MB, needs 512 MB of memory. The programs stop for a moment.")
  expect(has("It talks to a news server.")).toBe(true)
  expect(has("A new program")).toBe(false)
  await click(await ready("Switch on"))
  await until(() => sent.some((s) => s.path.endsWith("/apply")), "the start")
  expect(sent.filter((s) => s.method === "PUT").map(partsOf)).toEqual([{ usenet: true }])
  expect(sent.find((s) => s.path.endsWith("/apply"))?.body).toMatchObject({ yes: true })
})

test("what needs a part goes off with it in one look", async () => {
  const sent = await open(`${HERE}/include?off=torrents`, { "/server-apps/films": films() })
  await says("Series needs Torrents or Usenet.")
  expect(byText("button", "Switch off")).toBeUndefined()
  await click(await button("Switch off Series too"))
  await click(await ready("Switch off"))
  await until(() => sent.some((s) => s.path.endsWith("/apply")), "the start")
  expect(sent.filter((s) => s.method === "PUT").map(partsOf)).toEqual([{ torrents: false, series: false }])
})

test("a change that also gives an app more still needs its own tick", async () => {
  await open(`${HERE}/include?on=usenet`, {
    "/server-apps/films": films(),
    "POST /server-apps/check": (sent: Sent) => {
      const c = answer(PARTS)(sent)
      const more = { what: "privileged", service: "shows", old: "", new: "true", subject: "", weight: "risk" } as const
      return { ...c, plan: { ...c.plan, changes: [...(c.plan?.changes ?? []), more] } }
    },
  })
  await until(() => document.querySelector("[role=checkbox]"), "the tick")
  expect(byText("button", "Switch on")).toBeUndefined()
})

test("the settings of an app are a form after a choice of parts and of storage", async () => {
  const override = `${JSON.stringify({
    services: { shows: { environment: { A: "1" } } },
    "x-popcan": { version: 1, parts: { usenet: { use: true } }, storage: { library: { use: true } } },
  })}\n`
  const sent = await open(`${HERE}/settings`, {
    "/server-apps/films": films({ files: { compose: COMPOSE, override } }),
  })
  await until(() => document.querySelector("form input[inputmode=numeric]"), "the form")
  await type("form input[inputmode=numeric]", "300")
  document.querySelector("form")?.requestSubmit()
  const asked = await until(
    () =>
      sent
        .filter((s) => s.path === "/server-apps/check")
        .find((s) => (s.body as { override: string }).override.includes("mem_limit")),
    "the look",
  )
  expect(JSON.parse((asked.body as { override: string }).override)).toMatchObject({
    services: { shows: { environment: { A: "1" } } },
    "x-popcan": { parts: { usenet: { use: true } }, storage: { library: { use: true } } },
  })
})

test("a pasted file shows its parts in the look at it", async () => {
  await open("/apps/server/file")
  await write(COMPOSE)
  await click(await button("Check it"))
  await flip("Usenet")
  await says("Together: 1.0 GB of memory.")
})

test("a removal names what is off and may have kept something", async () => {
  const more = included({ id: "music", name: "Music", use: false })
  const include = [...PARTS.map((x) => ({ ...x, data: true })), more]
  await open(HERE, { "/server-apps/films": films({ include }) })
  await click(await until(() => document.querySelector('header button[aria-haspopup="menu"]'), "the menu"))
  await click(await until(() => byText("[role=menuitem]", /^Remove/), "the removal"))
  const gone = await until(() => [...document.querySelectorAll("[role=radio]")].at(-1), "the ways")
  expect(has("If these have kept anything")).toBe(false)
  await click(gone)
  await says("If these have kept anything, it goes too, although they are switched off: Usenet.")
})

test("several programs each have their maker and links", async () => {
  const one = offered({
    app: "films",
    title: "Films",
    about: { ...offered().about, madeBy: [by("seed"), by("shows")] },
  })
  await open(SHOP, { "/server-shelf/films": one })
  await says("shows makers, MIT")
  expect(named("Site of seed, opens a new tab", "a")?.getAttribute("href")).toBe("https://seed.example")
  expect(document.querySelector("a[href='https://code.example/shows']")).not.toBeNull()
})

test("a copy and the way back say what they switch", async () => {
  const switches = [
    { id: "series", name: "Series", use: false },
    { id: "usenet", name: "Usenet", use: true },
  ]
  const back = { kind: "update", loses: true, machine: "", since: 1, until: 2_000_000_000, switches } as const
  await open(`${HERE}/copies`, {
    "/server-apps/films": films({ back }),
    "/server-apps/films/copies": { copies: [copy({ switches })], plan: { preset: "light", places: [] } },
  })
  await click(await until(() => document.querySelector('button[aria-label^="Bring back the copy"]'), "the copy"))
  await says("Series was off at that time.")
  await says("Usenet was on at that time and will be on again.")
  page?.unmount()
  await open(HERE, { "/server-apps/films": films({ back }) })
  await click(await button("Go back"))
  await says("Usenet was on at that time and will be on again.")
})

test("the page that does not answer is named", async () => {
  await open(HERE, { "/server-apps/films": films({ state: "failing", code: "unhealthy" }) })
  await says("Torrents does not answer. Most likely the fault is in that program")
  expect(has("take another one")).toBe(false)
})

const NEXT = {
  alone: true,
  misfit: "parts",
  versions: [{ service: "shows", image: "example.org/shows:1", tag: "2", digest: "", looked: 1 }],
  plan: plan({ hash: "next" }),
  include: PARTS.map((x) => ({ ...x, use: x.id === "series" })),
} as const

test("a version that needs a choice gets it on its page", async () => {
  const sent = await open(`${HERE}/versions`, {
    "/server-apps/films": films(),
    "/server-apps/films/versions": NEXT,
    "POST /server-apps/films/update": job({ app: "films", kind: "update" }),
  })
  await says("This version needs a choice from you")
  await click(await ready("Choose what Series needs"))
  expect(document.activeElement?.getAttribute("aria-label")).toBe("Torrents")
  expect(sent.some((s) => s.path.endsWith("/update"))).toBe(false)
  await click(await flip("Usenet"))
  await click(await ready("Update"))
  const body = await until(() => sent.find((s) => s.path.endsWith("/update"))?.body, "the update")
  expect(body).toEqual({ plan: "next", parts: { usenet: true } })
})

test("a choice that brings more than was read leads to the look at it", async () => {
  await open(`${HERE}/versions`, {
    "/server-apps/films": films(),
    "/server-apps/films/versions": NEXT,
    "POST /server-apps/films/update": () => new Response(JSON.stringify({ code: "yes" }), { status: 409 }),
  })
  await click(await flip("Usenet"))
  await click(await ready("Update"))
  await until(() => window.location.pathname === `${HERE}/change`, "the look")
})

test("an app whose pack brings more is added on the page of the pack", async () => {
  const sent = await open(SHOP, {
    "/server-shelf/films": offered({ app: "films", title: "Films", include: PARTS, source: "community" }),
  })
  await says("This app comes with more")
  expect(named("Look at the pack", "a")?.getAttribute("href")).toBe("/apps/packs/community/films")
  expect(byText("button", "Install")).toBeUndefined()
  expect(document.querySelector("[role=switch]")).toBeNull()
  expect(sent.some((s) => s.method !== "GET")).toBe(false)
})

test("in the list an app of several pages leads to its own page", async () => {
  await open("/apps/server", { "/server-apps": [serverApp({ id: "films", title: "Films", pages: PAGES })] })
  await until(() => document.querySelector("a[href='/apps/server/app/films']"), "the app")
  expect(document.querySelector("a[href='/apps/server/app/films/open']")).toBeNull()
})

test("an agent that sets the app up hears the choice by its ids", async () => {
  const sent = await open(SHOP, {
    "/server-apps/films/setup": setup(),
    "POST /server-apps/films/setup": setup({ state: "working", chat: "chat_a" }),
  })
  await ready("Set up with an agent")
  await click(await flip("Torrents"))
  await until(() => byText("button", "Set up with an agent") === undefined, "the other button")
  await click(await flip("Usenet"))
  await type("textarea", "Quiet at night")
  await click(await ready("Set up with an agent"))
  const wish = await until(
    () => (sent.find((s) => s.path.endsWith("/setup"))?.body as { wish: string } | undefined)?.wish,
    "the wish",
  )
  expect(wish).toStartWith("Quiet at night\n")
  expect(wish).toContain("usenet")
  expect(wish).toContain("torrents")
})

const refused = () => new Response(JSON.stringify({ code: "off" }), { status: 409 })

test("a part of a file nobody checked is switched on only with a tick", async () => {
  await open(`${HERE}/include?on=usenet`, {
    "/server-apps/films": films(),
    "POST /server-apps/check": (sent: Sent) => ({ ...answer(PARTS)(sent), checked: "changed" }),
  })
  await until(() => document.querySelector("[role=checkbox]"), "the tick")
  expect(has("A new program: “news”")).toBe(true)
  expect([...document.querySelectorAll("h2")].filter((h) => h.textContent === "What changes")).toHaveLength(1)
  expect(byText("button", "Switch on")).toBeUndefined()
})

test("two presses that are both refused lead back to what was looked at", async () => {
  await open(`${HERE}/include?on=usenet`, {
    "/server-apps/films": films(),
    "POST /server-apps/check": (sent: Sent) =>
      Object.keys(partsOf(sent) ?? {}).length > 1 ? refused() : answer(PARTS)(sent),
  })
  await ready("Switch on")
  const [torrents, series] = [await flip("Torrents"), await flip("Series")]
  const real = globalThis.fetch
  globalThis.fetch = (async (...at: Parameters<typeof fetch>) => {
    const got = await real(...at)
    if (!got.ok) await new Promise((done) => setTimeout(done, 60))
    return got
  }) as typeof fetch
  await click(torrents)
  await click(series)
  await until(() => byText("button:not(:disabled):not([aria-busy=true])", "Switch on") === undefined, "the wait")
  await ready("Switch on")
  expect([isOn("Torrents"), isOn("Series"), isOn("Usenet")]).toEqual([true, true, true])
})

test("a password typed for a part that went off again is not sent", async () => {
  const sent = await open(SHOP, {
    "/server-apps/films/setup": setup({ can: false, cannot: "agent", noWish: "agent" }),
    "POST /server-apps/check": (one: Sent) => {
      const c = answer(PARTS)(one)
      const key = { name: "news-key", ask: "The key of your news server", given: false }
      return { ...c, secrets: c.include.some((x) => x.id === "usenet" && x.use) ? [key] : [] }
    },
  })
  await click(await flip("Usenet"))
  await until(() => document.querySelector("input[type=password]"), "the question")
  await type("input[type=password]", "hidden")
  await click(await flip("Usenet"))
  await until(() => document.querySelector("input[type=password]") === null, "no question")
  await click(await ready("Install"))
  const body = await until(() => sent.find((s) => s.path.endsWith("/apply"))?.body, "the start")
  expect(JSON.stringify(body)).not.toContain("news-key")
})

test("Popcan does not set an app up alone past a choice nobody could hear", async () => {
  const sent = await open(SHOP, { "/server-apps/films/setup": setup({ own: true, noWish: "agent" }) })
  await until(() => byText("button:not([aria-busy=true])", /^Set up/), "the setup")
  await click(await flip("Usenet"))
  await click(await ready("Install"))
  await until(() => sent.some((s) => s.path.endsWith("/apply")), "the start")
  expect(sent.some((s) => s.path.endsWith("/setup"))).toBe(false)
  expect(sent.filter((s) => s.method === "PUT").map(partsOf)).toEqual([{ usenet: true }])
})

test("while an agent sets the app up its parts are only shown", async () => {
  await open(SHOP, { "/server-apps/films/setup": setup({ state: "working", chat: "chat_a" }) })
  await says("What to include")
  await until(() => document.querySelector("[role=switch]") === null, "no switch")
  expect(has("Together: 1.0 GB of memory")).toBe(true)
})

test("an app that does not fit is not given to an agent either", async () => {
  const offer = offered({ app: "films", title: "Films", include: PARTS, parts: 3, missing: ["memory"] })
  await open(SHOP, {
    "/server-shelf/films": offer,
    "/server-apps/films/setup": setup(),
    "POST /server-apps/check": (sent: Sent) => ({ ...answer(PARTS)(sent), room: { disk: 2 ** 40, memory: 600 * MB } }),
  })
  await until(() => byText("button:disabled", "Install"), "the button")
  expect(byText("button", "Set up with an agent")).toBeUndefined()
  await click(await flip("Series"))
  await click(await flip("Torrents"))
  await until(() => byText("button:not(:disabled)", "Set up with an agent"), "the agent")
})

test("a switch over the draft of an agent still says whose draft it is", async () => {
  const draft = { ...plan({ hash: "theirs" }), approved: 0, by: "token:helper" }
  await open(`${HERE}/include?on=usenet`, { "/server-apps/films": films({ asks: true, draft }) })
  await says("An agent prepared this, not you.")
})
