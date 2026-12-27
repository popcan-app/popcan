import { afterEach, expect, mock, test } from "bun:test"
import { serverAppsRemove, serverAppsRestart, type ServerAppDetail, type ServerShared } from "../../api/api.gen"
import { button, byText, click, mount, type Mounted, type, until } from "../../testing/dom"
import { useFailure } from "../../lib/act"
import { holding, named, openPage, restore, serve, setNarrow } from "../../testing/page"
import { main, server } from "../../testing/machines"
import { check, COMPOSE, copy, detail, job, offered, plan, serverApp, target } from "../../testing/server-apps"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { default: Apps } = await import("../apps")
const { tried } = await import("./bits")

let page: Mounted | undefined
afterEach(async () => {
  page?.unmount()
  page = undefined
  serve({ "DELETE /server-apps/none": {} })
  await serverAppsRemove({ app: "none" })
  restore()
})

const setting = (key: string, value: string) => ({ key, value, kind: "string", group: "x", isSet: true })
const settings = (on = true, origin = "https://apps.example.org") => [
  setting("serverapps.enabled", String(on)),
  setting("server.appsOrigin", origin),
]
const says = (text: string) => until(() => document.body.textContent?.includes(text), text)
const link = (name: string) => until(() => named(name, "a"), name)
const flip = (name: string) => until(() => named(name, '[role="switch"]'), name)
const box = () => until(() => document.querySelector<HTMLElement>('[role="checkbox"]'), "the tick")

async function app(
  answers: Partial<ServerAppDetail>,
  more: Parameters<typeof serve>[0] = {},
  path = "/apps/server/app/notes",
) {
  const sent = serve({ "/settings": settings(), "/server-apps/notes": detail(answers), ...more })
  page = await openPage(path, Apps)
  return sent
}

async function paste(answers: Parameters<typeof serve>[0]) {
  const sent = serve({ "/settings": settings(), "/server-apps": [], ...answers })
  page = await openPage("/apps/server/file", Apps)
  await type("textarea", COMPOSE)
  await click(await button("Check it"))
  return sent
}

test("with the setting off there is no part for the server", async () => {
  serve({ "/settings": settings(false), "/server-apps": [serverApp()] })
  page = await openPage("/apps/server", Apps)
  await until(() => location.pathname === "/apps", "the apps of the phone")
  expect(byText("[role=tab]", "On the server")).toBeUndefined()
  expect(document.body.textContent).not.toContain("Notes")
})

test("the list says what each app does and opens it in a tab of its own", async () => {
  serve({
    "/settings": settings(),
    "/server-apps": [
      serverApp(),
      serverApp({ id: "photos", title: "Photos", state: "draft", asks: true, address: "" }),
      serverApp({ id: "old", title: "Old", state: "removed", address: "" }),
      serverApp({ id: "wiki", title: "Wiki", state: "stopped", job: job({ kind: "start" }) }),
    ],
  })
  page = await openPage("/apps/server", Apps)
  const open = await link("Open: Notes")
  expect(open.getAttribute("href")).toBe("https://notes.apps.example.org")
  expect(open.getAttribute("target")).toBe("_blank")
  for (const text of ["Runs", "Asks for your yes", "Starting", "Kept data"]) await says(text)
  expect(document.querySelectorAll('a[href^="https:"]')).toHaveLength(1)
})

test("a refused line is shown at its place with a plain sentence", async () => {
  const lines = [
    {
      answer: "refused",
      code: "full-rights",
      column: 5,
      detail: "",
      file: "compose.yaml",
      line: 5,
      path: "services.web.privileged",
      service: "web",
    },
  ]
  const sent = await paste({ "POST /server-apps/check": check({ plan: undefined, lines }) })
  await says("One line cannot stay")
  await says("Line 5. The app wants full power over the server.")
  expect(document.querySelector("[data-fault]")?.textContent).toContain("privileged: true")
  expect(sent.map((s) => s.path)).toEqual(["/server-apps/check"])
  await type("textarea", COMPOSE.replace("    privileged: true\n", ""))
  expect(document.querySelector("[data-fault]")).toBeNull()
})

test("an app that asks for more needs a tick, then it is kept and started", async () => {
  const wishes = [{ code: "shared-folder", service: "web", subject: "photos", write: true }]
  const answer = check({ plan: plan({ wishes, needsOwner: true }) })
  const sent = await paste({
    "POST /server-apps/check": answer,
    "PUT /server-apps/notes/draft": answer,
    "POST /server-apps/notes/apply": { asks: false, job: job() },
    "/server-apps/notes": detail({ state: "installing", plan: "", job: job({ bytes: 50, total: 100 }) }),
  })
  await says("Notes can be installed")
  await says("See, change and delete the files in the shared folder “photos”")
  await click(await button("Install"))
  await says("Tick this first if you agree.")
  expect(sent).toHaveLength(1)
  await click(await box())
  await click(await button("Install"))
  await until(() => location.pathname === "/apps/server/app/notes", "the page of the app")
  expect(sent.slice(1)).toEqual([
    { method: "PUT", path: "/server-apps/notes/draft", body: { compose: COMPOSE } },
    { method: "POST", path: "/server-apps/notes/apply", body: { plan: "h1", yes: true } },
  ])
  await says("You can leave this page.")
  expect(document.querySelector('[role="progressbar"]')?.getAttribute("aria-valuenow")).toBe("50")
})

test("a plan that means something else by now is shown again", async () => {
  const sent = await paste({
    "POST /server-apps/check": check(),
    "PUT /server-apps/notes/draft": check({ plan: plan({ hash: "h2" }) }),
  })
  await click(await button("Install"))
  await says("Look once more, please.")
  expect(sent.some((s) => s.path.endsWith("/apply"))).toBe(false)
})

test("a file without a name, values and a password are asked for one after the other", async () => {
  const missing = {
    answer: "refused",
    code: "missing",
    column: 1,
    detail: "name",
    file: "compose.yaml",
    line: 1,
    path: "",
    service: "",
  }
  let asked = 0
  const answer = check({ secrets: [{ name: "KEY", ask: "Key of the mail server", given: false }] })
  const sent = await paste({
    "POST /server-apps/check": () => {
      asked += 1
      if (asked === 1) return check({ app: "", title: "", plan: undefined, lines: [missing] })
      return asked === 2 ? check({ plan: undefined, unanswered: ["ZONE"] }) : answer
    },
    "PUT /server-apps/notes/draft": answer,
    "POST /server-apps/notes/apply": { asks: false, job: job() },
    "/server-apps/notes": detail(),
  })
  await says("What should the app be called?")
  await type("input", "notes")
  await click(await button("Continue"))
  await says("ZONE")
  await type("input", "north")
  await click(await button("Continue"))
  await says("Key of the mail server")
  await type('input[type="password"]', "hush")
  await click(await button("Install"))
  await until(() => sent.some((s) => s.path.endsWith("/apply")), "the start")
  const files = { compose: COMPOSE, override: '{\n  "name": "notes"\n}\n', answers: { ZONE: "north" } }
  expect(sent[1]?.body).toEqual({ compose: COMPOSE, override: files.override })
  expect(sent.at(-2)?.body).toEqual(files)
  expect(sent.at(-1)?.body).toEqual({ plan: "h1", secrets: { KEY: "hush" } })
})

