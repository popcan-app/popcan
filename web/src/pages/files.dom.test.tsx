import { afterEach, expect, mock, test } from "bun:test"
import { click, until, type Mounted } from "../testing/dom"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { heading, holding, named, openPage, restore, serve, setNarrow } = await import("../testing/page")
const { t } = await import("../i18n")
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
