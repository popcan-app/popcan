import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import type {
  ServerAppCheck,
  ServerAppDetail,
  ServerAppEdit,
  ServerAppFiles,
  ServerAppOwnFile,
  ServerAppOwnFiles,
} from "../../api/api.gen"
import { navigate } from "../../lib/router"
import { button, byText, click, type Mounted, settle, type, until } from "../../testing/dom"
import { editor, write, written } from "../../testing/editor"
import { named, openPage, restore, type Sent, serve, setNarrow } from "../../testing/page"
import { check, COMPOSE, detail, job, notice, offered, plan } from "../../testing/server-apps"
import { heldWork } from "./own-files"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { default: Apps } = await import("../apps")

let page: Mounted | undefined
beforeEach(() => heldWork.change(() => ({})))
afterEach(() => {
  page?.unmount()
  page = undefined
  restore()
})

type Answers = Parameters<typeof serve>[0]

const MB = 2 ** 20
const FILE = "/apps/server/app/notes/file"
const BASE = { "/settings": [{ key: "serverapps.enabled", value: "true", kind: "string", group: "x", isSet: true }] }
const own = (path: string, more: Partial<ServerAppOwnFile> = {}): ServerAppOwnFile => ({
  path,
  size: 5,
  text: true,
  run: false,
  fill: false,
  used: false,
  ...more,
})
const files = (list: ServerAppOwnFile[], version = "v1"): ServerAppOwnFiles => ({
  files: list,
  most: 10 * MB,
  mostFiles: 500,
  mostOne: 2 * MB,
  size: 10,
  version,
})
const line = (more: Partial<ServerAppCheck["lines"][number]>) => ({
  answer: "refused",
  code: "full-rights",
  column: 5,
  detail: "",
  file: "compose.yaml",
  line: 5,
  path: "services.web.privileged",
  service: "web",
  ...more,
})

const says = (text: string) => until(() => document.body.textContent?.includes(text), text)
const labelled = (name: string) => until(() => named(name, "button, a, input"), name)
const inTree = (name: string) => byText('[role="treeitem"] *', name)?.closest<HTMLElement>('[role="treeitem"]')
const pick = async (name: string) => {
  const row = await until(() => inTree(name), `${name} in the list`)
  await click(byText('[role="treeitem"] *', name) ?? row)
}
const fromMenu = async (menu: string, item: string) => {
  await click(await labelled(menu))
  await click(await until(() => named(item, '[role="menuitem"]'), item))
}
const tab = (name: string) =>
  until(
    () => [...document.querySelectorAll('[data-slot="editor-tab-button"]')].some((e) => e.textContent?.includes(name)),
    `tab ${name}`,
  )
const inDialog = (text: string) =>
  until(() => byText('[role="dialog"] button, [role="alertdialog"] button', text), `${text} in the dialog`)

function give(input: Element, given: readonly File[]): void {
  Object.defineProperty(input, "files", { configurable: true, value: given })
  input.dispatchEvent(new Event("change", { bubbles: true }))
}

async function open(answers: Answers = {}, more: Partial<ServerAppDetail> = {}, path = FILE): Promise<Sent[]> {
  const sent = serve({
    ...BASE,
    "/server-apps": [],
    "/server-apps/notes": detail(more),
    "/server-apps/notes/files": files([own("app.conf"), own("conf/a.ini"), own("logo.png", { text: false })]),
    "/server-apps/notes/files/content": () => new Response("a = 1\n"),
    "POST /server-apps/check": check(),
    "POST /server-apps/notes/files/check": check(),
    ...answers,
  })
  page = await openPage(path, Apps)
  await editor()
  return sent
}
const lastEdit = (sent: readonly Sent[]) => sent.findLast((s) => s.path.endsWith("/files/check"))?.body as ServerAppEdit

