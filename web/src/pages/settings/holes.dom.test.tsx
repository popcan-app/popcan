import { afterEach, expect, test } from "bun:test"
import { serverAppsRemove, type Hole, type HolesReport, type HoleThing } from "../../api/api.gen"
import { t } from "../../i18n"
import { click, until } from "../../testing/dom"
import { useFailure } from "../../lib/act"
import { control, openPage, Refusal, says, there } from "../../testing/settings-page"
import type { BodyProps } from "./body"
import { Holes, OneHole } from "./holes"

let page: ReturnType<typeof openPage> | undefined
afterEach(async () => {
  page?.close()
  page = openPage(() => null, {})
  await serverAppsRemove({ app: "none" })
  page.close()
  page = undefined
})

const LOOKED = new Date(2026, 11, 5, 5, 12).getTime() / 1000

const hole = (over: Partial<Hole> = {}): Hole => ({
  aliases: [],
  attacked: false,
  ecosystem: "npm",
  fixed: "2.4.3",
  id: "GHSA-1",
  link: "https://osv.dev/vulnerability/GHSA-1",
  malicious: false,
  package: "page-table-reader",
  pinned: true,
  severity: "critical",
  urgent: true,
  version: "2.4.0",
  ...over,
})

const thing = (over: Partial<HoleThing> = {}): HoleThing => ({
  away: false,
  checked: LOOKED,
  do: "version",
  holes: [hole()],
  id: "price-watch",
  kind: "skill",
  name: "Price watch",
  notRead: [],
  packages: 31,
  private: 0,
  state: "open",
  unchecked: 0,
  ...over,
})
const clean = thing({ id: "popcan", kind: "popcan", name: "Popcan", holes: [], do: undefined, state: "none" })

const report = (over: Partial<HolesReport> = {}): HolesReport => ({
  attacks: LOOKED,
  checked: LOOKED,
  looking: false,
  on: true,
  things: [clean],
  tried: LOOKED,
  ...over,
})

const told = (Page: typeof Holes) => (props: BodyProps) => (
  <>
    <Page {...props} />
    <p>{useFailure()?.text}</p>
  </>
)
const List = told(Holes)
const One = told(OneHole)

const API = "/api/v1/holes"
const list = (over: Partial<HolesReport>, more: Record<string, unknown> = {}, narrow = false) => {
  page = openPage(
    List,
    { [`GET ${API}`]: report(over), ...more },
    { narrow, settings: { "holes.check": "true", "holes.agent": "false" } },
  )
}
const one = (over: Partial<HoleThing>, more: Record<string, unknown> = {}) => {
  const x = thing(over)
  page = openPage(One, { [`GET ${API}`]: report({ things: [x] }), ...more }, { item: `${x.kind}:${x.id}` })
}
const H = "settings.holes" as const

test("nothing open says that nobody knows all, and what was looked at", async () => {
  list({ things: [clean, thing({ state: "unchecked", holes: [], notRead: ["web"], private: 2 })] })
  await says(t(`${H}.none.text`))
  await click(await there(t(`${H}.seen`)))
  await says(t(`${H}.notRead`, { names: "web" }))
  await says(t(`${H}.private`, { count: 2 }))
  await says(t(`${H}.unseenText`))
})

for (const narrow of [false, true])
  test(`open ones stand first, small and hidden ones apart (${narrow ? "phone" : "desk"})`, async () => {
    const small = thing({ id: "b", name: "Recipe box", state: "quiet", do: undefined })
    const hidden = thing({ id: "c", name: "Train times", away: true })
    list({ things: [thing(), small, hidden] }, {}, narrow)
    await says(t(`${H}.open.title`, { count: 1, name: "Price watch" }))
    const row = await until(() => document.querySelector('a[href*="price-watch"]'), "the row")
    expect(row.getAttribute("href")).toBe("/settings/system/hole/skill%3Aprice-watch")
    expect(row.textContent).toContain(t(`${H}.do.version`))
    expect(document.querySelectorAll('a[href*="/system/hole/"]')).toHaveLength(1)
    await click(await there(t(`${H}.quiet`)))
    await says("Recipe box")
    await says(t(`${H}.state.hidden`))
  })