test("a name that is in use is asked for again", async () => {
  await paste({ "/server-apps": [serverApp()], "POST /server-apps/check": check() })
  await says("You have an app with this name already.")
})

test("an app that does not fit into the memory is not started but can be made smaller", async () => {
  const small = check({ room: { disk: 40 * 2 ** 30, memory: 100 * 2 ** 20 } })
  const sent = await paste({ "POST /server-apps/check": small })
  await says("There is not enough memory for it")
  expect(byText("button", "Install")?.hasAttribute("disabled")).toBe(true)
  await click(await button("Change its memory"))
  await type("input", "64")
  await click(await button("Look at the change"))
  await until(() => sent.length === 2, "a second check")
  expect(JSON.stringify(sent[1]?.body)).toContain(`${64 * 2 ** 20}b`)
})

const GB = 2 ** 30
const places = [
  {
    machine: "here",
    name: "Home",
    main: true,
    room: { disk: 40 * GB, memory: 2 * GB },
    problems: [{ code: "shared" as const, hard: true, subject: "Media" }],
  },
  { machine: "attic", name: "Attic", main: false, room: { disk: 80 * GB, memory: 3 * GB }, problems: [] },
  { machine: "cellar", name: "Cellar", main: false, room: { disk: 9 * GB, memory: 4 * GB }, problems: [] },
]

const radio = (name: string) => until(() => holding(name, '[role="radio"]'), name)

test("the owner chooses the server of a new app, and hears why one does not do", async () => {
  const answer = check({ places })
  const sent = await paste({
    "POST /server-apps/check": answer,
    "PUT /server-apps/notes/draft": answer,
    "POST /server-apps/notes/apply": { asks: false, job: job() },
    "/server-apps/notes": detail(),
  })
  await says("Where should it run?")
  await says("The shared folder “Media” is used by an app on another server")
  expect((await radio("Home")).hasAttribute("disabled")).toBe(true)
  expect((await radio("Attic")).getAttribute("aria-checked")).toBe("true")
  await click(await radio("Cellar"))
  await click(await button("Install"))
  await until(() => sent.some((s) => s.path.endsWith("/apply")), "the start")
  expect(sent.at(-1)?.body).toEqual({ plan: "h1", machine: "cellar" })
})

test("an app that fits on no server is not started", async () => {
  const problems = [{ code: "memory" as const, hard: true, need: GB, have: 1 }]
  await paste({ "POST /server-apps/check": check({ places: places.map((p) => Object.assign({}, p, { problems })) }) })
  await says("It fits on none of your servers now.")
  await says("nothing is left")
  expect(byText("button", "Install")?.hasAttribute("disabled")).toBe(true)
})

test("an app on another server says which, also while that one does not answer", async () => {
  await app({ server: "Attic", machine: "attic", code: "away" })
  await says("On Attic")
  await says("Attic does not answer.")
})

test("without an address for apps the owner hears it before the installation", async () => {
  await paste({ "/address/apps": { way: "none", problems: ["public"], apps: [] }, "POST /server-apps/check": check() })
  await says("Apps stay closed here, because others could read your passwords on the way.")
  await click(await button("Set up a secure address"))
  await until(() => location.pathname === "/settings/address/cloudflare", "the settings of the address")
})

test("the address of apps is set and taken back", async () => {
  const sent = serve({
    "/settings": settings(true, "https://old.example"),
    "PUT /settings/server.appsOrigin": {},
    "DELETE /settings/server.appsOrigin": {},
  })
  page = await openPage("/apps/server/settings", Apps)
  await click(await button("Change"))
  await type('input[type="url"]', "https://apps.example.org/")
  await click(await button("Save"))
  await until(() => sent.length === 1, "the new address")
  expect(sent[0]?.body).toEqual({ value: "https://apps.example.org" })
})

test("what apps of others mean is said once, before the switch goes on", async () => {
  const sent = serve({ "/settings": settings(), "PUT /settings/serverapps.enabled": {} })
  page = await openPage("/apps/server/settings", Apps)
  await click(await flip("Apps on the server"))
  await says("All apps stop and their addresses no longer open.")
  expect(sent).toEqual([])
  await click(await button("Turn off"))
  await until(() => sent.length === 1, "the switch")
  expect(sent[0]?.body).toEqual({ value: "false" })
})

test("a running app is stopped, restarted and opened from its page", async () => {
  const sent = await app(
    {},
    { "POST /server-apps/notes/stop": job({ kind: "stop" }), "POST /server-apps/notes/restart": job() },
  )
  await link("Open")
  await click(await button("Restart"))
  await click(await button("Stop"))
  await until(() => sent.length === 2, "both")
  expect(sent.map((s) => s.path)).toEqual(["/server-apps/notes/restart", "/server-apps/notes/stop"])
})

test("a job that failed for want of memory says how much and leads to the limits", async () => {
  await app({
    state: "stopped",
    address: "",
    job: job({ kind: "start", status: "failed", code: "memory", missing: 300 * 2 ** 20 }),
  })
  await says("The app did not start")
  await says("more is needed")
  serve({
    "/settings": settings(),
    "/server-apps/notes": detail(),
    "POST /server-apps/check": check(),
  })
  await click(await button("Change its memory"))
  await says("Memory of “web”")
})

test("a machine that does not answer is said, and an old failure is not once the app runs", async () => {
  await app({ code: "away" })
  await says("does not answer")
  page?.unmount()
  await app({ job: job({ status: "failed", code: "unhealthy" }) })
  await says("Look after it")
  expect(document.body.textContent).not.toContain("could not be installed")
})

test("a full disk is said in plain words", async () => {
  await app({ state: "failing", plan: "", job: job({ status: "back", code: "disk" }) })
  await says("The app was not installed")
  await says("The server's disk is nearly full.")
  await button("Try again")
})

test("removing keeps the data unless the owner says otherwise", async () => {
  const gone = { "/server-apps": [], "DELETE /server-apps/notes": () => job({ kind: "remove" }) }
  const sent = await app({}, gone)
  await click(await button("Remove"))
  await says("You can bring the app back later as it was.")
  const data = await until(() => document.querySelectorAll<HTMLElement>('[role="radio"]')[1], "the second choice")
  await click(data)
  await click(await button("Remove and delete"))
  await until(() => location.pathname === "/apps/server", "the list")
  expect(sent).toEqual([{ method: "DELETE", path: "/server-apps/notes", body: undefined }])
})

test("a removed app comes back with the plan it had", async () => {
  const sent = await app(
    { state: "removed", plan: "", address: "", draft: plan({ hash: "h9" }) },
    { "POST /server-apps/notes/apply": { asks: false, job: job() } },
    "/apps/server/app/notes/change",
  )
  await click(await button("Bring it back"))
  await until(() => sent.length === 1, "the start")
  expect(sent[0]?.body).toEqual({ plan: "h9", again: true })
})

test("a change an agent prepared is shown with what grows", async () => {
  const changes = [
    { what: "outside", service: "web", subject: "", old: "false", new: "true", weight: "more" },
    { what: "image-version", service: "web", subject: "", old: "a", new: "example.org/notes:3", weight: "same" },
  ]
  const next = plan({ hash: "h2", changes, needsOwner: true, asked: 1, by: "token:t1" })
  const sent = await app(
    { asks: true, draft: next },
    {
      "POST /server-apps/check": check({ plan: next }),
      "POST /server-apps/notes/apply": { asks: false, job: job({ kind: "change" }) },
    },
    "/apps/server/app/notes/change",
  )
  await says("Another version of “web”: example.org/notes:3")
  await says("Skip Popcan's sign-in for visitors from outside your home too")
  await says("An agent prepared this")
  await click(await box())
  await click(await button("Apply the change"))
  await until(() => sent.length === 2, "the change")
  expect(sent[1]).toEqual({
    method: "POST",
    path: "/server-apps/notes/apply",
    body: { plan: "h2", yes: true },
  })
})