test("a fault comes to its line a moment after typing, and a press leads there", async () => {
  const sent = await open({
    "POST /server-apps/check": ({ body }: Sent) =>
      (body as ServerAppFiles).compose.includes("privileged") ? check({ plan: undefined, lines: [line({})] }) : check(),
  })
  await write(COMPOSE.replace("    privileged: true\n", ""))
  await says("Nothing to mend.")
  await write(COMPOSE)
  await says("One line cannot stay")
  await until(() => document.querySelector(".cm-lintRange-error")?.textContent === "privileged", "the mark")
  await click(await button(/^Line 5\. /))
  const { state } = await editor()
  expect(state.doc.lineAt(state.selection.main.head).number).toBe(5)
  expect(sent.every((s) => s.path === "/server-apps/check")).toBe(true)
})

test("the place in the file is explained", async () => {
  await open()
  const view = await editor()
  view.dispatch({ selection: { anchor: view.state.doc.toString().indexOf("mem_limit") + 2 } })
  await until(() => byText("p span", "mem_limit"), "the word at the cursor")
})

test("an example of the guide goes into the file, and says then where it is", async () => {
  await open()
  await click(await button("Guide"))
  await click(await labelled("Put it into the file: Ask for a password"))
  expect(await written()).toContain("x-popcan:")
  expect(await written()).toStartWith(COMPOSE.trimEnd())
  await until(
    () => named(`Ask for a password: In line 7 already`) ?? byText("button", /^In line \d+ already$/),
    "there",
  )
})

test("new files and folders are made, renamed and removed, and only what changed is sent", async () => {
  const sent = await open()
  await pick("app.conf")
  await tab("app.conf")
  await until(async () => (await written()) === "a = 1\n", "its text")
  await write("a = 2\n")
  await fromMenu("Add", "New file")
  await type('[role="dialog"] input', "agents.md")
  await click(await inDialog("Make it"))
  await says("read a file of this name in their own way")
  await type('[role="dialog"] input', "run.sh")
  await click(await inDialog("Make it"))
  await tab("run.sh")
  await write("#!/bin/sh\n")
  await pick("conf")
  await fromMenu("More for conf", "Rename")
  await type('[role="dialog"] input', "settings")
  await click(await inDialog("Rename"))
  await until(() => inTree("settings"), "the new name")
  await pick("logo.png")
  await says("It is not text, so it cannot be changed here")
  await fromMenu("More for logo.png", "Remove")
  await until(() => !inTree("logo.png"), "it is gone")
  await until(() => lastEdit(sent)?.changes?.length === 4, "a look at all of it")
  expect(lastEdit(sent)).toEqual({
    base: "v1",
    files: { compose: COMPOSE },
    changes: [
      { do: "remove", path: "logo.png" },
      { do: "rename", path: "conf/a.ini", to: "settings/a.ini" },
      { do: "put", path: "app.conf", text: "a = 2\n" },
      { do: "put", path: "run.sh", text: "#!/bin/sh\n" },
    ],
  })
})

test("a folder with files is removed only after a question", async () => {
  await open()
  await pick("conf")
  await fromMenu("More for conf", "Remove")
  await says("One file in it goes too.")
  await click(await inDialog("Remove"))
  await until(() => !inTree("conf"), "it is gone")
})

test("chosen files come in, a picture is sent apart, and one too large is led to the app's own folder", async () => {
  const sent = await open({ "POST /server-apps/notes/files/uploads": { id: "u1", size: 3 } })
  const input = document.querySelector('input[aria-label="Add files from this device"]')
  if (!input) throw new Error("no input")
  give(input, [
    new File(["b = 1\n"], "été.conf"),
    new File([new Uint8Array([0, 255, 1])], "icon.png"),
    new File([new Uint8Array(2 * MB + 1)], "film.mkv"),
  ])
  await says("“film.mkv” is larger than")
  await says("“été.conf” is now ete.conf")
  expect((await labelled("Put it into the app's own folder")).getAttribute("href")).toBe("/apps/server/app/notes/data")
  await until(() => lastEdit(sent)?.changes?.length === 2, "a look at both")
  expect(lastEdit(sent).changes).toEqual([
    { do: "put", path: "ete.conf", text: "b = 1\n" },
    { do: "put", path: "icon.png", upload: "u1" },
  ])
  expect(sent.filter((s) => s.path.endsWith("/uploads"))).toHaveLength(1)
})

