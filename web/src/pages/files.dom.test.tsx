import { afterEach, expect, mock, test } from "bun:test"
import { click, press, until, type Mounted } from "../testing/dom"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { heading, holding, named, openPage, restore, serve, setNarrow } = await import("../testing/page")
const { t } = await import("../i18n")
const { kit } = await import("../i18n/kit.gen")
const { default: Files } = await import("./files")

let app: Mounted | undefined

afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.replaceChildren()
  restore()
})

const files = () =>
  serve({
    "/device": { name: "Test phone", state: "running", connected: true },
    "/files": (_sent: unknown, url: URL) =>
      url.searchParams.get("path") === "/Download"
        ? { entries: [{ name: "ticket.bin", type: "file", size: 2048, modifiedAt: 1 }], total: 1 }
        : { entries: [{ name: "Download", type: "dir", size: 0, modifiedAt: 1 }], total: 1 },
    "/files/usage": { known: true, used: 2 * 1024 ** 3, total: 32 * 1024 ** 3 },
  })

const more = () => document.querySelector<HTMLElement>('[data-slot="page-header-extra"] [data-slot="more-menu"]')

test("on a narrow screen folders open in place and a file stands alone with its actions in the menu", async () => {
  setNarrow(true)
  files()
  app = await openPage("/files", Files)
  expect(document.querySelector('[data-slot="storage-tree"]')).toBeNull()
  await click(await until(() => holding("Download"), "the folder"))
  await until(() => heading() === "Download", "the folder in the top line")
  await click(await until(() => holding("ticket.bin"), "the file"))
  await until(() => heading() === "ticket.bin", "the file in the top line")
  await click(await until(more, "More"))
  for (const label of ["Download", "Rename", "Delete"])
    expect(await until(() => holding(label, "[role=menuitem]"), label)).toBeTruthy()
  await click(holding("Rename", "[role=menuitem]")!)
  await until(() => document.querySelector('[role="dialog"] input'), "the new name")
})

test("on a narrow screen a folder goes back to the one above it and can become a grid", async () => {
  setNarrow(true)
  files()
  app = await openPage("/files?path=%2FDownload", Files)
  await until(() => holding("ticket.bin"), "the file")
  await click(await until(more, "More"))
  await click(await until(() => named(t("files.toolbar.view.asGrid"), "[role=menuitem]"), "the grid"))
  await until(() => document.querySelector('[data-slot="file-grid"]'), "the grid")
  await click(named(t("files.page.back"))!)
  await until(() => heading() === t("shell.section.files"), "all files")
})

test("on a wide screen the folders and the preview stay beside the list", async () => {
  setNarrow(false)
  files()
  app = await openPage("/files?path=%2FDownload", Files)
  await click(await until(() => holding("ticket.bin"), "the file"))
  expect(document.querySelector('[data-slot="storage-tree"]')).toBeTruthy()
  expect(heading()).toBe(t("shell.section.files"))
  await click(named(t("files.toolbar.newFolder"))!)
  await until(() => document.querySelector('[role="dialog"] input'), "the name of the folder")
})

const saved = { app: "com.example.browser", profile: 0, kind: "print", type: "application/pdf", at: 1 }
const ticket = { id: "1", path: "/Download/ticket.pdf", name: "ticket.pdf", size: 2048, ...saved }
const paper = { app: "paperless", title: "Paperless" }

function appFiles(answers: Parameters<typeof serve>[0] = {}) {
  return serve({
    "/device": { name: "Test phone", state: "running", connected: true },
    "/files": {
      entries: [
        { name: "ticket.pdf", type: "file", size: 2048, mtime: 1, saved },
        { name: "notes.bin", type: "file", size: 1, mtime: 1 },
      ],
      total: 2,
    },
    "/files/usage": { known: false, used: 0, total: 0 },
    "/files/saved": { files: [ticket], apps: [{ app: saved.app, profile: 0, files: 1 }] },
    "/files/takers": [paper],
    "/apps/workspaces": { apps: [{ app: saved.app, package: saved.app, label: "Chrome", user: 0 }] },
    ...answers,
  })
}

