import { afterEach, expect, test } from "bun:test"
import {
  backupsKeyChange,
  backupsKeyCompare,
  backupsKeyGet,
  backupsKeyReveal,
  backupsOwnCreate,
  backupsOwnDelete,
  backupsOwnList,
  backupsOwnPin,
  backupsOwnRestore,
  backupsOwnRestoreCancel,
  backupsOwnStatus,
  backupsPlacesAdd,
  backupsPlacesCheck,
  backupsPlacesList,
  backupsPlacesRemove,
  backupsPlacesTest,
  backupsPlacesTry,
  backupsPlanGet,
  backupsPlanPut,
  backupsStartOver,
} from "../api/api.gen"
import spec from "../api/openapi.json"
import { ApiError } from "../api/request"
import { backupPlace, backupsServer, type BackupState } from "./backups"
import { serve } from "./server"

let stop: (() => void) | undefined
const start = (over?: Partial<BackupState>) => {
  const b = backupsServer(over)
  const { stop: end } = serve(b.routes)
  stop = end
  return b
}
afterEach(() => stop?.())

const code = (p: Promise<unknown>) =>
  p.then(
    () => "no error",
    (e: unknown) => (e instanceof ApiError ? ((e.body as { code?: string } | undefined)?.code ?? e.status) : "?"),
  )

test("every operation of Popcan's own backups has an answer", () => {
  const { routes } = backupsServer()
  const have = new Set(Object.keys(routes))
  const want = Object.entries(spec.paths as Record<string, Record<string, object>>)
    .filter(([path]) =>
      /^\/api\/v1\/backups-(own|plan|places|places-look|places-clouds|places-sign-in|places-suggested|move|key|start-over)(\/|$)/.test(
        path,
      ),
    )
    .flatMap(([path, methods]) =>
      Object.entries(methods).map(
        ([method, op]) =>
          [
            `${method.toUpperCase()} ${path.replace("/api/v1", "").replace(/\{[^}]+\}/g, "*")}`,
            (op as { operationId: string }).operationId,
          ] as const,
      ),
    )
    .filter(([, id]) => !/^backups-(key-(create|show|hide|check)|move-download)$/.test(id))
    .map(([route]) => route)
  expect([...have].toSorted()).toEqual(want.toSorted())
})

test("a backup runs until it is finished, and one thing at a time", async () => {
  const b = start()
  const made = await backupsOwnCreate()
  expect(made.status).toBe("running")
  expect((await backupsOwnStatus()).work).toEqual({ kind: "backup", backup: made.id })
  expect(await code(backupsPlacesTry({ id: "here" }))).toBe("busy")
  b.finish()
  const { items } = await backupsOwnList()
  expect(items.map((i) => i.status)).toEqual(["done", "done"])
  expect((await backupsOwnStatus()).work).toBeUndefined()
  await backupsOwnPin({ id: made.id }, { pinned: true })
  expect(await code(backupsOwnDelete({ id: made.id }))).toBe("pinned")
  await backupsOwnPin({ id: made.id }, { pinned: false })
  expect((await backupsOwnDelete({ id: made.id })).status).toBe("deleting")
  b.finish()
  expect((await backupsOwnList()).items.map((i) => i.id)).toEqual(["bk_1"])
})

test("a restore waits for the restart and can be dropped", async () => {
  const b = start()
  expect(await backupsOwnRestore({ id: "bk_1" }, {})).toEqual({ id: "bk_1", place: "here", step: "copy" })
  b.finish()
  expect((await backupsOwnStatus()).pendingRestore).toBe("bk_1")
  await backupsOwnRestoreCancel()
  expect((await backupsOwnStatus()).pendingRestore).toBeUndefined()
})

test("a place is tested before it is kept, and joins the plan", async () => {
  const b = start({ fails: { step: "reach", error: "sign-in" } })
  const nas = { kind: "sftp" as const, name: "NAS", host: "nas", user: "u", password: "secret" }
  expect(await backupsPlacesAdd(nas)).toEqual({ step: "reach", error: "sign-in" })
  expect((await backupsPlacesList()).items).toHaveLength(1)
  delete b.state.fails
  const { place } = await backupsPlacesAdd({ ...nas, name: "The NAS" })
  const id = place?.id ?? ""
  expect(JSON.stringify(await backupsPlacesList())).not.toContain("secret")
  expect((await backupsPlanGet()).places).toEqual(["here", id])
  expect((await backupsOwnStatus()).oneDisk).toBe(false)
  await backupsPlacesCheck({ id }, {})
  b.finish()
  expect((await backupsPlacesList()).items[1]).toMatchObject({ part: 1, parts: 4 })
  await backupsPlacesRemove({ id })
  expect((await backupsPlanGet()).places).toEqual(["here"])
})

test("a place that is away keeps both keys until it is back", async () => {
  const b = start({ places: [backupPlace(), backupPlace({ id: "nas", kind: "sftp", error: "away", since: 1 })] })
  const { key: old } = await backupsKeyReveal()
  await backupsKeyChange()
  b.finish()
  expect((await backupsKeyGet()).change?.places).toEqual([
    { place: "here", done: true },
    { place: "nas", done: false, error: "away" },
  ])
  expect(await backupsKeyCompare({ key: old })).toEqual({ result: "old" })
  const shown = await backupsKeyReveal()
  expect(shown.old).toEqual([old])
  expect((await backupsOwnStatus()).keySaved).toBe(false)
  expect(await backupsKeyCompare({ key: shown.key })).toEqual({ result: "current" })
  expect((await backupsOwnStatus()).keySaved).toBe(true)
  await backupsPlacesTest({ id: "nas" })
  expect((await backupsPlacesList()).items[1]?.error).toBeUndefined()
})

test("a preset brings its rules, and starting over leaves one new backup", async () => {
  const b = start()
  const full = await backupsPlanPut({ preset: "full", schedule: "0 6 * * *", places: ["here"] })
  expect(full.rules).toEqual(full.full)
  await backupsPlanPut({ preset: "off", schedule: "0 6 * * *", places: ["here"] })
  expect((await backupsOwnStatus()).next).toBeUndefined()
  await backupsStartOver({})
  b.finish()
  expect((await backupsOwnList()).items.map((i) => i.trigger)).toEqual(["manual"])
  expect((await backupsKeyGet()).change).toBeUndefined()
})
