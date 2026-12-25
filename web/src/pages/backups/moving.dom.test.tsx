import { afterEach, expect, mock, test } from "bun:test"
import { backupPlace, backupsServer, type BackupState } from "../../testing/backups"
import { button, byText, click, mount, until, type Mounted } from "../../testing/dom"
import { serve } from "../../testing/server"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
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

function open(over: Partial<BackupState> = {}) {
  HTMLAnchorElement.prototype.click = function () {
    clicked.push(this.getAttribute("href") ?? "")
  }
  const b = backupsServer(over)
  const net = serve(b.routes)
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
  expect(document.body.textContent).toContain("podman stop popcan")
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