const status = () => document.querySelector('[data-slot="callout"]')?.closest('[role="status"]')?.textContent ?? ""

for (const narrow of [true, false]) {
  const width = narrow ? "narrow" : "wide"

  test(`a file says its app and how it came, on a ${width} screen`, async () => {
    setNarrow(narrow)
    appFiles()
    app = await openPage("/files?path=%2FDownload", Files)
    const row = await until(() => holding("Chrome · Printed"), "the app of the file")
    expect(row.textContent).toContain("ticket.pdf")
    expect(row.querySelector('[data-slot="app-icon"]')).toBeTruthy()
    expect(holding("notes.bin")?.querySelector('[data-slot="app-icon"]')).toBeNull()
    await click(row)
    const link = await until(() => document.querySelector(`a[href="/apps/${saved.app}"]`), "the way to the app")
    expect(link.closest("[data-slot=key-value-row]")?.textContent).toBe("Printed byChrome")
  })

  test(`a file goes to an app on the server from its button, on a ${width} screen`, async () => {
    setNarrow(narrow)
    const folder = `/${width}`
    const sent = appFiles({
      "POST /files/send": { path: ticket.path, app: "paperless", name: "ticket.pdf", taken: false },
    })
    app = await openPage(`/files?path=${folder}`, Files)
    await click(await until(() => holding("ticket.pdf"), "the file"))
    await click(await until(() => named("Send to Paperless", "button"), "Send"))
    await until(() => status().includes("ticket.pdf was sent to Paperless"), "that it was sent")
    expect(sent).toEqual([
      { method: "POST", path: "/files/send", body: { path: `${folder}/ticket.pdf`, app: "paperless" } },
    ])
    expect(named("Open Paperless", "a")?.getAttribute("href")).toBe("/apps/server/app/paperless")
  })
}

test("an app that is off is named as off, and the file goes once it runs", async () => {
  setNarrow(false)
  let off = true
  appFiles({
    "POST /files/send": () =>
      off ? new Response(JSON.stringify({ code: "state" }), { status: 409 }) : { path: ticket.path, app: "paperless" },
  })
  app = await openPage("/files?path=%2FOff", Files)
  await click(await until(() => named("More for ticket.pdf"), "the menu of the row"))
  await click(await until(() => holding("Send to Paperless", "[role=menuitem]"), "Send"))
  await until(() => status().includes("Paperless is off"), "that it is off")
  expect(named("Open Paperless", "a")).toBeTruthy()
  off = false
  await click(named(t("files.send.again"), "button")!)
  await until(() => status().includes("was sent to Paperless"), "that it was sent")
})

test("a file that did not arrive says why, and belongs to that file alone", async () => {
  setNarrow(false)
  appFiles({ "POST /files/send": () => new Response(JSON.stringify({ code: "takes-none" }), { status: 409 }) })
  app = await openPage("/files?path=%2FLate", Files)
  await click(await until(() => holding("ticket.pdf"), "the file"))
  await click(await until(() => named("Send to Paperless", "button"), "Send"))
  await until(() => status().includes("Paperless did not get ticket.pdf"), "the failure")
  expect(status()).toContain(t("serverapps.error.takesNone"))
  await click(holding("notes.bin")!)
  await until(() => status() === "", "nothing about the other file")
})

test("with several apps the button opens their list, with none there is no button", async () => {
  setNarrow(false)
  const sent = appFiles({ "/files/takers": [paper, { app: "drive", title: "Drive" }], "POST /files/send": {} })
  app = await openPage("/files?path=%2FBoth", Files)
  await click(await until(() => holding("ticket.pdf"), "the file"))
  await click(await until(() => named(t("files.send.menu"), "button"), "Send to"))
  await click(await until(() => holding("Drive", "[role=menuitem]"), "the second app"))
  await until(() => sent.length === 1, "the request")
  expect(sent[0]?.body).toMatchObject({ app: "drive" })
  app.unmount()
  appFiles({ "/files/takers": [] })
  app = await openPage("/files?path=%2FBoth", Files)
  await click(await until(() => holding("ticket.pdf"), "the file"))
  await until(() => document.querySelector('[data-slot="file-preview-actions"]'), "the actions")
  expect(document.body.textContent).not.toContain("Send to")
})

