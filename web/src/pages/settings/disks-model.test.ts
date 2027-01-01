import { expect, test } from "bun:test"
import type { Disk, DiskOrder } from "../../api/api.gen"
import { t } from "../../i18n"
import { blank, disk, diskServer, disksOf, example, FAMILY, full, mainDisk, restingDisk } from "../../testing/disks"
import {
  adviceOf,
  contentsName,
  diskSaid,
  diskSize,
  eraseInput,
  freeName,
  headOf,
  isOffer,
  mayErase,
  missed,
  orderFor,
  partsOf,
  shortHead,
  typeName,
} from "./disks-model"

const NOW = 1_798_790_400_000

const order = (over: Partial<DiskOrder> = {}): DiskOrder => ({
  number: 1,
  machine: "",
  do: "guest",
  at: NOW / 1000,
  ...over,
})

test("sizes are those on the box, as the server wants them typed", () => {
  for (const [n, text] of [
    [4_000_787_030_016, "4 TB"],
    [1_920_383_410_176, "1.92 TB"],
    [500_107_862_016, "500 GB"],
    [999_800_000_000, "1 TB"],
    [8_589_934_592, "9 GB"],
    [41_000_000, "41 MB"],
    [0, "0 GB"],
  ] as const)
    expect([n, diskSize(n)]).toEqual([n, text])
})

const STATES: [Partial<Disk>, string, "error" | "warn" | "off" | "ok"][] = [
  [{ state: "away", comes: false }, "away", "error"],
  [{ state: "away", comes: true }, "resting", "off"],
  [{ state: "broken" }, "broken", "error"],
  [{ state: "read-only" }, "readOnly", "error"],
  [{ state: "held" }, "held", "error"],
  [{ state: "double" }, "double", "error"],
  [{ state: "older" }, "older", "error"],
  [{ state: "unknown" }, "unknown", "warn"],
  [{ state: "closed" }, "closed", "ok"],
  [{ state: "closed", drives: [] }, "out", "off"],
  [{ state: "closed", drives: [], comes: true }, "resting", "off"],
  [{ health: "soon" }, "soon", "error"],
  [{ health: "cable" }, "cable", "warn"],
  [{ low: "full" }, "full", "error"],
  [{ low: "stops" }, "stops", "error"],
  [{ low: "almost" }, "almost", "warn"],
  [{}, "fine", "ok"],
]

test("every state of a disk has its own sentence", () => {
  for (const [over, key, status] of STATES) {
    const said = diskSaid(disk(over), "Big")
    expect([key, said.title, said.status]).toEqual([
      key,
      t(`disks.said.${key}.title` as "disks.said.away.title", { name: "Big" }),
      status,
    ])
  }
})

test("only what is known to be well is called that", () => {
  for (const [over, key] of STATES)
    if (!["fine", "closed", "out", "resting"].includes(key)) {
      const head = headOf(disksOf(diskServer({ disks: [mainDisk(), disk(over)] })), NOW)
      expect([key, head?.status === "ok", head?.title === t("disks.fine.title")]).toEqual([key, false, false])
    }
  for (const state of ["away", "unknown"] as const) {
    const all = disksOf(diskServer(), diskServer({ machine: "m", name: "Attic", main: false, state }))
    expect(headOf(all, NOW)?.title).toContain("Attic")
    expect(shortHead(all, NOW)?.status).not.toBe("ok")
  }
})

test("a silent disk is not called well, but worries nobody", () => {
  expect(diskSaid(disk({ health: "silent" }), "Big")).toMatchObject({ weight: 0, text: t("disks.said.fine.silent") })
})

test("the worst is said first, then a new disk, then that all is well", () => {
  const bad = [disk({ low: "almost" }), disk({ id: "x", name: "Old", state: "broken" })]
  const both = diskServer({ disks: [mainDisk(), ...bad], new: [blank()] })
  expect(headOf(disksOf(both), NOW)?.title).toBe(t("disks.said.broken.title", { name: "Old" }))
  expect(headOf(disksOf(diskServer({ new: [blank()] })), NOW)?.do).toBe("disks.new.see")
  const used = blank({ contents: "other", erase: { refused: "used" } })
  expect(headOf(disksOf(diskServer({ new: [used] })), NOW)?.title).toBe(t("disks.fine.title"))
  const resting = diskServer({ disks: [mainDisk(), restingDisk()] })
  expect(headOf(disksOf(resting), NOW)?.text).toBe(t("disks.fine.resting", { names: "Copies" }))
  const out = diskServer({ disks: [mainDisk(), disk({ state: "closed", drives: [full({ print: undefined })] })] })
  expect(headOf(disksOf(out), NOW)?.text).toBe(t("disks.fine.resting", { names: "Big" }))
})

test("one disk is told calmly, by the kind of server", () => {
  for (const [kind, text, to] of [
    ["pc", "pc", undefined],
    ["server", "server", undefined],
    ["unknown", "pc", undefined],
    ["mac", "mac", "/backups"],
  ] as const) {
    const head = headOf(disksOf(diskServer({ kind, disks: [mainDisk()] })), NOW)
    expect([kind, head?.status, head?.text, head?.to]).toEqual([kind, "ok", t(`disks.one.${text}`), to])
  }
})