test("a change can be refused, and the app keeps the file it runs from", async () => {
  const next = plan({ hash: "h2", needsOwner: true, asked: 1, by: "token:t1" })
  const sent = await app(
    { asks: true, draft: next },
    { "POST /server-apps/check": check({ plan: next }), "DELETE /server-apps/notes/draft": detail() },
    "/apps/server/app/notes/change",
  )
  await click(await button("Refuse the change"))
  await says("Keep Notes as it is?")
  expect(sent.some((s) => s.method === "DELETE")).toBe(false)
  await click(await until(() => byText('[role$="dialog"] button', "Refuse the change"), "the confirmation"))
  await until(() => sent.some((s) => s.method === "DELETE"), "the refusal")
})

test("an app that starts, its size and a part that ran out of memory are said", async () => {
  const [web] = detail().services
  if (!web) throw new Error("no part")
  await app({ state: "starting", disk: 3 * 2 ** 20, services: [{ ...web, outOfMemory: true }] })
  await says("Starts")
  await says("On the disk")
  await says("a process in it was ended")
  await button("Stop")
})

test("the log is read by part", async () => {
  const asked: string[] = []
  await app(
    {},
    {
      "/server-apps/notes/logs": (_: unknown, url: URL) => {
        asked.push(url.search)
        return { lines: [{ at: "2026-12-26T00:00:00Z", error: true, service: "web", text: "no such table" }] }
      },
    },
    "/apps/server/app/notes/log",
  )
  await says("no such table")
  expect(asked[0]).toBe("?most=500")
})

test("the settings of an app are looked at before they are used", async () => {
  const sent = await app({}, { "POST /server-apps/check": check() }, "/apps/server/app/notes/settings")
  await says("Name in the address")
  expect(named("From outside too", '[role="switch"]')).toBeUndefined()
  await click(await flip("Popcan's sign-in stands before it"))
  await click(await flip("From outside too"))
  await click(await button("Look at the change"))
  await until(() => sent.length === 2, "the second check")
  const body = sent[1]?.body as { override: string; app: string }
  expect(body.app).toBe("notes")
  expect(JSON.parse(body.override)).toEqual({
    "x-popcan": { version: 1, web: { service: "web", port: 80, name: "notes", outside: true, signin: "app" } },
  })
})

test("on a narrow screen the page of an app is whole", async () => {
  setNarrow(true)
  await app({ card: { kind: "password", login: "admin", seen: 1 }, secrets: [{ name: "KEY", ask: "", given: true }] })
  for (const text of ["admin", "Password “KEY”", "Look after it", "What the app itself writes"]) await says(text)
})

const several = {
  "/settings": [...settings(), setting("machines.enabled", "true")],
  "/machines": [main(), server()],
}
const dialog = '[role$="dialog"] '
const inDialog = (name: string) => until(() => byText(`${dialog}button`, name), name)
const refused = (code: string) =>
  mockAnswer(new Response(JSON.stringify({ code, detail: "no" }), { status: code === "not-built" ? 501 : 409 }))

/** Answers one path with a refusal and leaves the others to what serves them. */
function mockAnswer(answer: Response) {
  return (path: string) => {
    const before = globalThis.fetch
    globalThis.fetch = ((input: RequestInfo | URL, init?: RequestInit) =>
      new URL(input instanceof Request ? input.url : String(input), "http://localhost").pathname === `/api/v1${path}`
        ? Promise.resolve(answer.clone())
        : before(input, init)) as typeof fetch
  }
}

test("an app moves to the chosen server, with what it takes said before", async () => {
  const sent = await app(
    {},
    {
      ...several,
      "/server-apps/notes/targets": [
        target({ machine: "m_living", name: "Living room", main: true, here: true }),
        target({
          machine: "m_small",
          name: "Small",
          problems: [{ code: "disk", hard: true, need: 90 * GB, have: GB }],
        }),
        target(),
      ],
      "POST /server-apps/notes/move": job({ kind: "move" }),
    },
    "/apps/server/app/notes/move",
  )
  await says("It runs on Living room now.")
  expect(holding("Living room", '[role="radio"]')).toBeUndefined()
  expect((await radio("Small")).hasAttribute("disabled")).toBe(true)
  for (const text of ["640 MB", "about 2 minutes", "about 20 seconds", "stopped on Living room for 7 days"])
    await says(text)
  expect(document.body.textContent).not.toContain("This may take too long")
  await click(await button("Move"))
  await until(() => location.pathname === "/apps/server/app/notes", "the page of the app")
  expect(sent).toEqual([{ method: "POST", path: "/server-apps/notes/move", body: { machine: "m_attic" } }])
})

test("a copy that takes longer than a day is said before the move", async () => {
  await app(
    {},
    { ...several, "/server-apps/notes/targets": [target({ seconds: 130_000 })] },
    "/apps/server/app/notes/move",
  )
  await says("This may take too long")
  await says("copying takes about 36 hours")
})

for (const [shared, text] of [
  [["Media", "Papers"], "no other app uses them: Media, Papers. On Living room they are deleted after 7 days."],
  [["."], "All shared folders go with it, as no other app uses them. They stay on Living room too."],
] as const)
  test(`a move says what becomes of shared folders: ${shared.join(", ")}`, async () => {
    const here = target({ machine: "m_living", name: "Living room", here: true })
    await app(
      {},
      { ...several, "/server-apps/notes/targets": [here, target({ shared: [...shared] })] },
      "/apps/server/app/notes/move",
    )
    await says(text)
  })

test("another main version of a database needs the tick", async () => {
  const image = "docker.io/library/postgres"
  const changes = [
    { what: "database-version", service: "db", subject: "", old: `${image}:16`, new: `${image}:17`, weight: "risk" },
  ]
  const next = plan({ hash: "h2", changes, needsOwner: true })
  const sent = await app(
    { asks: true, draft: next },
    {
      "POST /server-apps/check": check({ plan: next }),
      "POST /server-apps/notes/apply": { asks: false, job: job({ kind: "change" }) },
    },
    "/apps/server/app/notes/change",
  )
  await says(`The database “db” gets another main version: ${image}:16 before, ${image}:17 now.`)
  await click(await button("Apply the change"))
  await says("Tick this first")
  await click(await box())
  await click(await button("Apply the change"))
  await until(() => sent.length === 2, "the change")
  expect(sent[1]?.body).toEqual({ plan: "h2", yes: true })
})

test("what this version cannot do yet is said and not asked for again", async () => {
  for (const [part, path] of [
    ["move", "/server-apps/notes/targets"],
    ["copies", "/server-apps/notes/copies"],
    ["versions", "/server-apps/notes/versions"],
  ] as const) {
    serve({ ...several, "/server-apps/notes": detail() })
    refused("not-built")(path)
    page = await openPage(`/apps/server/app/notes/${part}`, Apps)
    await says("This version of Popcan cannot do this yet.")
    page.unmount()
  }
})

