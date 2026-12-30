import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import type { RecentTask, Skill, SkillRun, Status, TicketHelp } from "../api/api.gen"
import { click, mount, press, settle, until, type Mounted } from "../testing/dom"
import { sectionOf, sectionsIn, SECTIONS, type SectionId } from "./sections"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { App } = await import("../app")
const { announcer } = await import("../lib/announcer")
const { t } = await import("../i18n")
const { StatusProvider } = await import("./status")
const { WatchRun } = await import("./watch-run")
const { navigate } = await import("../lib/router")

const chat: RecentTask = { id: "chat_1", kind: "chat", title: "Find a flat", state: "waiting", at: 3 }
const run: RecentTask = { id: "run_1", kind: "run", title: "Water the plants", state: "failed", at: 2, skill: "plants" }

const plants: Skill = {
  slug: "plants",
  kind: "workflow",
  commit: "c",
  installed: true,
  treeHash: "t",
  state: "active",
  updatedAt: 0,
  functions: [],
  meta: { name: "Plants", hosts: [], needs: [] },
}

const base: Status = {
  activity: { live: [], queued: [], scheduled: [] },
  agents: 0,
  counts: { needs: 2, apps: 3 },
  diskBytes: 100e9,
  freeBytes: 50e9,
  host: "box",
  look: "default",
  lowSpace: false,
  phone: "on",
  prefs: {},
  running: true,
  serverName: "box",
  tasks: [chat, run],
  version: "1",
}

const ranOf = (id: string, text: string): SkillRun => ({
  id,
  ref: "plants#main",
  skill: "plants",
  function: "main",
  caller: "Owner",
  callerKind: "owner",
  display: 0,
  profile: 0,
  status: "done",
  steps: [],
  logs: [{ level: "info", text }],
  queuedAt: 1,
})

const asked = {
  id: "n1",
  title: "Turn on Wi-Fi",
  sender: "Assistant",
  createdAt: 1,
  kind: "approval",
  status: "pending",
  body: "",
  needsYou: true,
  nonce: "n",
  tags: [],
  actions: [],
}

const noHelp: TicketHelp = {
  shown: false,
  link: "on",
  topics: [],
  limits: { active: 0, unanswered: 0, perDay: 0, text: 8000 },
  articles: [],
  talks: [],
  unread: 0,
  onTheirWay: 0,
  clockWrong: false,
  version: "1",
}

let help: TicketHelp
let decided = ""
let tasksReady: Promise<void> | undefined
let status: Status
let down: boolean
let saved: Record<string, string>
let app: Mounted | undefined

const json = (body: unknown, code = 200) =>
  new Response(JSON.stringify(body), { status: code, headers: { "Content-Type": "application/json" } })

async function answer(input: RequestInfo | URL, init?: RequestInit): Promise<Response> {
  const url = new URL(input instanceof Request ? input.url : String(input), "http://localhost")
  const path = url.pathname.replace("/api/v1/", "")
  if (path === "session")
    return json({ signedIn: true, hasOwner: true, hasPassword: true, passkeys: 1, name: "Ada", expires: 4e9 })
  if (path === "agreements") return json({ services: [], consents: [], pending: false, leftover: false })
  if (path === "shell") return down ? json({ detail: "down" }, 503) : json(status)
  if (path === "tickets") return json(help)
  if (path === "inbox") return json({ items: [asked], counts: { needs: 2, unread: 4 } })
  if (path === "inbox/n1") return json({ ...asked, status: decided ? "allowed" : "pending" })
  if (path === "inbox/n1/decision" && typeof init?.body === "string") {
    decided = (JSON.parse(init.body) as { decision: string }).decision
    return json({ ...asked, status: "allowed" })
  }
  if (path === "runs") return json([ranOf("run_9", "Watered")])
  if (path === "runs/run_1") return json(ranOf("run_1", "The can was empty"))
  if (path === "runs/run_5") return json({ ...ranOf("run_5", "Wet"), ref: "plants#soak" })
  if (path === "runs/run_6") return json({ ...ranOf("run_6", "Wet"), ref: "plants#soak", taskId: "t1" })
  if (path === "tasks") {
    await tasksReady
    return json([{ id: "t1", name: "Water the plants", kind: "script", enabled: true }])
  }
  if (path === "skills") return json([plants])
  if (path === "skills/plants/files") return json({ files: [{ path: "index.ts", content: "" }], treeHash: "t" })
  if (path.startsWith("settings/") && init?.method === "PUT" && typeof init.body === "string") {
    const { value } = JSON.parse(init.body) as { value: string }
    saved[decodeURIComponent(path.slice(9))] = value
    return json({ value })
  }
  return json({ detail: "not here" }, 404)
}

