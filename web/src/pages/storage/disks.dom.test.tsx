import { afterEach, expect, test } from "bun:test"
import type { StorageCard } from "../../api/api.gen"
import { until } from "../../testing/dom"
import { severalDisks } from "../../testing/rooms"
import { bucket, home, move, Refused, tryOf, world } from "../../testing/storage"
import {
  at,
  closeStorage,
  dialog,
  offered,
  openStorage,
  pick,
  press,
  row,
  said,
  shows,
} from "../../testing/storage-page"

afterEach(closeStorage)

const { storages, disks = [] } = severalDisks().storages
const [old, fresh, films] = storages as [StorageCard, StorageCard, StorageCard]
const BIG = disks[1]!.disk
const { follows, ...plain } = fresh
const alone = () => ({ ...old })
const radios = () =>
  [...document.querySelectorAll("[role=radio]")].map((r) => [
    (r.textContent ?? "").replace(/(free|connected|new).*/, "$1"),
    r.getAttribute("aria-checked") === "true",
    r.hasAttribute("disabled"),
  ])

test("with one disk a storage is made without a question about it", async () => {
  const net = await openStorage("/storage/add/own", world({ storages: [] }))
  await shows("Free on this server")
  expect(said()).not.toContain("Which disk")
  await press("Make it")
  await shows("Making Home storage")
  expect(net.sent.find((s) => s.path === "/storages" && s.method === "POST")?.body).toEqual({
    try: "",
    name: "Home storage",
    usual: true,
  })
})

test("with several disks a storage goes to the suggested one or the one the owner takes", async () => {
  const net = await openStorage("/storage/add/own", world({ storages: [], page: { disks } }))
  await shows("Which disk should it use?")
  expect(said()).not.toContain("Free on this server")
  expect(radios()).toEqual([
    ["Main disk61 GB of 250 GB free", false, false],
    ["Big3.1 TB of 4 TB free", true, false],
    ["FilmsNot connected", false, true],
    ["Old40 GB of 1 TB free", false, false],
    ["FullToo full for anything new", false, true],
  ])
  await press("Make it")
  await shows("Making Home storage")
  expect(net.sent.find((s) => s.path === "/storages" && s.method === "POST")?.body).toMatchObject({ disk: BIG })
})

test("a storage that could not be made is tried again on its disk", async () => {
  const failed = {
    ...plain,
    name: "Photos",
    state: "making" as const,
    making: tryOf({ status: "failed", code: "disk-away", step: "start", steps: ["pull", "start", "write"] }),
  }
  const net = await openStorage("/storage/at/sto_new", world({ storages: [failed], page: { disks } }), {
    answers: { "POST /storages": () => home({ id: "sto_2" }) },
  })
  await shows("Its disk cannot be used right now. See that it is connected, then try again.")
  await press("Try again")
  await until(() => at() === "/storage/at/sto_2", "the new one")
  expect(net.sent.find((s) => s.path === "/storages" && s.method === "POST")?.body).toMatchObject({ disk: BIG })
})

test("the list says on which disk each storage is and how far a move is", async () => {
  await openStorage("/storage", world({ storages: [alone(), { ...fresh }], page: { disks } }))
  await shows("Home storage is moving to another disk. Done so far: 1 of 3 buckets.")
  expect(said()).toContain("On this server, main disk")
  expect(said()).toContain("On this server, disk “Big”")
  expect(said()).toContain("Moving to another disk, 1 of 3 buckets done")
  expect(said()).toContain("Files are moving here, 1 of 3 buckets done")
})

test("a storage whose disk is not connected says so first and leads to the disk", async () => {
  await openStorage("/storage", world({ storages: [alone(), { ...films }], page: { disks } }))
  await shows("The disk of Films storage cannot be used right now")
  expect(said()).toContain("Karakeep cannot reach its files until the disk works again. Nothing was erased.")
  expect(said()).not.toContain("0 B free")
  await closeStorage()
  await openStorage("/storage/at/sto_films", world({ storages: [{ ...films }], page: { disks } }))
  await shows("They get an error until the disk works again.")
  expect(offered("Try now")).toBe(false)
  expect(said()).not.toContain("Move to another disk")
  await press("Show the disk")
  expect(at()).toBe(`/settings/system/disk/${films.disk}`)
})

test("with one disk a storage has no row for a move", async () => {
  await openStorage("/storage/at/sto_home", world())
  await shows("On this server.")
  expect(said()).not.toContain("another disk")
  expect(said()).not.toContain("main disk")
})