for (const problem of ["away", "answer", "things"] as const)
  test(`a look that did not finish says so: ${problem}`, async () => {
    list({ problem })
    await says(t(`${H}.blind.${problem}`, { when: "today, 05:12" }))
  })

test("before the first answer nothing is called fine", async () => {
  list({ checked: 0, problem: "away", things: [] })
  await says(t(`${H}.blind.never`))
  page?.close()
  list({ checked: 0, things: [] })
  await says(t(`${H}.first.title`))
})

test("turned off it says so and offers no look", async () => {
  list({ on: false, things: [] })
  await says(t(`${H}.off.text`))
  expect(control(t(`${H}.look`))).toBeUndefined()
})

test("a look and the switches reach the server", async () => {
  list({})
  await click(await there(t(`${H}.look`)))
  await click(await there(t(`${H}.agent.label`)))
  await click(await there(t(`${H}.check.label`)))
  await until(() => page?.asked.length === 3, "three changes")
  expect(page!.asked).toEqual([
    { method: "POST", path: `${API}/look`, body: undefined },
    { method: "PUT", path: "/api/v1/settings/holes.agent", body: { value: "true" } },
    { method: "PUT", path: "/api/v1/settings/holes.check", body: { value: "false" } },
  ])
})

test("an agent gets one hole and its chat stands there afterwards", async () => {
  let chat: string | undefined
  one(
    {},
    {
      [`GET ${API}`]: () => report({ things: [thing(chat ? { chat } : {})] }),
      [`POST ${API}/give`]: () => {
        chat = "chat_1"
        return { chat }
      },
    },
  )
  await says(t(`${H}.why.critical`))
  await says(t(`${H}.advice.version`))
  await click(await there(t(`${H}.give`)))
  await says(t(`${H}.agentHas`))
  await there(t(`${H}.chat`))
  expect(page!.asked).toEqual([{ method: "POST", path: `${API}/give`, body: { kind: "skill", id: "price-watch" } }])
})

for (const [code, word] of [
  ["off", "off"],
  ["nothing", "nothing"],
  ["no-agent", "noAgent"],
  ["busy", "busy"],
] as const)
  test(`an agent that cannot take it is said: ${code}`, async () => {
    one({}, { [`POST ${API}/give`]: new Refusal(409, { code, detail: "no" }) })
    await click(await there(t(`${H}.give`)))
    await says(t(`${H}.error.${word}`))
  })

test("hiding is asked and says that the hole stays", async () => {
  one({})
  await click(await there(t(`${H}.hide`)))
  await says(t(`${H}.hideText`, { name: "Price watch" }))
  expect(page!.asked).toEqual([])
  await click(await there(t(`${H}.hideDo`)))
  await until(() => location.pathname === "/settings/system/holes", "the list")
  expect(page!.asked[0]).toEqual({
    method: "POST",
    path: `${API}/put-away`,
    body: { kind: "skill", id: "price-watch" },
  })
})

test("what is worst is said first", async () => {
  one({ holes: [hole({ attacked: true, fixed: undefined })], do: "wait" })
  await says(t(`${H}.why.attacked`))
  await there(t(`${H}.giveWait`))
  await click(await there(t(`${H}.facts`)))
  await says(t(`${H}.fact.open`, { version: "2.4.0" }))
  await says(t(`${H}.fact.attacked`))
  page?.close()
  one({ holes: [hole({ malicious: true, fixed: undefined })], do: "remove" })
  await says(t(`${H}.why.malicious`))
  await says(t(`${H}.advice.remove`))
})

test("a hole of Popcan itself leads to its update and to no agent", async () => {
  one({ kind: "popcan", id: "popcan", name: "Popcan", do: "update" })
  await click(await there(t(`${H}.toPopcan`)))
  expect(location.pathname).toBe("/settings/system")
  expect(control(t(`${H}.give`))).toBeUndefined()
})

test("a hidden one says that it is still open, a closed one that nothing is known, a removed one that it is gone", async () => {
  one({ away: true })
  await says(t(`${H}.hidden`))
  expect(control(t(`${H}.hide`))).toBeUndefined()
  page?.close()
  one({ holes: [], state: "none", do: undefined })
  await says(t(`${H}.one.none`, { name: "Price watch" }))
  page?.close()
  page = openPage(One, { [`GET ${API}`]: report() }, { item: "skill:none" })
  await says(t(`${H}.one.goneText`))
})