globalThis.fetch = answer as typeof fetch

const one = (selector: string, within: ParentNode = document) => within.querySelector<HTMLElement>(selector)
const place = () => one('[data-slot="app-shell-drawer"]') ?? one('[data-slot="app-shell-sidebar"]') ?? document.body
const named = (name: string, selector: string, within: ParentNode = document) =>
  [...within.querySelectorAll<HTMLElement>(selector)].find(
    (e) => (e.getAttribute("aria-label") ?? e.textContent ?? "").trim() === name || e.title === name,
  )
const row = (id: SectionId) => one(`a[href="${sectionOf(id).path}"]`, place())
const title = () => one("main h1")?.textContent
const menuButton = () => one('[data-slot="app-shell-bar"] button') ?? one('[data-slot="page-header-menu"] button')
const openMenu = async () => click(await until(menuButton, "the menu button"))
const headingOf = (id: SectionId) => t(`shell.section.${id}`)
const seeAll = () =>
  [...document.querySelectorAll<HTMLElement>("button")].find((b) => b.textContent?.startsWith("See all"))

type Go = (element: Element) => Promise<void>
const byKey: Go = async (element) => {
  if (!(element instanceof HTMLElement)) throw new Error("nothing to focus")
  element.focus()
  expect(document.activeElement).toBe(element)
  await press("Enter")
}

async function open(path = "/") {
  localStorage.clear()
  history.replaceState(null, "", path)
  app = mount(<App />)
  await until(() => one("main h1"), "the page")
  await until(() => one('[data-slot="account-menu-trigger"]', place())?.textContent?.includes("box"), "the status")
}

async function arrived(id: SectionId) {
  await until(() => location.pathname === sectionOf(id).path, sectionOf(id).path)
  await until(() => one("main h1") && document.title.includes("box"), headingOf(id))
  expect(document.body.textContent).not.toContain(t("app.pageFailed.title"))
}

async function start(id: SectionId, go: Go) {
  const { placement } = sectionOf(id)
  if (id === "inbox") {
    await go(await until(() => one('[data-slot="inbox-button"]', place()), "the bell"))
    await go(await until(() => seeAll(), "See all"))
  } else if (placement === "develop") {
    if (go === byKey) {
      named(t("ui.modeSwitch.everydayLabel"), '[role="radio"]', place())?.focus()
      await press("ArrowRight")
    } else await click(await until(() => named(t("ui.modeSwitch.developLabel"), '[role="radio"]', place()), "Develop"))
    await until(() => location.pathname === "/skills", "the skills")
    if (id !== "skills") await go(await until(() => row(id), id))
  } else if (placement === "account") {
    const trigger = await until(() => one('[data-slot="account-menu-trigger"]', place()), "the account")
    if (go === byKey) await byKey(trigger)
    else await click(trigger)
    const item = await until(() => named(headingOf(id), '[role="menuitem"] [title]'), id)
    const target = item.closest<HTMLElement>('[role="menuitem"]')
    if (target) await go(target)
  } else if (placement === "phoneSetup") {
    await go(await until(() => named(t("ui.sidebarTop.searchLabel"), "button", place()), "the search"))
    const option = await until(() => named(headingOf(id), '[role="option"]'), id)
    if (go === byKey) {
      for (let i = 0; i < 60 && one('[role="option"][aria-selected="true"]') !== option; i++) await press("ArrowDown")
      await press("Enter")
    } else await click(option)
  } else if (row(id) === null) {
    await go(await until(() => named(t("ui.sectionGroup.moreLabel"), "button", place()), "More"))
    await go(await until(() => one(`[data-slot="section-open"][href="${sectionOf(id).path}"]`), id))
  } else await go(await until(() => row(id), id))
  await arrived(id)
}

