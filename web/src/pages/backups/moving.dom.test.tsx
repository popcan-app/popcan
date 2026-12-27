import { afterEach, expect, mock, test } from "bun:test"
import { backupPlace, backupsServer, type BackupState } from "../../testing/backups"
import { button, byText, click, mount, until, type Mounted } from "../../testing/dom"
import { main, server } from "../../testing/machines"
import { serverApp } from "../../testing/server-apps"
import { Refusal, serve } from "../../testing/server"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { t } = await import("../../i18n")
const { StatusProvider } = await import("../../shell/status")
const { MovePage, SuggestedPlaces } = await import("./moving")

let app: Mounted | undefined
let stop: (() => void) | undefined
const clicked: string[] = []

afterEach(() => {
  app?.unmount()
  app = undefined
  stop?.()
  clicked.length = 0
  Reflect.deleteProperty(HTMLAnchorElement.prototype, "click")
})

function open(over: Partial<BackupState> = {}, more: Parameters<typeof serve>[0] = {}) {
  HTMLAnchorElement.prototype.click = function () {
    clicked.push(this.getAttribute("href") ?? "")
  }
  const b = backupsServer(over)
  const net = serve({ ...b.routes, ...more })
  stop = net.stop
  return { ...b, net }
}

test("the file is made, loaded once by itself, and the next steps are said", async () => {
  const b = open()
  app = mount(
    <StatusProvider>
      <MovePage />
    </StatusProvider>,
  )
  await until(() => byText("h2", "Take Popcan to another server"), "Take Popcan to another server")
  await click(await button("Download"))
  await until(() => byText("h2", "Making the file"), "Making the file")
  expect(b.net.sent("POST", "/backups-move")).toEqual([{ phone: false }])
  expect(clicked).toEqual([])
  b.finish()
  await until(() => byText("h2", "The file is ready"), "The file is ready")
  await until(() => clicked.length > 0, "the download")
  expect(clicked).toEqual(["/api/v1/backups-move/mv_1/file"])
  expect(document.body.textContent).toContain("popcan-off")
  await click(await button("Delete the file here"))
  await until(() => byText("h2", "Take Popcan to another server"), "Take Popcan to another server")
}, 10_000)

test("the phone goes along unless the owner says otherwise", async () => {
  const b = open({ move: { state: "none", things: [], offered: ["popcan", "phone"] } })
  app = mount(
    <StatusProvider>
      <MovePage />
    </StatusProvider>,
  )
  await until(() => byText("h2", "Take Popcan to another server"), "Take Popcan to another server")
  expect(document.body.textContent).toContain("Popcan backs up the phone first")
  await click(await button("Download"))
  await until(() => byText("h2", "Making the file"), "Making the file")
  expect(b.net.sent("POST", "/backups-move")).toEqual([{ phone: true }])
  b.finish()
}, 10_000)

test("a place of the old server is used only after a yes", async () => {
  const b = open({ suggested: [backupPlace({ id: "nas", kind: "sftp", name: "Hallway" })] })
  let changed = 0
  app = mount(
    <StatusProvider>
      <SuggestedPlaces places={b.state.suggested} onChanged={() => changed++} />
    </StatusProvider>,
  )
  await click(await until(() => document.querySelector("[aria-label='Use Hallway']"), "the place"))
  await until(() => byText("[role=alertdialog] h2", "Is the old server off for good?"), "the question")
  expect(b.state.suggested.length).toBe(1)
  await click(await button("It is off, go on there"))
  await until(() => changed === 1, "accepted")
  expect(b.state.places.map((p) => p.id)).toEqual(["here", "nas"])
})

test("a place where a server was cut off goes on after the owner's word about every server", async () => {
  const sent: unknown[] = []
  const b = open(
    { suggested: [backupPlace({ id: "nas", kind: "sftp", name: "Hallway", error: "locked" })] },
    {
      "POST /backups-places/nas/accept": (body: unknown) => {
        sent.push(body)
        return { place: backupPlace({ id: "nas" }) }
      },
    },
  )
  app = mount(
    <StatusProvider>
      <SuggestedPlaces places={b.state.suggested} onChanged={() => undefined} />
    </StatusProvider>,
  )
  await click(await until(() => document.querySelector("[aria-label='Use Hallway']"), "the place"))
  expect(document.body.textContent).toContain(t("machines.take.stores.locked"))
  await until(
    () => byText("[role=alertdialog] h2", t("machines.take.stores.ask.title", { name: "Hallway" })),
    "the question",
  )
  await click(await button("It is off, go on there"))
  await until(() => sent.length === 1, "the word")
  expect(sent).toEqual([{ off: true }])
})

const on = (key: string) => ({ key, value: "true", kind: "bool", group: "x", isSet: true })

test("apps that stay on this server are named before the file is made, with the way to move them", async () => {
  open(
    { move: { state: "none", things: [], offered: ["popcan", "app:wiki"] } },
    {
      "GET /settings": () => [on("serverapps.enabled"), on("machines.enabled")],
      "GET /machines": () => [main(), server()],
      "GET /server-apps": () => [
        serverApp(),
        serverApp({ id: "wiki", title: "Wiki" }),
        serverApp({ id: "films", title: "Films", machine: "m_attic" }),
      ],
    },
  )
  app = mount(
    <StatusProvider>
      <MovePage />
    </StatusProvider>,
  )
  await until(() => document.body.textContent?.includes("1 app on this server does not come along"), "the apps")
  await until(() => document.querySelector('a[href="/apps/server/app/notes/move"]'), "the way to move it")
  expect(document.body.textContent).not.toContain("Wiki")
  expect(document.body.textContent).not.toContain("Films")
})

test("apps that could not be read are not passed over in silence", async () => {
  let works = false
  open(
    { move: { state: "none", things: [], offered: ["popcan"] } },
    {
      "GET /settings": () => [on("serverapps.enabled")],
      "GET /server-apps": () => {
        return works ? [serverApp()] : new Refusal(503)
      },
    },
  )
  app = mount(
    <StatusProvider>
      <MovePage />
    </StatusProvider>,
  )
  const again = await until(() => byText("button", t("ui.loadError.retryLabel")), "the way to ask again")
  works = true
  await click(again)
  await until(() => document.body.textContent?.includes("1 app on this server does not come along"), "the apps")
})

test("with several servers the page names the way without a file and the taking over", async () => {
  const settings = [{ key: "machines.enabled", value: "true", kind: "bool", group: "x", isSet: true }]
  const page = (
    <StatusProvider>
      <MovePage />
    </StatusProvider>
  )
  const more = { "GET /settings": () => settings, "GET /machines": () => [main(), server()] }
  open({ move: { state: "ready", id: "mv_1", name: "a.popcan", bytes: 1, things: [], offered: [] } }, more)
  app = mount(page)
  await until(() => document.body.textContent?.includes(t("backups.move.step.servers")), "the last step")
  expect(document.querySelector('a[href="/settings/servers/move"]')).not.toBeNull()
  app.unmount()
  stop?.()
  open({ move: { state: "ready", id: "mv_1", name: "a.popcan", bytes: 1, things: [], offered: [] } })
  app = mount(page)
  await until(() => byText("h2", "The file is ready"), "The file is ready")
  expect(document.querySelector('a[href="/settings/servers/move"]')).toBeNull()
})