test("the files of one app stand together with their folders, and the filter leads back", async () => {
  setNarrow(false)
  const asked: (string | null)[] = []
  appFiles({
    "/files/saved": (_sent: unknown, url: URL) => {
      asked.push(url.searchParams.get("app"))
      return { files: [ticket], apps: [{ app: saved.app, profile: 0, files: 1 }] }
    },
  })
  app = await openPage(`/files?app=${saved.app}`, Files)
  await until(() => holding("Chrome · Printed · Test phone / Download"), "the file with its folder")
  expect(asked).toContain(saved.app)
  expect(document.querySelector("table")?.getAttribute("aria-label")).toBe("Files of Chrome")
  expect(named(t("files.toolbar.upload"))).toBeUndefined()
  const filter = await until(() => named(t("files.app.filter"), "[role=combobox]"), "the filter")
  expect(filter.textContent).toBe("Chrome")
  filter.focus()
  await press("Enter")
  await click(await until(() => holding(t("files.app.all"), "[role=option]"), "all apps"))
  await until(() => holding("notes.bin"), "the folder")
  expect(location.pathname + location.search).toBe("/files")
})

test("an app without files says so", async () => {
  setNarrow(true)
  appFiles({ "/files/saved": { files: [], apps: [] } })
  app = await openPage(`/files?app=${saved.app}`, Files)
  await until(() => document.body.textContent?.includes("No files of Chrome"), "that there are none")
})

test("a file for an app that is off waits in its folder, and the page says so", async () => {
  setNarrow(false)
  appFiles({ "POST /files/send": {}, "/server-apps": [{ id: "paperless", state: "stopped" }] })
  app = await openPage("/files?path=%2FWaits", Files)
  await click(await until(() => holding("ticket.pdf"), "the file"))
  await click(await until(() => named("Send to Paperless", "button"), "Send"))
  await until(() => status().includes("Paperless is off. It gets ticket.pdf once it runs."), "that it waits")
  expect(named(t("files.send.again"), "button")).toBeUndefined()
})

test("the files of a copy of an app are read, sent and deleted in the storage of its profile", async () => {
  setNarrow(false)
  const copy = { ...ticket, profile: 10 }
  const asked: string[] = []
  const sent = appFiles({
    "/files/saved": { files: [copy], apps: [{ app: saved.app, profile: 10, files: 1 }] },
    "POST /files/send": {},
    "DELETE /files": (_sent: unknown, url: URL) => {
      asked.push(url.search)
      return { deleted: true }
    },
  })
  app = await openPage(`/files?app=${saved.app}%4010`, Files)
  await click(await until(() => holding("ticket.pdf"), "the file"))
  await click(await until(() => named("Send to Paperless", "button"), "Send"))
  await until(() => sent.length === 1, "the request")
  expect(sent[0]?.body).toEqual({ path: "/Download/ticket.pdf", app: "paperless", profile: 10 })
  await click(named("More for ticket.pdf", "td button")!)
  await until(() => named("Delete", "[role=menuitem]"), "the menu")
  expect(named(kit.fileActionsMenu.move, "[role=menuitem]")).toBeUndefined()
  await click(named("Delete", "[role=menuitem]")!)
  const box = await until(() => document.querySelector('[role="alertdialog"], [role="dialog"]'), "the question")
  await click(named(kit.deleteFilesDialog.confirm, "button", box)!)
  await until(() => asked.length === 1, "the deletion")
  expect(asked[0]).toContain("profile=10")
})
