import { afterEach, beforeEach, expect, test } from "bun:test"
import { click, type, until } from "../../testing/dom"
import { bucket, NOW, Refused, world, type World } from "../../testing/storage"
import { at, closeStorage, dialog, offered, openStorage, press, said, shows } from "../../testing/storage-page"

const { dropUpload, timing, uploads } = await import("./uploads")
const MIB = 1 << 20
const HERE = "/storage/bucket/karakeep-files"
const CONTENT = "/buckets/karakeep-files/files/content"
const { wait } = timing

beforeEach(() => {
  timing.wait = 5
})
afterEach(async () => {
  timing.wait = wait
  await closeStorage()
  for (const u of uploads.get().all) dropUpload(u.id)
})

const files = (): World["files"] => ({
  "photos/a.jpg": { size: 4_000, changed: NOW - 60 },
  "photos/2026/b.jpg": { size: 4_000, changed: NOW - 60 },
  "page.html": { size: 90, changed: NOW - 60, text: "<h1 id=bad>Hello</h1><script>window.bad = true</script>" },
  "notes.txt": { size: 5, changed: NOW - 60, text: "<b>hi" },
  "drawing.svg": { size: 50, changed: NOW - 60, text: "<svg onload=bad()/>" },
})
const one = (name: string) => ({ name, size: 1, changed: NOW })
const file = (name: string) =>
  until(
    () =>
      [...document.querySelectorAll<HTMLElement>("[data-slot=file-list-name]")].find((e) =>
        e.textContent?.includes(name),
      ),
    name,
  )
const open = async (name: string) => {
  await click(await file(name))
}
function give(...given: File[]) {
  const input = document.querySelector<HTMLInputElement>("input[type=file]")
  if (!input) throw new Error("no way to upload")
  Object.defineProperty(input, "files", { value: given, configurable: true })
  input.dispatchEvent(new Event("change", { bubbles: true }))
}

for (const narrow of [false, true])
  test(`files and folders open, ${narrow ? "narrow" : "wide"}`, async () => {
    await openStorage(HERE, world({ files: files() }), { narrow })
    await open("photos")
    await file("a.jpg")
    expect(at()).toBe(`${HERE}/files?folder=photos%2F`)
    expect(said()).not.toContain("notes.txt")
  })

for (const name of ["page.html", "drawing.svg", "notes.txt"])
  test(`${name} is never drawn as a page`, async () => {
    await openStorage(HERE, world({ files: files() }))
    await open(name)
    const box = await until(dialog, "the file")
    await until(
      () => box.querySelector("pre") ?? (said().includes("No preview of this file.") || undefined),
      "what it is",
    )
    expect(box.querySelector("iframe, object, embed, #bad, script, svg[onload], b, img")).toBeNull()
    expect("bad" in window).toBe(false)
  })

test("a picture is shown small", async () => {
  await openStorage(`${HERE}/files?folder=photos%2F`, world({ files: files() }))
  await open("a.jpg")
  const box = await until(dialog, "the file")
  const src = box.querySelector("img")?.getAttribute("src")
  expect(src).toBe("/api/v1/buckets/karakeep-files/files/content?name=photos%2Fa.jpg&small=true")
})

test("looking for a name looks at its beginning", async () => {
  await openStorage(HERE, world({ files: files() }))
  await file("notes.txt")
  await type("input[aria-label='Search by the beginning of a name']", "zz")
  await shows("No name begins with “zz”")
})

test("a file is deleted after a question that counts", async () => {
  const net = await openStorage(HERE, world({ files: files() }))
  await open("notes.txt")
  await press("Delete")
  await shows("Delete 1 file?")
  await shows("These are 1 file, 5 B.")
  expect(said()).toContain("Karakeep still knows these files")
  await press("Delete")
  await until(() => net.to("POST /buckets/karakeep-files/files/delete").length === 1, "the delete")
  expect(net.to("POST /buckets/karakeep-files/files/delete")).toEqual([{ files: ["notes.txt"] }])
  await until(() => !said().includes("notes.txt"), "the list without it")
})

test("more names than one request takes go in several", async () => {
  const w = world()
  for (let i = 0; i < 620; i++) w.files[`${i}/a`] = { size: 10, changed: NOW }
  const net = await openStorage(HERE, w)
  await file("619")
  await click(await until(() => document.querySelector("[aria-label='Select all']"), "all of them"))
  await press("Delete")
  await shows("These are 620 files")
  await press("Delete")
  await until(() => Object.keys(w.files).length === 0, "all are gone")
  const sent = net.to("POST /buckets/karakeep-files/files/delete") as { folders: string[] }[]
  expect(sent.map((s) => s.folders.length)).toEqual([500, 120])
})

test("files that were not deleted are said", async () => {
  await openStorage(HERE, world({ files: files() }), {
    answers: { "POST /buckets/*/files/delete": () => ({ files: 0, failed: [{ name: "notes.txt", code: "storage" }] }) },
  })
  await open("notes.txt")
  await press("Delete")
  await shows("These are 1 file")
  await press("Delete")
  await shows("1 file was not deleted")
})