beforeEach(() => {
  status = structuredClone(base)
  help = { ...noHelp, shown: true, mode: "open" }
  down = false
  saved = {}
  decided = ""
  tasksReady = undefined
})

afterEach(() => {
  app?.unmount()
  app = undefined
})

for (const [way, go] of [
  ["pointer", click],
  ["keyboard", byKey],
] as const)
  test(`every section is reached by ${way}`, async () => {
    status.prefs = { "panel.pinned": "wallet,files" }
    status.storage = true
    for (const { id } of SECTIONS) {
      await open(id === "home" ? "/files" : "/")
      await start(id, go)
      app?.unmount()
      app = undefined
      document.body.replaceChildren()
    }
  }, 60_000)

test("a new answer of support is marked beside the account, and leads to Help", async () => {
  help.unread = 1
  await open("/files")
  const mark = await until(() => named(t("shell.help.unread", { count: 1 }), "button", place()), "the mark")
  await click(mark)
  await arrived("help")
})

test("where popcan.app offers no help nothing in the menu or the commands leads there", async () => {
  help = { ...noHelp, unread: 1 }
  await open("/files")
  await click(await until(() => one('[data-slot="account-menu-trigger"]', place()), "the account"))
  await until(() => named(headingOf("support"), '[role="menuitem"] [title]'), "the menu")
  expect(named(headingOf("help"), '[role="menuitem"] [title]')).toBeUndefined()
  expect(named(t("shell.help.unread", { count: 1 }), "button")).toBeUndefined()
  await press("Escape")
  await click(await until(() => named(t("ui.sidebarTop.searchLabel"), "button", place()), "the search"))
  await until(() => named(headingOf("support"), '[role="option"]'), "the commands")
  expect(named(headingOf("help"), '[role="option"]')).toBeUndefined()
}, 30_000)

test("in the narrow menu every way closes it, the page already open too", async () => {
  await open("/")
  for (const id of ["home", "phone", "phone", "files"] as const) {
    await openMenu()
    const drawer = await until(() => one('[data-slot="app-shell-drawer"]'), "the menu")
    await click(await until(() => row(id), id))
    await until(() => !drawer.isConnected || drawer.dataset.state === "closed", "the menu closed")
    expect(location.pathname).toBe(sectionOf(id).path)
    await until(() => !one('[data-slot="app-shell-drawer"]'), "the menu gone")
  }
  for (const href of ["/agent/chat_1", "/tasks"]) {
    await openMenu()
    await until(() => one('[data-slot="app-shell-drawer"]'), "the menu")
    await click(await until(() => one(`a[href="${href}"]`, place()), href))
    await until(() => !one('[data-slot="app-shell-drawer"]'), "the menu gone")
    expect(location.pathname).toBe(href)
  }
}, 30_000)

test("a page has one line on top with the menu and the bell, and Home keeps its search", async () => {
  await open("/")
  const search = () => named(t("ui.shellBar.searchLabel"), '[data-slot="app-shell-bar"] button')
  expect(search()).toBeTruthy()
  expect(one('[data-slot="page-header-menu"]')).toBeNull()
  navigate("/files")
  await arrived("files")
  await until(() => !one('[data-slot="app-shell-bar"]'), "one line")
  const header = await until(() => one('[data-slot="page-header"]'), "the header")
  expect(one('[data-slot="page-header-menu"] button', header)).toBeTruthy()
  expect(one('[data-slot="page-header-inbox"] [data-slot="inbox-button"]', header)?.getAttribute("aria-label")).toBe(
    t("ui.inboxButton.inboxLabel", { count: 2 }),
  )
  navigate("/nowhere")
  await until(() => title() === t("app.notFound"), "a page that is not there")
  expect(menuButton()).toBeTruthy()
})