test("dropped files come into the list", async () => {
  await open()
  await until(() => inTree("app.conf"), "the files that are there")
  const side = await until(() => document.querySelector('section[aria-label="Files"]'), "the files")
  const drop = new Event("drop", { bubbles: true, cancelable: true })
  const data = { types: ["Files"], items: [], files: [new File(["x\n"], "seed.sql")] }
  Object.defineProperty(drop, "dataTransfer", { value: data })
  side.dispatchEvent(drop)
  await tab("seed.sql")
  expect(await written()).toBe("x\n")
})

test("a file is used in the compose file of an own app", async () => {
  await open()
  await pick("app.conf")
  await fromMenu("More for app.conf", "Use it in the compose file")
  await type('[role="dialog"] input', "etc")
  await click(await inDialog("Write the line"))
  await until(() => document.querySelector('[role="dialog"] [aria-invalid="true"]'), "the fault")
  await type('[role="dialog"] input', "/etc/app.conf")
  await click(await inDialog("Write the line"))
  await until(async () => (await written()).includes("    volumes:\n"), "the line")
  expect(await written()).toContain("- ./files/app.conf:/etc/app.conf:ro\n")
})

test("a file is used in the changes of the owner when the app came from the shop", async () => {
  await open({}, { checked: "checked" })
  await pick("app.conf")
  await fromMenu("More for app.conf", "Use it in the compose file")
  await click(await inDialog("Write the line"))
  await says("Your changes")
  await until(async () => (await written()).includes("./files/app.conf"), "the line")
  expect(JSON.parse(await written())).toEqual({
    services: { web: { volumes: ["./files/app.conf:/etc/app.conf:ro"] } },
  })
})

test("changes stay while the owner looks elsewhere, and can be dropped", async () => {
  await open()
  await write(`${COMPOSE}# mine\n`)
  navigate("/apps/server/app/notes")
  await until(() => !document.querySelector(".cm-editor"), "another page")
  navigate(FILE)
  await says("What you changed earlier is still here.")
  expect(await written()).toBe(`${COMPOSE}# mine\n`)
  await click(await button("Drop my changes"))
  await click(await inDialog("Drop my changes"))
  await until(async () => (await written()) === COMPOSE, "the kept text")
  expect(byText("button", "Drop my changes")).toBeUndefined()
})

for (const [press, left] of [
  ["Go on with mine", "mine\n"],
  ["Take the newer one", "a = 1\n"],
] as const)
  test(`a newer version from elsewhere is said: ${press}`, async () => {
    let version = "v1"
    const answers = { "/server-apps/notes/files": () => files([own("app.conf")], version) }
    await open(answers)
    await pick("app.conf")
    await until(async () => (await written()) === "a = 1\n", "its text")
    await write("mine\n")
    version = "v2"
    page?.unmount()
    await open(answers)
    await says("The files were changed in the meantime")
    expect(byText("button", "Check the change")?.hasAttribute("disabled") ?? true).toBe(true)
    await click(await button(press))
    if (press === "Take the newer one") await click(await inDialog("Drop my changes"))
    await until(() => !document.body.textContent?.includes("in the meantime"), "the choice")
    await pick("app.conf")
    await until(async () => (await written()) === left, left)
  })

test("after the look the change is applied with the files beside the compose file", async () => {
  const change = { what: "own-file", subject: "app.conf", service: "web", old: "1", new: "2", weight: "same" }
  const answer = check({ plan: plan({ changes: [change] }) })
  const sent = await open({
    "POST /server-apps/notes/files/check": answer,
    "POST /server-apps/notes/files/change": answer,
    "POST /server-apps/notes/apply": { asks: false, job: job() },
  })
  await pick("app.conf")
  await until(async () => (await written()) === "a = 1\n", "its text")
  await write("a = 2\n")
  await click(await until(() => byText("footer button", /^(?!Drop)/), "the look"))
  await says("The file “app.conf” changes")
  await click(await button("Apply the change"))
  await until(() => location.pathname === "/apps/server/app/notes", "the page of the app")
  expect(sent.slice(-2).map((s) => s.path)).toEqual(["/server-apps/notes/files/change", "/server-apps/notes/apply"])
  expect((sent.at(-2)?.body as ServerAppEdit | undefined)?.changes).toEqual([
    { do: "put", path: "app.conf", text: "a = 2\n" },
  ])
  expect(heldWork.get()).toEqual({})
})