test("a move is said in phases and stopped only after a question", async () => {
  const steps = ["check", "pull", "prepare", "warm", "stop", "last", "compare", "trial", "switch", "confirm", "sweep"]
  const moving = job({ kind: "move", step: "warm", steps, from: "", to: "m_attic", bytes: 290, total: 640 })
  const sent = await app({ job: moving }, { ...several, "POST /server-jobs/j1/stop": { ...moving, stopping: true } })
  for (const text of ["Moving", "Get everything ready on Attic", "290 B of 640 B", "You can go on using the app."])
    await says(text)
  expect(document.querySelectorAll("ol > li")).toHaveLength(5)
  expect(document.querySelector('[aria-current="step"]')?.textContent).toContain("Copy while you go on using it")
  await click(await button("Stop the move"))
  await says("Notes stays on Living room as it is.")
  expect(sent).toEqual([])
  await click(await inDialog("Stop the move"))
  await until(() => sent.length === 1, "the stop")
})

test("a move that has changed the server waits and can no longer be stopped", async () => {
  const steps = ["trial", "switch", "confirm", "sweep"]
  await app({ job: job({ kind: "move", step: "confirm", steps, to: "m_attic", code: "away" }) }, several)
  await says("The app has moved already.")
  expect(byText("button", "Stop the move")).toBeUndefined()
})

test("a move that went back says why and offers another try", async () => {
  await app({ job: job({ kind: "move", status: "back", code: "unhealthy", ended: 2 }) }, several)
  await says("The app stays on its server")
  await says("Popcan put everything back as it was before.")
  await click(await button("Try again"))
  await until(() => location.pathname === "/apps/server/app/notes/move", "the move")
})

const way = { since: 1_000_000, until: 1_604_800, machine: "", loses: false }

test("going back from a move loses nothing, and from an update it says what is lost", async () => {
  const sent = await app(
    { machine: "m_attic", back: { ...way, kind: "move" } },
    { ...several, "POST /server-apps/notes/back": job({ kind: "move" }) },
  )
  await click(await until(() => named("Go back to Living room"), "the way back"))
  await says("Move Notes back?")
  await says("What you did since the move comes along.")
  await click(await inDialog("Go back"))
  await until(() => sent.length === 1, "the way back")
  expect(sent[0]?.path).toBe("/server-apps/notes/back")
  page?.unmount()
  await app({ back: { ...way, kind: "update", loses: true } })
  await click(await until(() => named("Go back to the version from before"), "the version from before"))
  await says("What was added since then is lost.")
})

test("an app of a lost server is offered its copy first, and never an empty start", async () => {
  const sent = await app(
    { state: "failing", code: "lost", machine: "m_gone" },
    {
      ...several,
      "/server-apps/notes/copies": { copies: [copy()], plan: { preset: "light", places: [] } },
      "POST /server-apps/notes/restore": job({ kind: "restore" }),
    },
  )
  await says("The server of this app is gone")
  await click(await button("Bring it back from the copy"))
  await until(() => sent.length === 1, "the restore")
  expect(sent[0]).toMatchObject({ path: "/server-apps/notes/restore", body: { copy: "c1" } })
  expect(byText("button", "Start it empty")).toBeUndefined()
  expect(document.querySelectorAll('[role="group"].border-warn')).toHaveLength(1)
})

test("an app says that its files in shared folders are in no copy", async () => {
  await app({ shared: ["."], sharedDisk: 3 * 2 ** 30 })
  await says("Its files are in all shared folders")
  await says("No copy has these files")
  await says("3.0 GB")
})

const files = (more: Partial<ServerShared> = {}): ServerShared => ({
  copies: [],
  free: 40 * 2 ** 30,
  gone: false,
  machine: "",
  name: "",
  plan: { preset: "off", places: [] },
  size: 3 * 2 ** 30,
  ...more,
})

test("FileBrowser offers to back up the shared folders, with their size and the free space first", async () => {
  const sent = await app(
    { shared: ["."] },
    {
      "/server-shared": [files()],
      "PUT /server-shared/plan": [files({ plan: { preset: "light", places: [] } })],
    },
  )
  await says("They take 3.0 GB, and 40 GB is free for backups.")
  await click(await button("Back up shared folders too"))
  await says("Free for backups")
  await click(await inDialog("Save"))
  await until(() => sent.length === 1, "the plan")
  expect(sent[0]).toEqual({
    method: "PUT",
    path: "/server-shared/plan",
    body: { machine: "", preset: "light", places: [] },
  })
  page?.unmount()
  await app({ shared: ["."] }, { "/server-shared": [files({ plan: { preset: "light", places: [] } })] })
  await says("Popcan copies these files with your other backups.")
  expect(byText("button", "Back up shared folders too")).toBeUndefined()
})

test("the first card of an app offers it too", async () => {
  await app(
    { shared: ["."], first: true, card: { kind: "password", login: "me", refused: false, seen: 0 } },
    { "/server-apps": [serverApp()], "/server-shared": [files()] },
  )
  await click(await button("Open"))
  await until(
    () => document.querySelector('[role="dialog"]')?.textContent?.includes("Back up shared folders too"),
    "it",
  )
})

test("files of shared folders come back only where the owner says", async () => {
  const sent = serve({
    "/settings": settings(),
    "/server-shared": [files({ copies: [copy({ unread: 2 })], plan: { preset: "light", places: [] } })],
    "POST /server-shared/restore": {},
  })
  page = await openPage("/apps/server/shared", Apps)
  await says("2 files could not be read")
  await click(await until(() => byText("button", "Bring back"), "the copy"))
  const go = await inDialog("Bring back")
  expect((go as HTMLButtonElement).disabled).toBe(true)
  await click(await radio("Over what is there"))
  await says("replaced and lost")
  await click(await inDialog("Bring back"))
  await until(() => sent.length === 1, "the restore")
  expect(sent[0]).toEqual({
    method: "POST",
    path: "/server-shared/restore",
    body: { copy: "c1", from: "", to: "", how: "over" },
  })
})

test("the page of copies says which files are in none", async () => {
  await app(
    { shared: ["Films", "Music"] },
    { "/server-apps/notes/copies": { copies: [copy()], plan: { preset: "light", places: [] } } },
    "/apps/server/app/notes/copies",
  )
  await says("It has files in shared folders: Films and Music")
})

test("an app of a lost server says that it can start where it was before", async () => {
  await app({ state: "failing", code: "lost", machine: "m_gone", back: { ...way, kind: "move", loses: true } }, several)
  await says("The app can start again on Living room")
  await click(await until(() => named("Go back to Living room"), "the way back"))
  await says("Start Notes as it was")
  await says("turn it off first")
})