test("a section that is not pinned stands in the sidebar while it is open", async () => {
  status.prefs = { "panel.pinned": "files" }
  await open("/")
  expect(row("contacts")).toBeNull()
  navigate("/contacts")
  await arrived("contacts")
  expect(row("contacts")?.getAttribute("aria-current")).toBe("page")
  navigate("/files")
  await arrived("files")
  expect(row("contacts")).toBeNull()
})

test("a new task opens Home with the cursor in the task, from Home too", async () => {
  await open("/files")
  for (let i = 0; i < 2; i++) {
    await click(await until(() => named(t("ui.taskGroup.newLabel"), "button, a", place()), "a new task"))
    await until(() => location.pathname === "/" && location.search === "", "Home")
    await until(() => document.activeElement?.tagName === "TEXTAREA", "the cursor in the task")
    for (let n = 0; n < 10; n++) await settle()
    expect(document.activeElement?.tagName).toBe("TEXTAREA")
  }
})

test("a pin is kept in the settings and shows at once", async () => {
  status.prefs = { "panel.pinned": "files" }
  await open("/")
  await click(await until(() => named(t("ui.sectionGroup.moreLabel"), "button", place()), "More"))
  expect([...document.querySelectorAll('[data-slot="section-open"]')]).toHaveLength(sectionsIn("yours").length - 1)
  await click(
    await until(
      () =>
        one(`[data-slot="section-open"][href="${sectionOf("mail").path}"]`)?.parentElement?.querySelector(
          '[data-slot="section-pin"]',
        ),
      "the pin of Mail",
    ),
  )
  await until(() => row("mail"), "Mail in the sidebar")
  expect(saved["panel.pinned"]).toBe("mail,files")
})

test("the mode switch opens the last page of the other mode", async () => {
  await open("/apps-data")
  await click(await until(() => named(t("ui.modeSwitch.everydayLabel"), '[role="radio"]', place()), "Everyday"))
  await until(() => location.pathname === "/", "Home")
  navigate("/files")
  await arrived("files")
  await click(await until(() => named(t("ui.modeSwitch.developLabel"), '[role="radio"]', place()), "Develop"))
  await arrived("data")
  await click(await until(() => named(t("ui.modeSwitch.everydayLabel"), '[role="radio"]', place()), "Everyday"))
  await arrived("files")
})

test("Develop has a new skill and the files of the skills", async () => {
  await open("/agent-data")
  const folder = await until(() => named("plants", '[role="treeitem"]', place()), "the skill")
  await click(one("[data-slot='file-tree-row']", folder) ?? folder)
  const file = await until(() => named("index.ts", '[role="treeitem"]', place()), "its file")
  await click(one("[data-slot='file-tree-row']", file) ?? file)
  await until(() => location.pathname === "/skills/plants/index.ts", "the file")
  await click(await until(() => one('a[href="/skills?new=1"]', place()), "New skill"))
  await until(() => named(t("skillsp.new.title"), '[role="dialog"] h2'), "the dialog")
})

test("the tasks are chats and runs with their state, and a failed read is said", async () => {
  status.tasksFailed = true
  await open("/")
  const links = [...place().querySelectorAll<HTMLElement>("a[data-state]")]
  expect(links.map((a) => a.getAttribute("href"))).toEqual(["/agent/chat_1", "/tasks/run_1"])
  expect(links[1]?.textContent).toContain(t("ui.taskLink.failedLabel"))
  expect(one('[role="alert"]', place())?.textContent).toBe(t("shell.tasks.failed"))
})

