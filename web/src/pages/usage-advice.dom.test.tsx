import { afterEach, expect, mock, test } from "bun:test"
import { click, mount, until, type Mounted } from "../testing/dom"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { holding, named, openPage, restore, serve, setNarrow } = await import("../testing/page")
const { default: Usage } = await import("./usage")
const { default: Achievements } = await import("./achievements")
const { WeeklyHint } = await import("./usage-advice")
const { ModelRoles } = await import("./settings/agent-roles")

let app: Mounted | undefined

afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.replaceChildren()
  localStorage.clear()
  restore()
})

const says = (text: string) => until(() => document.body.textContent?.includes(text), text)

const row = (over: object) => ({
  kind: "model",
  subject: "claude",
  model: "large",
  requests: 4,
  input: 1_000_000,
  output: 100_000,
  cached: 0,
  written: 0,
  cost: 0,
  saved: 0,
  plan: 1_100_000,
  worth: 6_000_000,
  failed: 0,
  seconds: 0,
  ...over,
})
const report = {
  from: "2026-12-01",
  today: "2026-12-07",
  daily: [],
  dailyBudget: 0,
  tokensToday: 0,
  monthlyBudget: 0,
  monthCost: 0,
  pricesInvalid: false,
  prices: [],
  rows: [row({}), row({ kind: "chat", subject: "c1", label: "Parcels" })],
}
const model = (name: string, input: number, output: number, over: object = {}) => ({
  model: name,
  name: name === "large" ? "Large" : "Small",
  maker: "Example",
  aliases: [],
  can: [],
  levels: [],
  origin: "published",
  from: "2026-12-02",
  rates: { input, output },
  retired: false,
  tiers: [],
  ...over,
})
const published = {
  items: [
    model("large", 4e6, 2e7, { tiers: [{ above: 200_000, rates: { input: 8e6, output: 3e7 } }] }),
    model("small", 4e5, 2e6, { origin: "own" }),
  ],
  sources: [
    { name: "Example list", url: "https://list.example", license: "MIT", copyright: "The list", notice: "As is." },
    { name: "Odd list", url: "javascript:alert(1)", license: "MIT", copyright: "", notice: "" },
  ],
  changedAt: Date.UTC(2026, 11, 3) / 1000,
  invalid: false,
}
const advice = {
  items: [
    {
      connection: "claude",
      for: "quick",
      model: "small",
      name: "Small",
      level: "low",
      why: "It answers at once.",
      cost: 20_000,
      plan: true,
      checkedOn: "2026-09-01",
      old: true,
    },
    {
      connection: "openai",
      for: "everyday",
      model: "other",
      name: "Other",
      why: "It is steady.",
      plan: false,
      checkedOn: "2026-12-01",
      old: false,
    },
  ],
}
const claude = { id: "a1", kind: "external", provider: "claude", name: "Claude Code", model: "", default: true }
const openai = { id: "m1", kind: "model", provider: "openai", name: "Key", model: "big", default: false }
const answers = {
  "/settings": [],
  "/usage": report,
  "/usage/models": published,
  "/usage/advice": advice,
  "/agent/connections": [claude],
}

for (const narrow of [false, true])
  test(`usage shows prices with their source and day, and what a plan is worth (${narrow ? "phone" : "desk"})`, async () => {
    setNarrow(narrow)
    serve(answers)
    app = await openPage("/usage", Usage)
    await says("Prices from popcan.app, changed on December 3, 2026")
    await says("Worth about $6.00")
    await says("Requests of more than 200,000 input tokens")
    await says("Thank you to everyone who keeps these lists.")
    if (!narrow) {
      await says("Since December 2, 2026")
      await says("Yours")
    }
    expect([...document.querySelectorAll("a[target=_blank]")].map((a) => a.getAttribute("href"))).toEqual([
      "https://list.example",
    ])
    await click(await until(() => named("Licence: Example list"), "the licence"))
    await says("As is.")
    await says("It answers at once.")
    await says("Checked on September 1, 2026, so it may be out of date")
    expect(document.body.textContent).not.toContain("It is steady.")
  })