test("an update shows what is new and what changes, and needs a tick when the app gets more", async () => {
  const hash = "a".repeat(64)
  const changes = [{ what: "outside", service: "web", subject: "", old: "false", new: "true", weight: "more" as const }]
  const found = {
    versions: [
      { service: "web", image: "example.org/notes:2", tag: "3", digest: "d", kind: "big" as const, looked: 1 },
      { service: "db", image: "example.org:5000/db", tag: "", digest: "", looked: 1 },
      { service: "mail", image: "example.org/mail:1", tag: "", digest: "", code: "away", looked: 1 },
    ],
    plan: plan({ hash, changes, needsOwner: true }),
  }
  const sent = await app(
    {},
    { "/server-apps/notes/versions": found, "POST /server-apps/notes/update": job({ kind: "update" }) },
    "/apps/server/app/notes/versions",
  )
  await says("There is a new version of Notes")
  for (const text of ["A big step, from 2 to 3.", "Nothing new", "does not answer", "For 7 days you can go back"])
    await says(text)
  await click(await button("Update"))
  await says("Tick this first if you agree.")
  expect(sent).toEqual([])
  await click(await box())
  await click(await button("Update"))
  await until(() => location.pathname === "/apps/server/app/notes", "the page of the app")
  expect(sent).toEqual([{ method: "POST", path: "/server-apps/notes/update", body: { plan: hash, yes: true } }])
})

test("the owner lets an app update by itself, and reads what its maker says", async () => {
  const notes = "https://example.org/notes/news"
  const versions = [{ service: "web", image: "example.org/notes:2", tag: "", digest: "", looked: 1, notes }]
  const sent = await app(
    {},
    {
      "/server-apps/notes/versions": { versions, alone: false },
      "PUT /server-apps/notes/versions/alone": { versions, alone: true },
    },
    "/apps/server/app/notes/versions",
  )
  const alone = await until(() => document.querySelector<HTMLElement>('[role="switch"]'), "the switch")
  expect(document.querySelector(`a[href="${notes}"]`)).not.toBeNull()
  await click(alone)
  await until(() => document.querySelector('[role="switch"][aria-checked="true"]'), "the switch on")
  expect(sent).toEqual([{ method: "PUT", path: "/server-apps/notes/versions/alone", body: { alone: true } }])
})

const held = { preset: "light" as const, places: [] }
const places2 = {
  items: [
    { id: "here", kind: "here", used: true },
    { id: "nas", kind: "sftp", name: "Hallway", used: true },
  ],
}

test("a copy is brought back with a copy of now, and one is deleted after a question", async () => {
  const sent = await app(
    {},
    {
      "/backups-places": places2,
      "/server-apps/notes/copies": {
        copies: [
          copy({ places: ["here", "nas"] }),
          copy({
            id: "c0",
            created: 900_000,
            places: ["here"],
            waiting: ["nas"],
            plan: "old",
            images: ["example.org/notes:1"],
            trigger: "before-update",
          }),
          copy({ id: "c9", created: 800_000, status: "failed", size: 0 }),
        ],
        plan: held,
      },
      "POST /server-apps/notes/restore": job({ kind: "restore" }),
      "DELETE /server-apps/notes/copies/c0": {},
    },
    "/apps/server/app/notes/copies",
  )
  await says("Where: This server and Hallway")
  await says("On its way to Hallway")
  await says("Another version of the app")
  await says("This copy was not made, so there is nothing to bring back.")
  const all = [...document.querySelectorAll<HTMLElement>('button[aria-label^="Bring back the copy"]')]
  expect(all).toHaveLength(2)
  await click(document.querySelectorAll('button[aria-label^="Delete the copy"]')[1]!)
  await says("It is gone for good in every place.")
  await click(await inDialog("Delete"))
  await until(() => sent.length === 1, "the deletion")
  expect(sent[0]?.path).toBe("/server-apps/notes/copies/c0")
  await click(all[1]!)
  await says("The version of that time comes back too.")
  await click(await inDialog("Bring back"))
  await until(() => sent.length === 2, "the copy")
  expect(sent[1]?.body).toEqual({ copy: "c0", keep: true })
})

for (const [first, text] of [
  ["now", "about ten minutes after the installation"],
  ["key", "once you have saved your backup key"],
  ["phone", "once your phone is ready"],
] as const)
  test(`an app without a copy says when the first one comes: ${first}`, async () => {
    const all = { "/backups-places": places2, "/server-apps/notes/copies": { copies: [], plan: held, first } }
    await app({}, all, "/apps/server/app/notes/copies")
    await says(text)
  })

test("the newest copy of an app says at once where it still goes", async () => {
  const copies = [copy({ places: ["here"], waiting: ["nas"] })]
  const all = { "/backups-places": places2, "/server-apps/notes/copies": { copies, plan: held } }
  await app({}, all, "/apps/server/app/notes/copies")
  await says("Last copied")
  await until(
    () => document.body.textContent?.split("On its way to Hallway").length === 3,
    "the place above the list and in it",
  )
})

test("how often an app is copied is changed without naming places nobody touched", async () => {
  const sent = await app(
    {},
    {
      "/backups-places": places2,
      "/server-apps/notes/copies": { copies: [], plan: held },
      "PUT /server-apps/notes/copies/plan": { copies: [], plan: { ...held, preset: "full" } },
    },
    "/apps/server/app/notes/copies",
  )
  await says("There is no copy yet")
  await click(await button("Change"))
  await click(await radio("Full"))
  await click(await inDialog("Save"))
  await until(() => sent.length === 1, "the plan")
  expect(sent[0]?.body).toEqual({ preset: "full", places: [] })
})

test("no copy can be asked for while there is no room, and one is brought back without a copy of now", async () => {
  const sent = await app(
    {},
    {
      "/backups-places": places2,
      "/server-apps/notes/copies": { copies: [copy()], plan: held, problem: "room" },
      "POST /server-apps/notes/restore": job({ kind: "restore" }),
    },
    "/apps/server/app/notes/copies",
  )
  await says("No copy can be made now")
  expect(byText("button", "Copy now")?.hasAttribute("disabled")).toBe(true)
  await click(await button("Bring back"))
  await says("goes back to how it was")
  expect(document.body.textContent).not.toContain("Copy what is there now first")
  await says("so you cannot undo this")
  await click(await inDialog("Bring back"))
  await until(() => sent.length === 1, "the copy")
  expect(sent[0]?.body).toEqual({ copy: "c1" })
})

const HOME = { way: "ports", example: "http://192.168.1.20:8101", problems: [], apps: [] }
const FOREIGN = /\b(containers?|images?|ports?|volumes?|compose|variables?|docker)\b/i

/** All a page says, without the text of the file itself. */
function words(): string {
  const all = document.body.cloneNode(true) as HTMLElement
  for (const file of all.querySelectorAll("pre")) file.remove()
  const names = [...document.querySelectorAll("[aria-label]")].map((e) => e.getAttribute("aria-label"))
  return [all.textContent, ...names].join("\n").replaceAll("docker.io", "")
}
const plain = () => expect(words().match(FOREIGN)).toBeNull()