test("files that change nothing in the app are kept, and nothing is applied", async () => {
  const sent = await open({ "POST /server-apps/notes/files/change": check() })
  await pick("app.conf")
  await until(async () => (await written()) === "a = 1\n", "its text")
  await write("a = 2\n")
  await click(await until(() => byText("footer button", /^(?!Drop)/), "the look"))
  await says("The app goes on as it is.")
  await click(await button("Keep the files"))
  await until(() => location.pathname === "/apps/server/app/notes", "the page of the app")
  expect(sent.at(-1)?.path).toBe("/server-apps/notes/files/change")
  expect(heldWork.get()).toEqual({})
})

const shown = () => document.querySelector<HTMLElement>('section[aria-label="compose.yaml"]')?.hidden === false

test("on a phone there is one thing at a time", async () => {
  setNarrow(true)
  await open()
  expect(shown()).toBe(true)
  expect(inTree("app.conf")).toBeUndefined()
  await click(await until(() => named("Files", '[role="radio"], [role="tab"], button'), "Files"))
  expect(shown()).toBe(false)
  await pick("app.conf")
  await until(() => !document.querySelector('section[aria-label="Files"]'), "the editor again")
  await click(await until(() => named("Guide", '[role="radio"], [role="tab"], button'), "Guide"))
  await says("A compose file says which programs an app has.")
})

test("without the files beside it the compose file can still be changed", async () => {
  await open({ "/server-apps/notes/files": undefined })
  await says("Popcan could not read the files beside the compose file.")
  expect(named("Add")).toBeUndefined()
  await write(`${COMPOSE}# mine\n`)
  await says("Nothing to mend.")
})

test("the way to git is said in one line", async () => {
  await open()
  await says("All of this lies in your git in server/notes.")
  expect((await labelled("Settings of git")).getAttribute("href")).toBe("/settings/advanced/git")
})

test("the file of a listed app is read in the same editor before the installation", async () => {
  serve({
    ...BASE,
    "/server-apps": [],
    "/address/apps": { way: "ports", example: "", problems: [], apps: [] },
    "/server-shelf/notice": notice(),
    "/server-shelf/album": offered(),
    "POST /server-apps/check": check({ app: "album", checked: "checked" }),
  })
  page = await openPage("/apps/server/shop/album", Apps)
  const details = await until(
    () =>
      [...document.querySelectorAll("details")].find((d) =>
        /The file/.test(d.querySelector("summary")?.textContent ?? ""),
      ),
    "the file",
  )
  expect(document.querySelector(".cm-editor")).toBeNull()
  details.open = true
  details.dispatchEvent(new Event("toggle"))
  const { state } = await editor()
  expect(state.readOnly).toBe(true)
  await settle()
})

test("a compose folder from another server becomes the app, without its .env", async () => {
  const sent = await open({}, {}, "/apps/server/file")
  const compose =
    "name: site\nservices:\n  web:\n    volumes:\n      - ./nginx.conf:/etc/nginx/nginx.conf\n      - ./data:/data\n"
  const given = [
    new File([compose], "docker-compose.yml"),
    new File(["PASSWORD=x\n"], ".env"),
    new File(["user www;\n"], "nginx.conf"),
  ]
  for (const f of given) Object.defineProperty(f, "webkitRelativePath", { value: `site/${f.name}` })
  give(
    await until(() => document.querySelector('input[aria-label="Add a folder from this device"]'), "the input"),
    given,
  )
  await says("The compose file of that folder is the text of the app now")
  await says("The file .env stayed out")
  await until(async () => (await written()).includes("- ./files/nginx.conf:/etc/nginx/nginx.conf"), "the line")
  expect(await written()).toContain("- ./data:/data")
  await until(() => sent.some((s) => s.path === "/server-apps/site/files/check"), "a look")
  expect(lastEdit(sent).changes).toEqual([{ do: "put", path: "nginx.conf", text: "user www;\n" }])
})