test("without a list from popcan.app the page says whose prices apply", async () => {
  serve({
    ...answers,
    "/usage/models": { items: [model("large", 1, 2, { origin: "builtin" })], sources: [], invalid: true },
    "/usage/advice": { items: [] },
  })
  app = await openPage("/usage", Usage)
  await says("No prices from popcan.app yet")
  await says("popcan.app has no advice yet.")
  await says("Your price list has an error, so it is left out.")
})

test("the model of a kind of work is taken from the advice with one press", async () => {
  const sent = serve({
    "/models/roles": [{ role: "agent", connection: "m1", model: "", usedModel: "big", local: false }],
    "/usage/advice": advice,
    "PUT /models/roles/agent": {},
  })
  app = mount(<ModelRoles connections={[claude, openai] as never} changes="" onChanged={() => undefined} />)
  await click(await until(() => holding("Change"), "change"))
  await says("Recommended")
  await click(await until(() => named("Use it: Other"), "use it"))
  await click(await until(() => named("Save"), "save"))
  await until(() => sent.length > 0, "the save")
  expect(sent).toEqual([{ method: "PUT", path: "/models/roles/agent", body: { connection: "m1", model: "other" } }])
})

const hint = {
  chat: "c1",
  label: "Parcels",
  model: "large",
  name: "Large",
  cost: 6_000_000,
  would: 600_000,
  instead: { ...advice.items[0], plan: false },
}

test("the hint of the server stands under its chat and is noted as seen", async () => {
  const sent = serve({ ...answers, "/usage/hint": { hint }, "POST /usage/hint/seen": {} })
  app = mount(<WeeklyHint chat="c1" />)
  await says("For short questions Small is enough")
  await says("“Parcels” cost about $6.00 in the last 7 days. With Small it would have cost about $0.60.")
  expect(sent).toEqual([expect.objectContaining({ method: "POST", path: "/usage/hint/seen" })])
})

test("another chat shows no hint and leaves it for later", async () => {
  const sent = serve({ ...answers, "/usage/hint": { hint } })
  app = mount(<WeeklyHint chat="c2" />)
  await Bun.sleep(20)
  expect(document.body.textContent).toBe("")
  expect(sent).toEqual([])
})

test("Usage shows the hint whichever chat it is about, and No more hints turns the setting off", async () => {
  const setting = { key: "usage.hints", value: "true", kind: "bool", group: "usage", default: "true" }
  const sent = serve({
    ...answers,
    "/settings": [setting],
    "/usage/hint": { hint },
    "POST /usage/hint/seen": {},
    "PUT /settings/usage.hints": {},
  })
  app = await openPage("/usage", Usage)
  await says("“Parcels” cost about")
  const flip = await until(() => named("Hint about dear chats", "[role=switch]"), "the switch")
  expect(flip.getAttribute("aria-checked")).toBe("true")
  await click(await until(() => named("No more hints"), "never"))
  const put = await until(() => sent.find((x) => x.method === "PUT"), "the setting")
  expect(put).toEqual({ method: "PUT", path: "/settings/usage.hints", body: { value: "false" } })
  expect(document.body.textContent).not.toContain("Parcels” cost about")
})

const achievement = {
  slug: "a",
  title: "Robot hands",
  description: "",
  category: "agents",
  tier: "bronze",
  points: 10,
  unlocked: false,
  secret: false,
  current: 3,
  target: 10,
}
const got = {
  ...achievement,
  slug: "b",
  title: "First look",
  unlocked: true,
  unlockedAt: "2026-01-02",
  current: 1,
  target: 1,
}
const board = { items: [achievement, got], identity: true, off: false, points: 10, maxPoints: 20, unlocked: 1 }

for (const on of [true, false])
  test(`achievements show progress only while statistics are ${on ? "on" : "on, and say why once"}`, async () => {
    serve({
      "/link/achievements": board,
      "/link": { enabled: true, pinned: true, identity: true, receives: [] },
      "/stats": { on, off: on ? undefined : "owner", erasing: false, firstAt: 0 },
    })
    app = await openPage("/achievements", Achievements)
    await says("Robot hands")
    await says(on ? "to the next level" : "Statistics are off on this server")
    await says("First look")
    expect(document.querySelector('[aria-label^="Robot hands: "]') !== null).toBe(on)
    expect(holding("Turn on")).toBeUndefined()
  })