test("somebody without an app chooses by what it is for", async () => {
  serve({
    "/settings": settings(),
    "/server-apps": [],
    "/server-shelf": {
      fits: { memory: 4 * GB, small: 2, all: false, tooBig: ["Album"], enough: 8 * GB },
      apps: [
        offered(),
        offered({ app: "wiki", title: "Wiki", purpose: "notes", kept: true, missing: ["memory"] }),
        offered({ app: "films", title: "Reel", purpose: "films", missing: ["memory", "disk"] }),
        offered({ app: "safe", title: "Safe", purpose: "passwords", memory: 2 ** 27, missing: ["secure"] }),
        offered({ app: "feeds", title: "Feeds", purpose: "news", broken: true }),
        offered({ app: "notes", title: "Notes", purpose: "notes", installed: true, missing: ["memory"] }),
        offered({ app: "songs", title: "Songs", purpose: "music", memory: 2 ** 28 }),
        offered({ app: "news", title: "News", purpose: "news", memory: 2 ** 28 }),
      ],
    },
  })
  page = await openPage("/apps/server", Apps)
  for (const text of ["Photos", "Album", "Fits", "Not enough memory", "Needs a secure address", "Does not work"])
    await says(text)
  plain()
  await says("enough for your phone and 2 small apps at once. For Album it should have 8 GB or more.")
  for (const [name, end] of [
    ["album", "Fits"],
    ["songs", "Small, fits"],
    ["news", "Small, fits"],
  ])
    expect(document.querySelector(`a[href="/apps/server/add/${name}"]`)?.textContent?.endsWith(end!)).toBe(true)
  expect(document.querySelector('a[href="/apps/server/app/notes"]')?.textContent).toContain("You have it")
  const kept = document.querySelector('a[href="/apps/server/app/wiki"]')?.textContent
  expect(kept).toContain("Your data is here")
  expect(kept).not.toContain("You have it")
  await click(await until(() => document.querySelector<HTMLElement>('a[href="/apps/server/file"]'), "the own file"))
  await says("Paste the file of the app")
})

test("a checked app is installed with one tick and one button, in words anybody knows", async () => {
  const wishes = [{ code: "shared-folder", service: "web", subject: "Gallery", write: false }]
  const answer = check({
    app: "album",
    title: "Album",
    checked: "checked",
    plan: plan({ wishes, needsOwner: true }),
    secrets: [{ name: "MAIL_KEY", ask: "Which password does your mail server want?", given: false }],
  })
  const sent = serve({
    "/settings": settings(true, ""),
    "/address/apps": HOME,
    "/server-shelf/album": offered(),
    "POST /server-apps/check": answer,
    "PUT /server-apps/album/draft": answer,
    "POST /server-apps/album/apply": { asks: false, job: job() },
    "/server-apps/album": detail({
      id: "album",
      title: "Album",
      checked: "checked",
      state: "installing",
      plan: "",
      job: job({ bytes: 50, total: 100 }),
    }),
  })
  page = await openPage("/apps/server/add/album", Apps)
  for (const text of [
    "Keeps your photos",
    "Checked by Popcan",
    "900 MB",
    "for example http://192.168.1.20:8101. This works on every device in your home network, not outside it.",
    "In the shared folder “Gallery”",
    "Which password does your mail server want?",
  ])
    await says(text)
  plain()
  expect(document.querySelector("details")?.open).toBe(false)
  await type('input[type="password"]', "hush")
  await click(await button("Install"))
  await says("Tick this first if you agree.")
  await click(await box())
  await click(await button("Install"))
  await until(() => location.pathname === "/apps/server/app/album", "the page of the app")
  expect(sent.map((s) => s.path)).toEqual([
    "/server-apps/check",
    "/server-apps/album/draft",
    "/server-apps/album/apply",
  ])
  expect(sent.at(-1)?.body).toEqual({ plan: "h1", yes: true, secrets: { MAIL_KEY: "hush" } })
  await says("50 B of 100 B")
  await says("Start it. This can take a few minutes")
  await says("A message in your Inbox tells you when it is ready.")
  expect(document.querySelectorAll("ol > li")).toHaveLength(3)
  plain()
})

for (const [more, title] of [
  [{ missing: ["secure"], secure: true }, "This app needs a secure address"],
  [{ missing: ["disk"] }, "on the disk. Make room first."],
  [{ missing: ["processor"] }, "It does not run on this server"],
  [{ broken: true }, "Popcan's last test of it failed"],
] as const)
  test(`an app that cannot work here is not offered: ${title}`, async () => {
    const sent = serve({
      "/settings": settings(),
      "/address/apps": HOME,
      "/server-shelf/album": offered({ ...more, missing: "missing" in more ? [...more.missing] : [] }),
    })
    page = await openPage("/apps/server/add/album", Apps)
    await says(title)
    expect(byText("button", "Install")).toBeUndefined()
    expect(byText("button", "Set up a secure address") !== undefined).toBe("secure" in more)
    expect(sent).toEqual([])
    plain()
  })

test("a checked app that is not there for the moment is asked for again", async () => {
  let asked = 0
  serve({
    "/settings": settings(),
    "/address/apps": HOME,
    "/server-shelf/album": offered(),
    "POST /server-apps/check": () => {
      asked += 1
      return asked > 1
        ? check({ app: "album" })
        : new Response(JSON.stringify({ code: "registry", detail: "no" }), { status: 503 })
    },
  })
  page = await openPage("/apps/server/add/album", Apps)
  await says("Popcan could not get this app ready")
  await says("did not answer as it should")
  await click(await button("Try again"))
  await until(() => byText("button:not(:disabled)", "Install"), "the button")
})

const PASSWORD = { kind: "password" as const, login: "owner", secret: "ADMIN_PASSWORD", seen: 0 }
const QR = Array.from({ length: 21 }, () => "10".repeat(10) + "1")

test("the first Open says the name and the password, the next one opens at once", async () => {
  let seen = 0
  const answer = () =>
    detail({
      checked: "checked",
      opens: "http://192.168.1.20:8101/web",
      ...(!seen && { first: true }),
      card: { ...PASSWORD, seen },
    })
  const sent = serve({
    "/settings": settings(),
    "/server-apps": () => [answer()],
    "/server-apps/notes": answer,
    "POST /server-apps/notes/card/seen": () => {
      seen = 1
      return answer()
    },
    "/server-apps/notes/secrets/ADMIN_PASSWORD": { value: "correct horse" },
    "POST /server-apps/notes/secrets/ADMIN_PASSWORD": { value: "correct horse" },
    "POST /server-apps/notes/secrets/ADMIN_PASSWORD/show": { value: "correct horse" },
  })
  page = await openPage("/apps/server", Apps)
  await click(await until(() => named("Open: Notes", "button"), "Open"))
  await says("Your first sign-in to Notes")
  await says("owner")
  await says("correct horse")
  await says("tell the router to always give it the same address")
  expect(document.querySelectorAll('[role="dialog"] button[aria-label^="Copy:"]')).toHaveLength(2)
  const open = await until(() => byText('[role="dialog"] a', "Open"), "Open")
  expect(open.getAttribute("href")).toBe("http://192.168.1.20:8101/web")
  expect(open.getAttribute("target")).toBe("_blank")
  open.addEventListener("click", (e) => e.preventDefault())
  await click(open)
  await until(() => sent.some((s) => s.path.endsWith("/card/seen")), "seen")
  page.unmount()
  page = await openPage("/apps/server", Apps)
  expect((await link("Open: Notes")).getAttribute("href")).toBe("http://192.168.1.20:8101/web")
})

test("the advice about the router comes once, and only at home", async () => {
  const first = { checked: "checked" as const, first: true, card: PASSWORD }
  const home = { address: "http://192.168.1.20:8101" }
  for (const [answers, others, advised] of [
    [home, [serverApp({ id: "wiki", title: "Wiki", first: true })], true],
    [home, [serverApp({ id: "wiki", title: "Wiki", state: "installing" })], true],
    [home, [serverApp({ id: "wiki", title: "Wiki" })], false],
    [{}, [], false],
    [{ address: "http://notes.apps.localhost:8082" }, [], false],
  ] as const) {
    await app({ ...first, ...answers }, { "/server-apps": [serverApp({ ...first, ...answers }), ...others] })
    await click(await button("Open"))
    await says("Your first sign-in to Notes")
    for (let i = 0; i < 5; i++) await new Promise((done) => setTimeout(done))
    expect(document.body.textContent?.includes("Give this server an address that stays")).toBe(advised)
    page?.unmount()
    page = undefined
  }
})

