import { afterEach, expect, mock, test } from "bun:test"
import { useEffect, useState } from "react"
import type { ServerAppBucket, ServerAppStorage, ServerAppStorageAsk } from "../../api/api.gen"
import { byText, click, goTo, mount, until, type Mounted } from "../../testing/dom"
import { bucket, cloud, GB, home, move, NOW, offerOf, storageServer, world } from "../../testing/storage"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { firstStorage, StorageChoiceForm, storageFits } = await import("./storage-choice")
const { outsideOf, StorageLines, StorageRemoval } = await import("./storage-line")

let app: Mounted | undefined
let net: ReturnType<typeof storageServer> | undefined
let last: unknown

afterEach(async () => {
  app?.unmount()
  await new Promise((done) => setTimeout(done, 520))
  net?.stop()
  net = undefined
  last = undefined
})

const ask = (more: Partial<ServerAppStorageAsk> = {}): ServerAppStorageAsk => ({
  ask: "Uploads",
  folder: false,
  needed: false,
  slot: "files",
  ...more,
})
const storage = (more: Partial<ServerAppStorage> = {}): ServerAppStorage => ({
  asks: [ask()],
  offers: [offerOf(home()), offerOf(cloud())],
  ...more,
})
const said = () => document.body.textContent ?? ""
const radios = () =>
  [...document.querySelectorAll("[role=radio]")].map((r) => [
    r.getAttribute("aria-checked") === "true",
    r.hasAttribute("disabled"),
  ])

function Choice({ of }: { of: ServerAppStorage }) {
  const [value, setValue] = useState(() => firstStorage(of))
  useEffect(() => {
    last = value
  }, [value])
  return <StorageChoiceForm storage={of} title="Notes" value={value} onValue={setValue} />
}

test("what is chosen first: the usual storage, the folder for files that lie in it, one that works for an app in need", () => {
  expect(firstStorage(undefined)).toEqual({})
  expect(firstStorage(storage())).toEqual({ files: "sto_home" })
  expect(firstStorage(storage({ asks: [ask({ folder: true })] }))).toEqual({ files: "" })
  expect(firstStorage(storage({ offers: [offerOf(cloud())] }))).toEqual({ files: "" })
  const away = offerOf(home(), { why: "away" })
  const needs = storage({ asks: [ask({ needed: true })], offers: [away, offerOf(cloud())] })
  expect(firstStorage(needs)).toEqual({ files: "sto_cloud" })
  expect(storageFits(needs, { files: "sto_cloud" })).toBe(true)
  expect(storageFits(needs, { files: "sto_home" })).toBe(false)
  expect(storageFits(needs, {})).toBe(false)
  expect(storageFits(undefined, {})).toBe(true)
})

test("each kind of files gets its own question, and the sentence under it follows the choice", async () => {
  app = mount(<Choice of={storage({ asks: [ask(), ask({ slot: "thumbs", ask: "Small pictures" })] })} />)
  await until(() => said().includes("Where shall “Small pictures” go?"), "both questions")
  expect(said()).toContain("They are in your backup from the first night.")
  const radio = document.querySelectorAll("[role=radio]")
  if (radio[1]) await click(radio[1])
  await until(() => said().includes("They are not in your backup."), "the warning")
  expect(last).toEqual({ files: "sto_cloud", thumbs: "sto_home" })
  if (radio[2]) await click(radio[2])
  await until(() => said().includes("You cannot move them to a storage later."), "the folder")
  expect(last).toEqual({ files: "", thumbs: "sto_home" })
})

test("a storage that does not fit stands there with its reason", async () => {
  app = mount(<Choice of={storage({ offers: [offerOf(home()), offerOf(cloud(), { why: "parts" })] })} />)
  await until(() => said().includes("Does not take large files"), "the reason")
  expect(radios()).toEqual([
    [true, false],
    [false, true],
    [false, false],
  ])
})

