import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import type { BackupPart } from "../../api/api.gen"
import { backupPart, partsServer } from "../../testing/backup-parts"
import { backupsServer, NOW } from "../../testing/backups"
import { byText, click, goTo, mount, press, until, type, type Mounted } from "../../testing/dom"
import { Refusal, serve, type Route } from "../../testing/server"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { StatusProvider } = await import("../../shell/status")
const { FailureLine } = await import("../../shell/failures")
const { t } = await import("../../i18n")
const { default: Backups } = await import("./index")
const { PartsDialog } = await import("./parts")

let app: Mounted | undefined
let net: ReturnType<typeof serve>

/** The same request twice within half a second is sent once. */
const another = () => new Promise((done) => setTimeout(done, 520))

beforeEach(() => goTo("/backups/popcan"))
afterEach(async () => {
  app?.unmount()
  net.stop()
  await another()
})

function open(items?: BackupPart[], more: Record<string, Route> = {}) {
  const p = partsServer(NOW, items)
  net = serve({
    ...backupsServer().routes,
    ...p.routes,
    "GET /backups-status": () => ({ devicesReady: false, phoneBytes: 0, phoneCount: 0, running: false }),
    "GET /system/restart": () => ({ possible: true, started: 5, stopped: [] }),
    "GET /settings": () => [],
    ...more,
  })
  app = mount(
    <StatusProvider>
      <Backups match={{ params: { thing: "popcan" }, query: new URLSearchParams() }} />
      <FailureLine />
    </StatusProvider>,
  )
  return p
}

const text = () => document.body.textContent ?? ""
const shows = (what: string) => until(() => text().includes(what), what)
const inDialog = (name: string) =>
  until(() => byText("[role=dialog] button:not(:disabled), [role=alertdialog] button", name), name)
const row = async (label: string) =>
  click(await until(() => byText("[role=dialog] li button", new RegExp(`^${label}`)), label))

async function menu(label: string, entry: string) {
  const trigger = await until(
    () => document.querySelector<HTMLElement>(`[aria-label^="${label}"]:not(:disabled)`),
    `the menu ${label}`,
  )
  trigger.focus()
  await press("Enter")
  await click(await until(() => byText("[role=menuitem]", entry), entry))
}
const choose = () => menu(t("backups.list.moreOf", { when: "" }).trim(), t("backups.part.title"))
const works = { timeout: 20_000 }

test(
  "one skill comes back alone, after what is replaced and what may be missing was said, and goes back again",
  async () => {
    const p = open([backupPart(), backupPart({ kind: "page", what: "pg_1", name: "Trip", notes: [] })])
    await choose()
    await shows(t("backups.part.page"))
    await row("Shopping")
    await shows(t("backups.part.replaced"))
    await shows(t("backups.part.draft"))
    expect(net.sent("POST", "/backups-parts")).toEqual([])
    await click(await inDialog(t("backups.part.put")))
    await shows(t("backups.part.state.keeping"))
    expect(net.sent("POST", "/backups-parts")).toEqual([{ backup: "bk_1", kind: "skill", what: "shop" }])
    p.finish()
    await shows(t("backups.part.done", { name: "shop" }))
    await menu(t("backups.part.moreOf", { name: "shop" }), t("backups.part.undo"))
    await shows(t("backups.part.state.undoing"))
    p.finish()
    await shows(t("backups.part.undone", { name: "shop" }))
  },
  works,
)

test(
  "what was there before is deleted after a question, and a failure says that nothing changed",
  async () => {
    const p = open()
    await choose()
    await row("Shopping")
    await click(await inDialog(t("backups.part.put")))
    await shows(t("backups.part.state.keeping"))
    p.finish("damaged")
    await shows(t("backups.part.failed", { name: "shop" }))
    await shows(t("backups.trouble.damaged"))
    await another()
    await choose()
    await row("Shopping")
    await click(await inDialog(t("backups.part.put")))
    await shows(t("backups.part.state.keeping"))
    p.finish()
    await menu(t("backups.part.moreOf", { name: "shop" }), t("backups.part.drop"))
    await shows(t("backups.part.dropText"))
    await click(await inDialog(t("common.action.delete")))
    await until(() => !text().includes(t("backups.part.done", { name: "shop" })), "gone")
  },
  works,
)

test("a backup that is still being read says so", async () => {
  const p = open()
  p.state.looks = true
  await choose()
  await shows(t("backups.part.reading"))
  p.state.looks = false
  await until(() => byText("[role=dialog] li button", /^Shopping/), "the skill")
})

test("a backup without parts and a version that cannot do it yet are told in plain words", async () => {
  open([])
  await choose()
  await shows(t("backups.part.none"))
  app?.unmount()
  net.stop()
  open([], { "GET /backups-parts/of/*": () => new Refusal(501, { code: "not-built" }) })
  await choose()
  await shows(t("backups.work.notBuilt"))
})

test("a skill that is gone replaces nothing", async () => {
  open([backupPart({ gone: true })])
  await choose()
  await shows(t("backups.part.gone"))
  await row("Shopping")
  await shows(t("backups.part.goneText"))
  expect(text()).not.toContain(t("backups.part.replaced"))
})

test("an app of the phone says what it loses, is found by its name, and waits for what blocks it", async () => {
  const apps = Array.from({ length: 9 }, (_, i) =>
    backupPart({ kind: "app", what: `com.example.a${i}`, name: `App ${i}`, notes: [] }),
  )
  const bank = backupPart({
    kind: "app",
    what: "com.example.bank",
    name: "Bank",
    notes: ["no-keys", "sign-in", "shared-files"],
  })
  const old = backupPart({ kind: "app", what: "com.example.old", name: "Notes", notes: [], blocked: "older" })
  const p = partsServer(NOW, [...apps, bank, old])
  net = serve(p.routes)
  app = mount(
    <PartsDialog
      of={{ id: "ph_1", created: NOW }}
      now={NOW * 1000}
      onStarted={() => undefined}
      onClose={() => undefined}
    />,
  )
  await type("[name=find]", "nothing like it")
  await shows(t("backups.part.notFound"))
  await type("[name=find]", "bank")
  expect(document.querySelectorAll("[role=dialog] li button")).toHaveLength(1)
  await row("Bank")
  for (const key of ["noKeys", "appSignIn", "sharedFiles"] as const) await shows(t(`backups.part.${key}`))
  await click(await inDialog(t("common.action.back")))
  await row("Notes")
  await shows(t("backups.part.blocked.older"))
  expect(byText("[role=dialog] button", t("backups.part.put"))?.hasAttribute("disabled")).toBe(true)
})

test("a part that still looks through its backup can be ended", async () => {
  const p = open()
  p.state.works = [{ id: "pt_1", backup: "bk_1", kind: "skill", what: "shop", state: "looking", created: NOW }]
  await click(await until(() => byText("button:not(:disabled)", t("common.action.cancel")), "cancel"))
  await until(() => p.state.works.length === 0, "ended")
  expect(net.sent("DELETE", "/backups-parts/pt_1")).toHaveLength(1)
})