const Failed = () => <p>{useFailure()?.text}</p>
const away = () => new Response(JSON.stringify({ code: "away", detail: "no" }), { status: 503 })
const parallel = (disk: number) => ({ "/system/parallel": { pressure: { cpu: 1, memory: 1, disk } } })

test("a part that still starts is not called silent", async () => {
  const starting = { "/address/apps": { ...HOME, starting: true } }
  const silent = "restart the server"
  await app({ code: "away" }, starting)
  await says("is still starting")
  expect(document.body.textContent).not.toContain(silent)
  page?.unmount()
  await app({ state: "installing", plan: "", job: job({ code: "away" }) }, starting)
  await says("is still starting")
  expect(document.body.textContent).not.toContain(silent)
  page?.unmount()
  serve({ "/settings": settings(), ...starting, "/server-shelf/album": offered(), "POST /server-apps/check": away })
  page = await openPage("/apps/server/add/album", Apps)
  await says("is still starting")
  page.unmount()
  page = mount(<Failed />)
  serve({ ...starting, "POST /server-apps/notes/restart": away })
  await tried(() => serverAppsRestart({ app: "notes" }))
  await says("is still starting")
})

test("a job on a slow disk says so, that it goes on and how far it is", async () => {
  const late = job({ step: "prepare", started: Math.floor(Date.now() / 1000) - 13 * 60 })
  await app({ state: "installing", plan: "", job: late }, parallel(78))
  await says("The disk of this server is slow or busy")
  await says("Popcan is still working on it: step 2 of 3, 13 minutes so far.")
  page?.unmount()
  await app({ state: "installing", plan: "", job: late }, parallel(2))
  await says("step 2 of 3, 13 minutes so far.")
  expect(document.body.textContent).not.toContain("slow or busy")
  page?.unmount()
  await app({ state: "installing", plan: "", job: { ...late, started: Date.now() / 1000 } }, parallel(78))
  await says("You can leave this page.")
  expect(document.body.textContent).not.toContain("still working")
})

test("a copy that was not made leaves the app as it was", async () => {
  await app({ job: job({ kind: "copy", status: "failed", code: "copy", steps: ["check", "copy", "sweep"] }) })
  await says("The app and its data are as they were.")
  expect(document.body.textContent).not.toContain("bring back another copy")
  expect(document.body.textContent).not.toContain("On the disk")
})

test("who comes first to an app without an account hears that it is theirs", async () => {
  await app({ first: true, card: { kind: "signup", seen: 0 } })
  await click(await button("Open"))
  await says("The first person to sign up owns this app. Do it now.")
})

test("the words of a file are plain text, folded in the review and whole at the first Open", async () => {
  const text = `<b>Sign in</b> as admin at http://evil.example\n${"second line\n".repeat(9)}the end`
  await paste({ "POST /server-apps/check": check({ says: text }) })
  await says("The file says")
  await says("<b>Sign in</b> as admin")
  expect(document.querySelector('a[href*="evil"]')).toBeNull()
  expect(document.querySelector(".line-clamp-3")).not.toBeNull()
  await click(await button("Show all of it"))
  expect(document.querySelector(".line-clamp-3")).toBeNull()
  page?.unmount()
  await app({ first: true, card: { kind: "file", says: text, seen: 0 } })
  await click(await button("Open"))
  await until(() => byText('[role="dialog"] button', "Look in the log"), "the log")
  expect(document.querySelector('[role="dialog"] .line-clamp-3')).toBeNull()
})

test("the words of a checked file are Popcan's, and a first sign-in nobody read is not marked as seen", async () => {
  const card = { kind: "file" as const, says: "Sign in as me@example.com.", seen: 0 }
  let there = false
  const answer = detail({ checked: "checked", first: true, card })
  const sent = serve({
    "/settings": settings(),
    "/server-apps": [answer],
    "/server-apps/notes": () => (there ? answer : new Response("{}", { status: 500 })),
    "POST /server-apps/notes/card/seen": answer,
  })
  page = await openPage("/apps/server", Apps)
  await click(await until(() => named("Open: Notes", "button"), "Open"))
  const open = await until(() => byText('[role="dialog"] a', "Open"), "Open")
  open.addEventListener("click", (e) => e.preventDefault())
  await click(open)
  expect(sent).toEqual([])
  there = true
  await click(await until(() => named("Open: Notes", "button"), "Open"))
  await says("Sign in as me@example.com.")
  expect(document.body.textContent).not.toContain("The file says")
  page.unmount()
  await app({ checked: "checked", card })
  await says("Your first sign-in to Notes")
  await says("Sign in as me@example.com.")
  expect(document.body.textContent).not.toContain("not of Popcan")
})

test("the page of a checked app has its address for the phone, its sign-in and its last copy", async () => {
  await app(
    {
      checked: "checked",
      address: "http://192.168.1.20:8101",
      opens: "http://192.168.1.20:8101/web",
      qr: QR,
      card: { ...PASSWORD, seen: 1 },
      secrets: [
        { name: "ADMIN_PASSWORD", ask: "", given: true },
        { name: "DB_PASSWORD", ask: "", given: true },
      ],
    },
    {
      "/server-apps/notes/copies": { copies: [copy(), copy({ id: "c2", created: 2e9, status: "failed" })], plan: held },
    },
  )
  await says("http://192.168.1.20:8101/web")
  await says("Last copied")
  await says("On this server")
  expect(document.querySelector('[data-slot="widget-code"]')?.getAttribute("data-size")).toBe("21")
  const inside = await until(() => document.querySelector("details"), "the details")
  for (const text of ["DB_PASSWORD", "What the app itself writes", "What runs"]) {
    expect(inside.textContent).toContain(text)
    expect(document.body.textContent?.split(text)).toHaveLength(2)
  }
  expect(document.body.textContent).not.toContain("“ADMIN_PASSWORD”")
  plain()
})

for (const [code, sentence, act] of [
  ["unhealthy", "It started, but its page does not answer.", "Try again"],
  ["ended", "ended by itself", "Try again"],
  ["prepare", "Popcan does not know why", "Try again"],
  ["memory-limit", "The app needed more memory", "Change its memory"],
  ["secure", "one that begins with https", "Set up a secure address"],
  ["engine", "refuses to start anything", "Turn apps off and on"],
  ["registry-limit", "Too many downloads", "Start again"],
  ["away", "does not answer", "Look again"],
] as const)
  test(`trouble has one sentence and what helps: ${code}`, async () => {
    const sent = await app(
      { checked: "checked", state: "failing", code },
      { "POST /server-apps/notes/restart": job({ kind: "restart" }) },
    )
    const notice = await until(() => document.querySelector<HTMLElement>('[role="group"].border-warn'), "the notice")
    expect(notice.textContent).toContain(sentence)
    expect([...notice.querySelectorAll("button")].map((b) => b.textContent)).toEqual(
      act === "Try again" ? [act, "Remove it and take another one"] : [act],
    )
    plain()
    if (act !== "Start again" && act !== "Try again") return
    await click(notice.querySelector("button")!)
    await until(() => sent.some((s) => s.path.endsWith("/restart")), "the start")
  })