test("a lost connection has a banner until the server answers again", async () => {
  await open("/")
  expect(one('[data-connection="lost"]')).toBeNull()
  down = true
  app?.unmount()
  app = mount(<App />)
  const banner = await until(() => one('[data-connection="lost"]'), "the banner")
  down = false
  await click(await until(() => one("button", banner), "Try again"))
  await until(() => !one('[data-connection="lost"]'), "the banner gone")
})

test("the title has the focus after going to another section", async () => {
  await open("/")
  expect(document.activeElement?.tagName).not.toBe("H1")
  await click(await until(() => row("files"), "Files"))
  await arrived("files")
  await until(() => document.activeElement?.tagName === "H1", "the title focused")
  expect(title()).toBe(headingOf("files"))
})

test("the title keeps the focus after the bell's popover closes", async () => {
  await open("/files")
  await click(await until(() => one('[data-slot="inbox-button"]', place()), "the bell"))
  await click(await until(() => seeAll(), "See all"))
  await arrived("inbox")
  await until(() => !one('[data-slot="popover"]'), "the popover gone")
  for (let i = 0; i < 10; i++) await settle()
  expect(document.activeElement?.tagName).toBe("H1")
})

test("a request is answered in the bell, where it says how it ended", async () => {
  await open("/files")
  await click(await until(() => one('[data-slot="inbox-button"]', place()), "the bell"))
  const popover = await until(() => one('[data-slot="popover"]'), "the popover")
  expect(await until(() => named(t("requests.deny"), "button", popover), "Deny")).toBeTruthy()
  await click(await until(() => named(t("requests.allow"), "button", popover), "Allow"))
  await until(() => popover.textContent?.includes(t("requests.done.allowed")), "how it ended")
  expect(decided).toBe("allow-once")
  expect(location.pathname).toBe("/files")
})

test("a run opens as a page of its own, with its output", async () => {
  await open("/tasks/run_1")
  await until(() => document.body.textContent?.includes("The can was empty"), "the output of the run")
})

test("a run is opened under a word for it, and its name is said when it is read", async () => {
  await open("/files")
  await arrived("files")
  const said: string[] = []
  const stop = announcer.subscribe((s) => said.push(s.text))
  navigate("/tasks/run_5")
  await until(() => title() === "plants#soak", "the name of the run")
  await until(() => said.length > 0, "the name said")
  stop()
  expect(said).toEqual(["plants#soak"])
  expect(document.activeElement?.tagName).toBe("H1")
})

test("the run of a task is called by the task, also when the tasks come after the run", async () => {
  await open("/files")
  await arrived("files")
  const said: string[] = []
  const stop = announcer.subscribe((s) => said.push(s.text))
  const tasks = Promise.withResolvers<void>()
  tasksReady = tasks.promise
  navigate("/tasks/run_6")
  await until(() => title() === "plants#soak", "the run")
  tasks.resolve()
  await until(() => title() === "Water the plants", "the task")
  await until(() => said.length > 0, "the name said")
  stop()
  expect(said).toEqual(["Water the plants"])
})

test("low space is among what waits and leads to the storage", async () => {
  status.lowSpace = true
  await open("/files")
  const bell = await until(() => one('[data-slot="inbox-button"]', place()), "the bell")
  expect(bell.textContent + (bell.getAttribute("aria-label") ?? "")).toContain("3")
  await click(bell)
  await click(await until(() => named(t("requests.bell.spaceAction"), "button"), "low space"))
  await settle()
  expect(location.pathname).not.toBe("/files")
})

test("a run that works leads to its screen", async () => {
  status.activity.live = [{ id: "run_1", agent: "Owner", display: 0, skill: "plants", status: "running", steps: [] }]
  await open("/files")
  const watch = mount(
    <StatusProvider>
      <WatchRun id="run_1" />
      <WatchRun id="run_2" />
    </StatusProvider>,
  )
  const label = t("shell.run.watch")
  await click(await until(() => named(label, "button"), "Watch"))
  expect([...document.querySelectorAll("button")].filter((b) => b.textContent === label)).toHaveLength(1)
  await until(() => location.pathname.startsWith("/phone"), "the phone")
  watch.unmount()
})