test("a disk is erased only after a look at it, or when nobody can look", () => {
  const s = diskServer()
  const d = full()
  const guest = example().servers[0]!.guest!
  expect(mayErase(d, s, undefined)).toBe(false)
  expect(mayErase(d, { guest }, undefined)).toBe(true)
  expect(mayErase(d, { guest: { ...guest, print: "a".repeat(64) } }, undefined)).toBe(false)
  for (const code of ["unreadable", "broken", "failed"] as const) expect(mayErase(d, s, order({ code }))).toBe(true)
  for (const code of [undefined, "ok", "changed", "double", "used", "lost", "busy"] as const)
    expect([code, mayErase(d, s, order({ code }))]).toEqual([code, false])
  expect(mayErase(d, s, order({ do: "look", code: "failed" }))).toBe(false)
  for (const contents of ["empty", "unknown", "locked", "member", "unfinished"] as const)
    expect([contents, mayErase(full({ contents }), s, undefined)]).toEqual([contents, true])
  for (const contents of ["popcan", "system", "other"] as const)
    expect([contents, mayErase(full({ contents }), s, undefined)]).toEqual([contents, false])
  for (const refused of ["used", "double", "listed"] as const)
    expect(mayErase(full({ contents: "empty", erase: { refused } }), { guest }, undefined)).toBe(false)
  expect(mayErase(full({ contents: "empty", print: undefined }), s, undefined)).toBe(false)
})

test("an order belongs to the drive it names or to the page that gave it", () => {
  const o = order({ number: 7, drive: full() })
  expect(orderFor({ order: o }, FAMILY)).toBe(o)
  expect(orderFor({ order: o }, "a".repeat(64))).toBeUndefined()
  expect(orderFor({ order: order({ number: 7 }) }, FAMILY, 7)?.number).toBe(7)
  expect(orderFor({ order: order({ number: 8 }) }, FAMILY, 7)).toBeUndefined()
})

test("nothing but an empty disk is ordered as empty, and what was typed goes along", () => {
  const print = FAMILY
  expect(eraseInput({ machine: "" }, { ...full(), print }, "backups", " Copies ", " 5678 ")).toEqual({
    print,
    expect: "files",
    name: "Copies",
    usedFor: "backups",
    typed: "5678",
  })
  expect(eraseInput({ machine: "m" }, { ...blank(), print }, "none", "New", "")).toEqual({
    machine: "m",
    print,
    expect: "empty",
    name: "New",
  })
  for (const contents of ["unknown", "locked", "member", "unfinished", "popcan"] as const)
    expect(eraseInput({ machine: "" }, { ...full({ contents }), print }, "none", "x", "").expect).toBe("files")
})

test("a new disk is suggested for what the server says, and in place of another for the same", () => {
  const disks = [mainDisk(), restingDisk({ id: "old" })]
  const instead = adviceOf(blank({ advice: { do: "replace", disk: "old" } }), disks)
  expect([instead.use, instead.instead?.name, instead.given]).toEqual(["backups", "Copies", true])
  expect(adviceOf(blank({ advice: { do: "large" } }), disks)).toEqual({ use: "large", given: true })
  expect(adviceOf(blank({ advice: undefined }), disks).given).toBe(false)
  expect(adviceOf(blank({ advice: { do: "replace", disk: "gone" } }), disks).instead).toBeUndefined()
})

test("the proposed name is free", () => {
  const name = t("disks.form.name.backups")
  expect(freeName("backups", [])).toBe(name)
  expect(freeName("backups", [{ name: name.toUpperCase() }, { name: `${name} 2` }])).toBe(`${name} 3`)
})

test("parts nobody would know are only counted", () => {
  const { known, rest } = partsOf(full())
  expect(known).toEqual([
    t("disks.contents.part", {
      what: t("disks.contents.named", { what: typeName("ntfs"), label: "FAMILY" }),
      size: "4 TB",
    }),
  ])
  expect(rest).toBe(1)
})

test("a drive the server uses is no offer", () => {
  for (const contents of ["system", "other"] as const) {
    expect(contentsName(full({ contents }))).toBe(t("disks.contents.used"))
    expect(isOffer(full({ contents }))).toBe(false)
  }
  expect(isOffer(full({ print: undefined }))).toBe(false)
})

test("an order that did not work is told for a day", () => {
  const o = order({ do: "close", code: "busy", endedAt: NOW / 1000 })
  expect(missed(o, NOW)).toEqual({ title: t("disks.failed.close"), text: t("disks.why.busy") })
  expect(missed(o, NOW + 2 * 86_400_000)).toBeUndefined()
  expect(missed({ ...o, code: "ok" }, NOW)).toBeUndefined()
  expect(missed({ ...o, code: undefined }, NOW)).toBeUndefined()
})