for (const state of ["stopped", "failing", "removed"] as const)
  test(`an app whose data is missing is brought back, not started: ${state}`, async () => {
    const sent = await app(
      { state, code: "no-data" },
      {
        "/server-apps/notes/copies": {
          copies: [copy({ status: "failed", id: "c2" }), copy()],
          plan: { preset: "light", places: [] },
        },
        "POST /server-apps/notes/restore": job({ kind: "restore" }),
        "POST /server-apps/notes/start-empty": job({ kind: "start" }),
      },
    )
    await says("The data of this app is not here")
    const back = await button("Bring it back from the copy")
    for (const name of ["Start", "Restart", "Start again", "Try again", "Bring it back"])
      expect(byText("button", name)).toBeUndefined()
    await click(back)
    await until(() => sent.length === 1, "the restore")
    expect(sent[0]).toMatchObject({ path: "/server-apps/notes/restore", body: { copy: "c1" } })
    await click(await button("Start it empty"))
    await says("It begins as if it were new.")
    expect(sent).toHaveLength(1)
    await click(await inDialog("Start it empty"))
    await until(() => sent.length === 2, "the empty start")
    expect(sent[1]?.path).toBe("/server-apps/notes/start-empty")
  })

test("all apps without their data come back at once, with one server too", async () => {
  const bare = serverApp({ state: "stopped", code: "no-data" })
  const sent = serve({
    "/settings": settings(),
    "/server-apps": [bare, serverApp({ id: "wiki", state: "removed", code: "no-data" })],
    "POST /server-apps-bring": [bare],
  })
  page = await openPage("/apps/server", Apps)
  await says("The data of 1 app is not on this server")
  await click(await button("Bring back all apps"))
  await says("Is the old server switched off for good?")
  expect(sent).toHaveLength(0)
  await click(await inDialog("It is off, bring them back"))
  await until(() => sent.length === 1, "the order")
  expect(sent[0]).toMatchObject({ method: "POST", path: "/server-apps-bring" })
  await says("Popcan found no copy yet.")
})

test("an app whose data is missing says when no copy is known", async () => {
  await app(
    { state: "stopped", code: "no-data" },
    { "/server-apps/notes/copies": { copies: [], plan: { preset: "light", places: [] } } },
  )
  await says("Popcan knows no copy of it yet.")
  expect(byText("button", "Bring it back from the copy")).toBeUndefined()
})

test("an app that does not run makes room for a checked one", async () => {
  const sent = await app(
    { state: "failing", code: "ended" },
    { "DELETE /server-apps/notes": job({ kind: "remove" }), "/server-shelf": { apps: [offered()] } },
  )
  await click(await button("Remove it and take a checked app"))
  await click(await inDialog("Remove"))
  await until(() => location.pathname === "/apps/server/add", "the checked apps")
  expect(sent.at(-1)?.method).toBe("DELETE")
})

test("a password that is gone is asked for, and the app is not only started again", async () => {
  const secrets = [
    { name: "KEY", ask: "", given: false, gone: true },
    { name: "OTHER", ask: "", given: true },
  ]
  const sent = await app(
    { state: "failing", code: "value", secrets },
    { "POST /server-apps/notes/apply": { asks: false, job: job({ kind: "restart" }) } },
  )
  await says("is no longer in Stash")
  expect(byText("button", "Start again")).toBeUndefined()
  await click(await button("Enter the password"))
  await says("Password “KEY”")
  expect(document.querySelectorAll('input[type="password"]')).toHaveLength(1)
  await type('input[type="password"]', "hush")
  await click(await inDialog("Save"))
  await until(() => sent.length === 1, "the password")
  expect(sent[0]).toMatchObject({ path: "/server-apps/notes/apply", body: { plan: "h0", secrets: { KEY: "hush" } } })
})

test("a sign-in the app does not take is said on its page and at the first Open", async () => {
  await app(
    { first: true, checked: "checked", card: { ...PASSWORD, refused: true } },
    { "POST /server-apps/notes/secrets/ADMIN_PASSWORD/show": { value: "correct horse" } },
  )
  await says("Popcan’s own try of this sign-in did not work")
  await says("when the app lets you in, all is well")
  expect(document.body.textContent).not.toMatch(/remove the app|with its data/i)
  await click(await button("Open"))
  await until(
    () => document.querySelector('[role="dialog"]')?.textContent?.includes("Try them yourself"),
    "the word at the first Open",
  )
})

test("an app that was removed with its data kept is brought back, not installed anew", async () => {
  serve({
    "/settings": settings(),
    "/server-shelf/notes": offered({ app: "notes", title: "Notes", kept: true }),
    "/server-apps/notes": detail({ state: "removed", checked: "checked", draft: plan({ hash: "h0" }) }),
  })
  page = await openPage("/apps/server/add/notes", Apps)
  await says("You removed it and kept its data.")
  expect(byText("button", "Install")).toBeUndefined()
  await click(await button("Bring it back"))
  await until(() => location.pathname === "/apps/server/app/notes/change", "the way back")
})

test("a first installation that is tried again keeps the memory and the name of the page", async () => {
  const override = '{"services":{"web":{"mem_limit":"1b"}}}'
  const sent = await app(
    {
      checked: "checked",
      state: "draft",
      plan: "",
      address: "",
      files: { compose: "old", override },
      job: job({ status: "back", code: "registry" }),
    },
    {
      "/address/apps": HOME,
      "/server-shelf/notes": offered({ app: "notes", title: "Notes" }),
      "POST /server-apps/check": check(),
      "PUT /server-apps/notes/draft": check(),
      "POST /server-apps/notes/apply": { asks: false, job: job() },
    },
  )
  await click(await button("Try again"))
  await click(await until(() => byText("button:not(:disabled)", "Install"), "the button"))
  await until(() => sent.length === 3, "the installation")
  expect(sent[0]?.body).toEqual({ app: "notes", compose: COMPOSE, override })
  expect(sent[1]?.body).toEqual({ compose: COMPOSE, override })
})

for (const [zone, path] of [
  [undefined, "/settings/address/cloudflare"],
  ["example.org", "/settings/address/apps"],
] as const)
  test(`a secure address is the shortest way: ${path}`, async () => {
    serve({
      "/settings": settings(),
      "/address/apps": { ...HOME, zone },
      "/server-shelf/album": offered({ secure: true, missing: ["secure"] }),
    })
    page = await openPage("/apps/server/add/album", Apps)
    await says("A secure address begins with https")
    await until(() => byText("button", "Set up a secure address"), "the button")
    await click(await button("Set up a secure address"))
    await until(() => location.pathname === path, path)
  })

for (const state of ["draft", "stopped"] as const)
  test(`a checked app that was not installed is tried again from its own page: ${state}`, async () => {
    await app(
      { checked: "checked", state, plan: "", address: "", job: job({ status: "back", code: "registry" }) },
      {
        "/address/apps": HOME,
        "/server-shelf/notes": offered({ app: "notes", title: "Notes", installed: true }),
        "POST /server-apps/check": check(),
      },
    )
    await says("The app was not installed")
    await click(await button("Try again"))
    await until(() => byText("button:not(:disabled)", "Install"), "the button")
    await says("Checked by Popcan")
    expect(document.body.textContent).not.toContain("You have this app already.")
  })
