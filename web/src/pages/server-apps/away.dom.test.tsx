import { afterEach, expect, mock, test } from "bun:test"
import {
  serverAppsRemove,
  type ServerAppAway,
  type ServerAppAwayDetail,
  type ServerAppAwayLook,
  type ServerAppDetail,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { button, click, type Mounted, press, type, until } from "../../testing/dom"
import { main, server } from "../../testing/machines"
import { holding, named, openPage, restore, serve, setNarrow } from "../../testing/page"
import { copy, detail, job, serverApp } from "../../testing/server-apps"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({
  default: "",
}))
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

const setting = (key: string, value: string) => ({
  key,
  value,
  kind: "string",
  group: "x",
  isSet: true,
})
const settings = [
  setting("serverapps.enabled", "true"),
  setting("server.appsOrigin", "https://apps.example.org"),
  setting("machines.enabled", "true"),
]
const places = {
  "/backups-places": {
    items: [{ id: "p_disk", kind: "smb", name: "Disk at home" }],
  },
}

const says = (text: string) => until(() => document.body.textContent?.includes(text), text)
const silent = (text: string) => expect(document.body.textContent).not.toContain(text)
const radio = (name: string) => until(() => named(name, '[role="radio"]') ?? labelled(name), name)
const labelled = (name: string) =>
  [...document.querySelectorAll<HTMLElement>('[role="radio"]')].find((r) => {
    const by = r.getAttribute("aria-labelledby")?.split(" ") ?? []
    return (
      by.some((id) => document.getElementById(id)?.textContent?.startsWith(name)) ||
      r.closest("label")?.textContent?.startsWith(name) ||
      (r.id && document.querySelector(`label[for="${r.id}"]`)?.textContent?.startsWith(name))
    )
  })
const chosen = (name: string) => until(() => labelled(name)?.getAttribute("aria-checked") === "true", `${name} chosen`)
const unfold = async (label: string) => {
  const box = await until(() => named(label, '[role="combobox"]'), label)
  box.focus()
  await press("Enter")
}
const pick = async (label: string, option: string) => {
  await unfold(label)
  await click(await until(() => holding(option, '[role="option"]'), option))
}
const menu = async (name: string) => {
  await click(await until(() => document.querySelector('header button[aria-haspopup="menu"]'), "the menu"))
  await click(await until(() => named(name, '[role="menuitem"]'), name))
}

const look = (over: Partial<ServerAppAwayLook> = {}): ServerAppAwayLook => ({
  broken: false,
  copies: 2,
  days: 0,
  frees: 3e9,
  last: 1_000_000,
  noNew: false,
  onlyHere: false,
  places: ["p_disk"],
  shared: [],
  size: 3e9,
  ...over,
})

const away = (over: Partial<ServerAppAwayDetail> = {}): ServerAppAwayDetail => ({
  app: "notes",
  code: "",
  copied: 1_780_000_000,
  copies: [copy({ id: "c2", places: ["p_disk"], created: 1_780_000_000 }), copy({ id: "c1", places: ["p_disk"] })],
  copy: "c2",
  days: 0,
  going: false,
  icon: "",
  id: "a1",
  images: ["example.org/notes:2"],
  machine: "",
  missing: false,
  proved: true,
  put: 1_780_000_000,
  secrets: [],
  shared: [],
  size: 3e9,
  taken: false,
  title: "Notes",
  until: 1_787_776_000,
  was: "running",
  way: "",
  ...over,
})

const PUT = "/server-apps/notes/put-away"
const AWAY = "/server-apps-away/a1"
const TITLE = { title: "Notes" }

async function remove(
  answer: Partial<ServerAppAwayLook> | undefined,
  app: Partial<ServerAppDetail> = {},
  more: Answers = {},
) {
  const sent = serve({
    "/settings": settings,
    ...places,
    "/server-apps": [serverApp()],
    "/server-apps-away": [],
    "/server-apps/notes": detail(app),
    ...(answer && { [PUT]: look(answer) }),
    ...more,
  })
  page = await openPage("/apps/server/app/notes", Apps)
  await menu(t("serverapps.remove.title", TITLE).replace("?", ""))
  await says(t("serverapps.remove.text"))
  return sent
}