test("a storage moves to a disk with enough room, and its page follows it", async () => {
  let gone = false
  const net = await openStorage("/storage/at/sto_home", world({ storages: [alone()], page: { disks } }), {
    answers: {
      "POST /storages/*/move": () => {
        gone = true
        return { ...fresh }
      },
      "GET /storages": () => ({
        freeHere: 1,
        old: [],
        providers: [],
        disks,
        storages: gone ? [alone(), { ...fresh }] : [alone()],
      }),
    },
  })
  await shows("On the main disk of this server.")
  await row("Move to another disk")
  await until(dialog, "the question")
  await shows("It is on the main disk now.")
  expect(radios().map(([name]) => name)).toEqual([
    "Big3.1 TB of 4 TB free",
    "FilmsNot connected",
    "Old40 GB of 1 TB free",
    "FullToo full for anything new",
  ])
  await press("Move it")
  await until(() => at() === "/storage/at/sto_new", "the new storage")
  expect(net.sent.find((s) => s.path.endsWith("/move"))).toMatchObject({
    path: "/storages/sto_home/move",
    body: { disk: BIG },
  })
  await shows("The files are moving here from another disk")
})

test("a disk with too little room for the files cannot be chosen", async () => {
  const big = { ...alone(), used: 50e9 }
  await openStorage("/storage/at/sto_home", world({ storages: [big], page: { disks } }))
  await shows("On the main disk of this server.")
  await row("Move to another disk")
  await shows("Too little room. 50 GB is needed.")
  await pick("Old")
  expect(radios()[2]?.slice(1)).toEqual([false, true])
})

test("the suggested disk is passed over when the files do not fit on it", async () => {
  const tight = disks.map((d) => (d.disk === BIG ? { ...d, free: 40e9 } : d.name === "Old" ? { ...d, free: 90e9 } : d))
  const net = await openStorage(
    "/storage/at/sto_home",
    world({ storages: [{ ...alone(), used: 50e9 }], page: { disks: tight } }),
  )
  await shows("On the main disk of this server.")
  await row("Move to another disk")
  await until(dialog, "the question")
  await press("Move it")
  await until(() => net.sent.some((s) => s.path.endsWith("/move")), "the move")
  expect(net.sent.find((s) => s.path.endsWith("/move"))?.body).toEqual({
    disk: tight.find((d) => d.name === "Old")!.disk,
  })
})

test("a refused move keeps the question and says why", async () => {
  await openStorage("/storage/at/sto_home", world({ storages: [alone()], page: { disks } }), {
    answers: { "POST /storages/*/move": () => new Refused("disk-away") },
  })
  await shows("On the main disk of this server.")
  await row("Move to another disk")
  await press("Move it")
  await until(() => offered("Move it"), "the button again")
  expect(at()).toBe("/storage/at/sto_home")
})

test("while it moves, the old storage only leads to the new one", async () => {
  await openStorage("/storage/at/sto_home", world({ storages: [alone(), { ...fresh }], page: { disks } }))
  await shows("This storage is moving to another disk")
  for (const gone of ["Remove this storage", "Move to another disk", "Use it for new apps"])
    expect([gone, said().includes(gone)]).toEqual([gone, false])
  await press("Show the new storage")
  expect(at()).toBe("/storage/at/sto_new")
})

test("a move that stands still says why and leads to it", async () => {
  const stuck = bucket({ move: move({ code: "room", side: "to" }) })
  await openStorage(
    "/storage/at/sto_new",
    world({ storages: [alone(), { ...fresh }], buckets: [stuck], page: { disks } }),
  )
  await shows("The move has stopped for now")
  expect(said()).toContain("Too little room is left in")
  await press("Show the move")
  expect(at()).toBe("/storage/bucket/karakeep-files/move")
})

test("after the last bucket the old storage says when it is deleted", async () => {
  const over = { ...fresh, follows: { ...follows!, done: 3, until: 1_799_400_000 } }
  await openStorage("/storage/at/sto_home", world({ storages: [alone(), over], page: { disks } }))
  await shows("This storage has moved to another disk")
  expect(said()).toMatch(/its old files are deleted on \S/)
})

test("a storage that takes over is begun again as a move", async () => {
  const failed = {
    ...fresh,
    state: "making" as const,
    making: tryOf({ status: "failed", code: "no-start", step: "start", steps: ["pull", "start", "write"] }),
  }
  const net = await openStorage("/storage/at/sto_new", world({ storages: [alone(), failed], page: { disks } }), {
    answers: { "POST /storages/*/move": () => ({ ...fresh, id: "sto_2" }) },
  })
  await shows("could not be made")
  await press("Try again")
  await until(() => at() === "/storage/at/sto_2", "the new one")
  expect(net.sent.some((s) => s.path === "/storages" && s.method === "POST")).toBe(false)
})