test("files that lie in a folder now begin in an empty bucket", async () => {
  app = mount(<Choice of={storage({ asks: [ask({ folder: true })] })} />)
  await until(() => radios().length === 3, "the question")
  const radio = document.querySelector("[role=radio]")
  if (radio) await click(radio)
  await until(() => said().includes("The bucket begins empty"), "what it means")
})

test("without a storage there is one quiet row, and an app that needs one says so", async () => {
  goTo("/server-apps")
  app = mount(<Choice of={storage({ offers: [] })} />)
  await until(() => said().includes("Go into the app's own folder."), "the row")
  expect(radios()).toEqual([])
  app.unmount()
  app = mount(<Choice of={storage({ offers: [], asks: [ask({ needed: true })] })} />)
  await until(() => said().includes("Notes needs a storage"), "the need")
  expect(said()).toContain("You have none yet.")
  const add = byText("button", "Add a storage")
  if (add) await click(add)
  expect(location.pathname).toBe("/storage/add")
})

test("an app without files for a storage asks nothing", async () => {
  app = mount(<Choice of={storage({ asks: [] })} />)
  await new Promise((done) => setTimeout(done, 10))
  expect(said()).toBe("")
})

const line = (more: Partial<ServerAppBucket> = {}): ServerAppBucket => ({
  ask: "Uploads",
  bucket: "karakeep-files",
  bytes: 38 * GB,
  kind: "own",
  measured: NOW - 60,
  slot: "files",
  storage: "sto_home",
  storageName: "Home storage",
  ...more,
})

test("the line of an app says where its files are and leads to them and to a move", async () => {
  net = storageServer(world())
  app = mount(<StorageLines buckets={[line()]} />)
  await until(() => said().includes("In Home storage, 38 GB. In your backup."), "the line")
  const look = document.querySelector("[aria-label='Look at karakeep-files']")
  if (look) await click(look)
  expect(location.pathname).toBe("/storage/bucket/karakeep-files")
  const go = document.querySelector("[aria-label='Move karakeep-files']")
  if (go) await click(go)
  expect(location.pathname).toBe("/storage/bucket/karakeep-files/move")
})

test("the line follows a move, and warns of files without a backup", async () => {
  net = storageServer(world({ buckets: [bucket({ move: move({ doneBytes: 19 * GB }) })] }))
  app = mount(
    <StorageLines
      buckets={[
        line(),
        line({
          slot: "b",
          ask: "Pictures",
          bucket: "pics",
          kind: "outside",
          storageName: "Cloud",
          warning: "no-backup",
        }),
      ]}
    />,
  )
  await until(() => said().includes("In Home storage, moving to Cloud"), "the move")
  expect(said()).toContain("Moving, 50%")
  expect(said()).toContain("At Cloud, 38 GB. No backup of these files.")
  expect(document.querySelector("[aria-label='Move karakeep-files']")).toBeNull()
})

test("an app without buckets has no line and asks nothing", async () => {
  let asked = 0
  net = storageServer(world(), { "GET /buckets": () => (asked++, []) })
  app = mount(<StorageLines buckets={undefined} />)
  await new Promise((done) => setTimeout(done, 20))
  expect([said(), asked]).toEqual(["", 0])
})

test("files at a provider stay unless the owner says to delete them", async () => {
  const buckets = [line(), line({ slot: "b", bucket: "pics", kind: "outside", storageName: "Cloud", bytes: GB })]
  expect(outsideOf(buckets).map((b) => b.bucket)).toEqual(["pics"])
  function Remove() {
    const [value, setValue] = useState(false)
    useEffect(() => {
      last = value
    }, [value])
    return <StorageRemoval buckets={buckets} value={value} onValue={setValue} />
  }
  app = mount(<Remove />)
  await until(() => said().includes("Its files at Cloud, 1.0 GB"), "the question")
  expect(said()).toContain("Its files in Home storage go with its data")
  expect(radios()).toEqual([
    [true, false],
    [false, false],
  ])
  const gone = document.querySelectorAll("[role=radio]")[1]
  if (gone) await click(gone)
  await until(() => last === true, "the choice")
})