async function open(answer: Partial<ServerAppAwayDetail> | undefined, more: Answers = {}) {
  const sent = serve({
    "/settings": settings,
    ...places,
    "/server-apps": [],
    "/server-apps-away": [],
    ...(answer && { [AWAY]: away(answer) }),
    ...more,
  })
  page = await openPage("/apps/server/away/a1", Apps)
  return sent
}

for (const narrow of [false, true])
  test(`putting away is offered first and goes with how long it stays (${narrow ? "phone" : "desk"})`, async () => {
    setNarrow(narrow)
    const sent = await remove({ shared: ["Gallery"] }, {}, { [`POST ${PUT}`]: job({ kind: "putaway" }) })
    await chosen(t("serverapps.away.option"))
    await says("Disk at home")
    await says(t("serverapps.away.ask.shared"))
    await pick(t("serverapps.away.ask.days"), "1 year")
    await click(await button(t("serverapps.away.option")))
    await until(() => sent.length === 1, "the order")
    expect(sent).toEqual([{ method: "POST", path: PUT, body: { days: 365 } }])
    expect(location.pathname).toBe("/apps/server/app/notes")
  })

test("leaving its data here removes only the app", async () => {
  const sent = await remove({}, {}, { "DELETE /server-apps/notes": () => job({ kind: "remove" }) })
  await click(await radio(t("serverapps.remove.keep")))
  await click(await button(t("serverapps.remove.confirm")))
  await until(() => location.pathname === "/apps/server/mine", "the list")
  expect(sent).toEqual([{ method: "DELETE", path: "/server-apps/notes", body: undefined }])
})

test("deleting for good is asked a second time with the number of copies", async () => {
  let data: string | null = null
  const sent = await remove(
    {},
    {},
    {
      "DELETE /server-apps/notes": (_, url) => {
        data = url.searchParams.get("data")
        return job({ kind: "remove" })
      },
    },
  )
  await click(await radio(t("serverapps.remove.gone")))
  await click(await button(t("serverapps.remove.further")))
  await says(t("serverapps.remove.goneText", { count: 2 }))
  expect(sent).toEqual([])
  await click(await button(t("serverapps.away.delete")))
  await until(() => location.pathname === "/apps/server/mine", "the list")
  expect(data as string | null).toBe("true")
})

const at = { ask: "Uploads", bytes: 5, measured: 1 }
const buckets = [
  {
    ...at,
    bucket: "notes-files",
    kind: "outside" as const,
    slot: "files",
    storage: "sto_cloud",
    storageName: "Cloud",
  },
  {
    ...at,
    bucket: "notes-own",
    kind: "own" as const,
    slot: "own",
    storage: "sto_home",
    storageName: "Home",
  },
]

test("files in storages stay when an app is put away, and those at a provider go only when the owner says so", async () => {
  let asked = ""
  const gone: Answers = {
    "/buckets": [],
    "DELETE /server-apps/notes": (_, url) => {
      asked = url.search
      return job({ kind: "remove" })
    },
  }
  await remove({}, { buckets }, gone)
  await says(t("storage.removal.putAway", { name: "Cloud, Home" }))
  silent(t("storage.removal.delete"))
  await click(await radio(t("serverapps.remove.keep")))
  silent(t("storage.removal.putAway", { name: "Cloud, Home" }))
  silent(t("storage.removal.delete"))
  await click(await radio(t("serverapps.remove.gone")))
  await says(t("storage.removal.own", { name: "Home" }))
  await click(await radio(t("storage.removal.delete")))
  await click(await button(t("serverapps.remove.further")))
  await click(await button(t("serverapps.away.delete")))
  await until(() => location.pathname === "/apps/server/mine", "the list")
  expect(asked).toBe("?data=true&buckets=true")
})

test("deleting an app that was put away for good says what becomes of its files", async () => {
  await open({ buckets }, {})
  await says(t("storage.removal.putAway", { name: "Cloud, Home" }))
  await click(await button(t("serverapps.away.delete")))
  await says(t("storage.removal.goes", { name: "Home" }))
  await says(t("storage.removal.outsideStay", { name: "Cloud" }))
})