test("what is typed while a dropped folder is still being read stays", async () => {
  const sent = await open()
  await until(() => inTree("app.conf"), "the files that are there")
  const reading = Promise.withResolvers<ArrayBuffer>()
  const slow = new File(["x\n"], "seed.sql")
  slow.arrayBuffer = () => reading.promise
  const input = await until(
    () => document.querySelector('input[aria-label="Add a folder from this device"]'),
    "the input",
  )
  give(input, [slow, new File(["y\n"], "more.sql")])
  await write(`${COMPOSE}# typed\n`)
  await pick("app.conf")
  await until(async () => (await written()) === "a = 1\n", "its text")
  await write("a = 2\n")
  reading.resolve(new TextEncoder().encode("x\n").buffer)
  await until(() => inTree("more.sql"), "the folder")
  expect(await written()).toBe("a = 2\n")
  await until(() => lastEdit(sent)?.changes?.length === 3, "a look at all of it")
  expect(lastEdit(sent).files?.compose).toBe(`${COMPOSE}# typed\n`)
  expect(lastEdit(sent).changes).toEqual([
    { do: "put", path: "app.conf", text: "a = 2\n" },
    { do: "put", path: "seed.sql", text: "x\n" },
    { do: "put", path: "more.sql", text: "y\n" },
  ])
})

test("a compose file typed while its folder is read is not replaced", async () => {
  await open({}, {}, "/apps/server/file")
  const reading = Promise.withResolvers<string>()
  const slow = new File([""], "compose.yaml")
  slow.text = () => reading.promise
  give(await until(() => document.querySelector('input[aria-label="Add a folder from this device"]'), "the input"), [
    slow,
    new File(["a\n"], "a.conf"),
  ])
  await write("name: mine\n")
  await settle()
  reading.resolve("name: other\n")
  await says("since there is one here already")
  await click(await until(() => byText('[role="treeitem"] *', "compose.yaml"), "the compose file"))
  expect(await written()).toBe("name: mine\n")
})

const packed = () => new File([new Uint8Array([80, 75, 3, 4])], "notes (1).zip", { type: "application/zip" })
const bringPackage = async () =>
  give(await until(() => document.querySelector('input[type="file"][aria-label="Import"]'), "the input"), [packed()])

test("the download of an app becomes a new one, and its files are shown", async () => {
  const sent = await open(
    { "POST /server-apps/notes/import": { answers: false, kept: check() } },
    {},
    "/apps/server/file",
  )
  await button("Import")
  await bringPackage()
  const name = await until(() => document.querySelector<HTMLInputElement>('[role="dialog"] input'), "the name")
  expect(name.value).toBe("notes")
  await type('[role="dialog"] input', "No Name")
  await click(await inDialog("Import"))
  await says("Use small letters, digits and hyphens")
  expect(sent.some((s) => s.path.endsWith("/import"))).toBe(false)
  await type('[role="dialog"] input', "notes")
  await click(await inDialog("Import"))
  await until(() => location.pathname === FILE, "the files of the app")
  expect(sent.filter((s) => s.path.endsWith("/import"))).toHaveLength(1)
})

test("an import takes the place of no app, and says when the file is something else", async () => {
  const sent = await open({ "/server-apps": [detail()] }, {}, "/apps/server/file")
  await bringPackage()
  await click(await inDialog("Import"))
  await says("You have an app with this name already.")
  expect(sent.some((s) => s.path.endsWith("/import"))).toBe(false)
  page?.unmount()
  await open(
    { "POST /server-apps/notes/import": () => new Response('{"detail":"this cannot be used"}', { status: 422 }) },
    {},
    "/apps/server/file",
  )
  await bringPackage()
  await click(await inDialog("Import"))
  await says("This is not the download of an app.")
  expect(location.pathname).toBe("/apps/server/file")
})

test("an app that is kept has no import", async () => {
  await open()
  expect(byText("button", "Import")).toBeUndefined()
})