test("more files come when they are asked for", async () => {
  await openStorage(HERE, world(), {
    answers: {
      "GET /buckets/*/files": ({ query }) =>
        query.get("next")
          ? { folders: [], files: [one("second.bin")] }
          : { folders: [], files: [one("first.bin")], next: "n1" },
    },
  })
  await file("first.bin")
  await press("Show more")
  await file("second.bin")
  await file("first.bin")
  expect(offered("Show more")).toBe(false)
})

test("an upload of a small file, and one whose name is there", async () => {
  const w = world({ files: files() })
  const net = await openStorage(HERE, w)
  await file("notes.txt")
  give(new File(["abc"], "new.txt", { type: "text/plain" }), new File(["abcd"], "notes.txt", { type: "text/plain" }))
  await file("new.txt")
  await shows("notes.txt is already there")
  expect(w.files["notes.txt"]?.size).toBe(5)
  await press("Replace it")
  await until(() => w.files["notes.txt"]?.size === 4, "the new one")
  const sent = net.sent.filter((s) => s.path === CONTENT)
  expect(sent.map((s) => [s.query.get("name"), s.query.get("over")])).toEqual([
    ["new.txt", null],
    ["notes.txt", null],
    ["notes.txt", "true"],
  ])
})

test("a large upload goes on after a cut where it was", async () => {
  const w = world({ part: 6 * MIB })
  const net = await openStorage(HERE, w)
  await shows("Nothing here yet")
  timing.wait = 150
  net.line.cut = 1
  give(new File([new Uint8Array(17 * MIB)], "film.mkv"))
  await until(() => uploads.get().all[0]?.state === "cut", "the cut")
  await file("film.mkv")
  expect(w.files["film.mkv"]?.size).toBe(17 * MIB)
  const parts = net.sent.filter((s) => s.method === "PATCH")
  expect(parts.map((s) => [Number(s.query.get("at")) / MIB, s.size / MIB])).toEqual([
    [0, 6],
    [6, 6],
    [12, 5],
  ])
  expect(uploads.get().all).toEqual([])
})

test("a cut in the middle keeps what arrived", async () => {
  const w = world({ part: 6 * MIB })
  let broken = false
  const net = await openStorage(HERE, w, {
    answers: {
      "PATCH /buckets/*/uploads/*": ({ path, query, size }) => {
        const u = w.uploads[path.split("/")[4] ?? ""]
        if (!u) return new Refused("not-found", 404)
        if (Number(query.get("at")) !== u.done) return new Refused("changed")
        u.done += size
        if (u.done > 6 * MIB && !broken) {
          broken = true
          throw new TypeError("cut after it arrived")
        }
        return { ...u }
      },
    },
  })
  await shows("Nothing here yet")
  give(new File([new Uint8Array(17 * MIB)], "film.mkv"))
  await file("film.mkv")
  expect(net.sent.filter((s) => s.method === "PATCH").map((s) => Number(s.query.get("at")) / MIB)).toEqual([0, 6, 12])
  expect(net.to("POST /buckets/karakeep-files/uploads")).toHaveLength(1)
})

const finishes = (w: World, theirs: boolean) => {
  let asked = 0
  return () => {
    const id = Object.keys(w.uploads)[0] ?? ""
    const u = w.uploads[id]
    if (!u) return new Refused("not-found", 404)
    if (!w.files[u.name]) w.files[u.name] = { size: u.size, changed: NOW }
    return asked++ === 0 && !theirs ? new Refused("unclear", 503) : new Refused("exists")
  }
}

test("a large upload whose finish was not answered is there", async () => {
  const w = world({ part: 16 * MIB })
  const net = await openStorage(HERE, w, { answers: { "POST /buckets/*/uploads/*/finish": finishes(w, false) } })
  await shows("Nothing here yet")
  give(new File([new Uint8Array(17 * MIB)], "film.mkv"))
  await file("film.mkv")
  expect(uploads.get().all).toEqual([])
  expect(net.to("POST /buckets/karakeep-files/uploads")).toHaveLength(1)
})

test("a file of somebody else that came during a large upload is asked about", async () => {
  const w = world({ part: 16 * MIB })
  await openStorage(HERE, w, { answers: { "POST /buckets/*/uploads/*/finish": finishes(w, true) } })
  await shows("Nothing here yet")
  give(new File([new Uint8Array(17 * MIB)], "film.mkv"))
  await shows("film.mkv is already there")
})

test("a full storage ends an upload with a reason, and an upload can be dropped", async () => {
  const w = world({ part: 6 * MIB })
  const net = await openStorage(HERE, w, {
    answers: { [`PUT ${CONTENT}`]: () => new Refused("full", 507) },
  })
  await shows("Nothing here yet")
  give(new File(["abc"], "a.txt"))
  await shows("There is no room for it.")
  timing.wait = 60_000
  net.line.cut = 99
  give(new File([new Uint8Array(17 * MIB)], "film.mkv"))
  await until(() => uploads.get().all.some((u) => u.state === "cut"), "the cut")
  await press("Cancel")
  await until(() => uploads.get().all.every((u) => u.state === "failed"), "it is dropped")
  await until(() => net.sent.some((s) => s.method === "DELETE"), "the parts are deleted")
  expect(Object.keys(w.files)).toEqual([])
})

test("nothing is uploaded where nothing can be saved", async () => {
  await openStorage(HERE, world({ buckets: [bucket({ state: "no-writes" })], files: files() }))
  await file("notes.txt")
  expect(offered("Upload")).toBe(false)
})