test("a copy that would stay on this server is not what is chosen first", async () => {
  await remove({ onlyHere: true, frees: 1e9 })
  await chosen(t("serverapps.remove.keep"))
  await says(t("serverapps.away.optionHintHereFrees", { frees: "1 GB", size: "3 GB" }).split(" of ")[0]!.slice(0, 40))
})

const PROBLEMS = {
  off: "off",
  place: "place",
  room: "room",
  machine: "machine",
  "no-data": "noData",
} as const
for (const [problem, word] of Object.entries(PROBLEMS))
  test(`putting away says why it is not possible: ${problem}`, async () => {
    await remove({ problem: problem as keyof typeof PROBLEMS })
    await says(t(`serverapps.away.problem.${word}`))
    await chosen(t("serverapps.remove.keep"))
    const option = await radio(t("serverapps.away.option"))
    expect(option.hasAttribute("disabled") || option.getAttribute("aria-disabled") === "true").toBe(true)
    const backups = named(t("serverapps.copies.toBackups"), "[role=dialog] button")
    expect(backups !== undefined).toBe(problem === "off" || problem === "place")
  })

test("when nothing is known about putting away the other two ways stay", async () => {
  await remove(undefined)
  await says(t("serverapps.away.problem.other"))
  await button(t("serverapps.remove.confirm"))
})

test("a broken app goes only once the owner says as it is", async () => {
  const sent = await remove({ broken: true }, {}, { [`POST ${PUT}`]: job({ kind: "putaway" }) })
  await chosen(t("serverapps.away.option"))
  await until(() => named(t("serverapps.away.option"), "[role=dialog] button:disabled"), "a button that waits")
  await click(await until(() => document.querySelector('[role="checkbox"]'), "the tick"))
  await click(await button(t("serverapps.away.option")))
  await until(() => sent.length === 1, "the order")
  expect(sent[0]?.body).toEqual({ days: 0, asIs: true })
})

for (const [code, why] of [
  ["copy", "serverapps.why.awayCopy"],
  ["disk", "serverapps.why.awayRoom"],
] as const)
  test(`an app that could not be put away stays, says why (${code}) and offers it again`, async () => {
    serve({
      "/settings": settings,
      ...places,
      "/server-apps/notes": detail({
        job: job({
          kind: "putaway",
          status: "back",
          code,
          steps: ["check", "copy"],
        }),
      }),
      [PUT]: look(),
    })
    page = await openPage("/apps/server/app/notes", Apps)
    await says(t("serverapps.job.back.putaway"))
    await says(t(why))
    await click(await button(t("serverapps.job.again")))
    await says(t("serverapps.away.asIs"))
  })

test("while it is put away the steps say until when nothing is lost", async () => {
  const steps = ["check", "warm", "copy", "prove", "switch", "remove", "sweep"]
  serve({
    "/settings": settings,
    "/server-apps/notes": detail({
      job: job({ kind: "putaway", step: "prove", steps }),
    }),
  })
  page = await openPage("/apps/server/app/notes", Apps)
  await says(t("serverapps.away.compare"))
  await says(t("serverapps.away.safe"))
  page.unmount()
  await open({
    way: "out",
    job: job({ kind: "putaway", step: "remove", steps }),
  })
  await says(t("serverapps.away.leaving"))
  expect(named(t("serverapps.away.bring"))).toBeUndefined()
})

test("the list keeps those that were put away and those whose data is here apart from the others", async () => {
  const row = away()
  const list: ServerAppAway[] = [row, { ...row, id: "a2", app: "wiki", title: "Wiki", way: "back" }]
  serve({
    "/settings": settings,
    "/server-apps": [
      serverApp({
        id: "old",
        title: "Old",
        state: "removed",
        disk: 2e9,
        address: "",
      }),
    ],
    "/server-apps-away": list,
  })
  page = await openPage("/apps/server/mine", Apps)
  await says(t("serverapps.list.away"))
  await says(t("serverapps.away.keptHereSize", { size: "" }).trim().slice(0, 20))
  const link = await until(() => named("Notes", "a"), "the row")
  expect(link.getAttribute("href")).toBe("/apps/server/away/a1")
  silent("Wiki")
})

test("the address of an app that was put away leads to its page", async () => {
  await open({})
  page?.unmount()
  serve({
    "/settings": settings,
    ...places,
    "/server-apps-away": [away()],
    [AWAY]: away(),
  })
  page = await openPage("/apps/server/app/notes", Apps)
  await until(() => location.pathname === "/apps/server/away/a1", "the page")
})

test("an app that is nowhere says so", async () => {
  serve({ "/settings": settings, "/server-apps-away": [] })
  page = await openPage("/apps/server/app/notes", Apps)
  await says(t("serverapps.app.gone"))
})

test("its page says where the last copy lies and changes how long it stays", async () => {
  const sent = await open({}, { [`PUT ${AWAY}/keep`]: away({ days: 365 }) })
  await says("Disk at home")
  await says(t("serverapps.away.proved"))
  await pick(t("serverapps.away.ask.days"), "1 year")
  await until(() => sent.length === 1, "the change")
  expect(sent[0]).toEqual({
    method: "PUT",
    path: `${AWAY}/keep`,
    body: { days: 365 },
  })
})

test("its page says while the last copy is not in all its places yet", async () => {
  await open({
    copies: [copy({ id: "c2", places: ["here"], waiting: ["p_disk"] })],
  })
  await says(t("backups.spot.onWay", { names: "Disk at home" }))
})

test("it comes back from another copy, on another server, with the passwords that are gone", async () => {
  const secret = {
    name: "DB",
    label: "Database",
    ask: "",
    given: true,
    gone: true,
  }
  const sent = await open(
    { secrets: [secret] },
    {
      "/machines": [main(), server()],
      [`POST ${AWAY}/bring`]: job({ kind: "restore" }),
      "/server-apps/notes": detail(),
    },
  )
  await click(await button(t("serverapps.away.bring")))
  await says(t("serverapps.away.bringText"))
  await until(() => named(t("serverapps.away.bringOn"), '[role="combobox"]'), "the servers")
  await pick(t("serverapps.away.bringOn"), "Attic")
  await unfold(t("serverapps.away.bringCopy"))
  await click(await until(() => document.querySelectorAll('[role="option"]')[1], "the older copy"))
  await until(() => document.querySelector('input[type="password"]'), "the password")
  expect(named(t("serverapps.away.bring"), "[role=dialog] button:disabled")).toBeDefined()
  await type("input[type=password]", "hunter2")
  await click(await until(() => named(t("serverapps.away.bring"), "[role=dialog] button:not(:disabled)"), "the button"))
  await until(() => location.pathname === "/apps/server/app/notes", "the app")
  expect(sent[0]?.body).toEqual({
    copy: "c1",
    machine: "m_attic",
    secrets: { DB: "hunter2" },
  })
})

test("deleting it for good is asked first", async () => {
  const sent = await open({}, { [`DELETE ${AWAY}`]: {} })
  await says(t("serverapps.away.text"))
  await menu(t("serverapps.away.delete"))
  await says(t("serverapps.away.deleteText"))
  expect(sent).toEqual([])
  await click(await button(t("serverapps.away.delete")))
  await until(() => location.pathname === "/apps/server/mine", "the list")
  expect(sent).toEqual([{ method: "DELETE", path: AWAY, body: undefined }])
})

test("a name that is taken and a copy out of reach are said, and only the first closes the way back", async () => {
  await open({ taken: true })
  await says(t("serverapps.away.takenText"))
  expect(named(t("serverapps.away.bring"))).toBeUndefined()
  page?.unmount()
  await open({ missing: true })
  await says(t("serverapps.away.missingText"))
})

test("a way back that failed says why and can be tried again", async () => {
  await open({ job: job({ kind: "restore", status: "back", code: "disk" }) })
  await says(t("serverapps.away.failedHint"))
  await button(t("serverapps.away.bring"))
})

test("one that is being deleted offers nothing, and one that is gone says so", async () => {
  await open({ going: true })
  await says(t("serverapps.away.goingText"))
  expect(named(t("serverapps.away.bring"))).toBeUndefined()
  page?.unmount()
  await open(undefined)
  await says(t("serverapps.away.done"))
})
