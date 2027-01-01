import { afterEach, expect, test } from "bun:test"
import type { DiskList, DiskOrder } from "../../api/api.gen"
import { t } from "../../i18n"
import { click, until } from "../../testing/dom"
import { useFailure } from "../../lib/act"
import {
  BIG,
  blank,
  COPIES,
  disk,
  diskServer,
  disksOf,
  EMPTY,
  example,
  FAMILY,
  full,
  mainDisk,
  restingDisk,
} from "../../testing/disks"
import { control, field, openPage, Refusal, says, there, type } from "../../testing/settings-page"
import type { BodyProps } from "./body"
import { Disks } from "./disks"
import { diskPath, drivePath, placePath } from "./disks-model"
import { NewDrive } from "./disks-new"
import { OneDisk } from "./disks-one"

const API = "/api/v1/disks"

let page: ReturnType<typeof openPage> | undefined
afterEach(() => {
  page?.close()
  page = undefined
})

const told = (Page: typeof Disks) => (props: BodyProps) => {
  const failure = useFailure()
  return (
    <>
      <Page {...props} />
      <p>{failure?.text}</p>
      {failure?.again && (
        <button type="button" onClick={failure.again}>
          signed in again
        </button>
      )}
    </>
  )
}
const List = told(Disks)
const One = told(OneDisk)
const New = told(NewDrive)

const now = () => page!.now / 1000
const has = (text: string) => document.body.textContent?.includes(text) ?? false
const dialog = () => until(() => document.querySelector<HTMLElement>("[role=dialog], [role=alertdialog]"), "the dialog")
const inDialog = async (name: string) => {
  const root = await dialog()
  return until(() => control(name, root), name)
}
const off = (e: HTMLElement) => e.hasAttribute("disabled") || e.getAttribute("aria-disabled") === "true"

/** A server whose list the test can change while the page is open. */
function open(
  Page: typeof List,
  start: DiskList,
  more: Record<string, unknown> = {},
  opts: Parameters<typeof openPage>[2] = {},
) {
  const state = { all: start }
  page = openPage(Page, { [`GET ${API}`]: () => state.all, [`GET ${API}/orders`]: [], ...more }, opts)
  return state
}

const order = (over: Partial<DiskOrder>): DiskOrder => ({ number: 5, machine: "", do: "look", at: now(), ...over })

for (const narrow of [false, true])
  test(`the list begins with the worst and has every disk (${narrow ? "phone" : "desk"})`, async () => {
    open(List, example(), {}, { narrow })
    await says(t("disks.said.soon.title", { name: "Big" }))
    for (const path of [diskPath("main:"), diskPath(BIG), diskPath(COPIES), `/settings/system/drive/${FAMILY}`])
      expect([path, document.querySelector(`a[href="${path}"]`) !== null]).toEqual([path, true])
    await says(t("disks.state.resting"))
    await says(t("disks.server.unknownText"))
    await click(await there(t("disks.list.show")))
    expect(location.pathname).toBe(diskPath(BIG))
  })

test("all well is said with the reason to keep backups", async () => {
  open(List, disksOf(diskServer()))
  await says(t("disks.fine.text"))
  await click(await there(t("disks.know.title")))
  await says(t("disks.know.houseText"))
})

for (const kind of ["mac", "server"] as const)
  test(`one disk gets a calm page: ${kind}`, async () => {
    open(List, disksOf(diskServer({ kind, disks: [mainDisk()] })))
    await says(t(`disks.one.${kind}`))
    expect(has(t("disks.know.title"))).toBe(false)
    expect(control(t("disks.backups")) !== undefined).toBe(kind === "mac")
  })

test("one disk that fails is said first, and the calm word stays below", async () => {
  open(List, disksOf(diskServer({ disks: [mainDisk({ health: "soon" })] })))
  await says(t("disks.said.soon.main"))
  await says(t("disks.one.pc"))
})

test("a server that is away shows its old disks and no button", async () => {
  const away = diskServer({ machine: "m", name: "Attic", main: false, state: "away" })
  open(List, disksOf(diskServer(), away))
  await says(t("disks.server.away", { name: "Attic" }))
  expect(
    [...document.querySelectorAll("button")].filter((b) => b.textContent === t("disks.looked.again")),
  ).toHaveLength(1)
})

test("a look reaches the server, and a server without the part for disks is told in words", async () => {
  const refused = new Refusal(409, { code: "unavailable", detail: "raw" })
  open(List, disksOf(diskServer()), { [`POST ${API}/look`]: refused })
  await click(await there(t("disks.looked.again")))
  await says(t("disks.error.unavailable"))
  expect(page!.asked).toEqual([{ method: "POST", path: `${API}/look`, body: {} }])
})

test("the page of a disk says why it should be replaced and which files are damaged", async () => {
  open(One, example(), {}, { item: BIG })
  await says(t("disks.said.soon.title", { name: "Big" }))
  await says(t("disks.reason.damage", { count: 1 }))
  await says("summer party.jpg")
  await says(t("disks.work.percent", { percent: 42 }))
  await says(t("disks.backup.none"))
  expect(control(t("disks.check.do"))).toBeUndefined()
})

test("the main disk has no orders at all", async () => {
  open(One, disksOf(diskServer()), {}, { item: "main:" })
  await says(t("disks.said.fine.title", { name: t("disks.main.name") }))
  for (const key of ["disks.check.do", "disks.out.label", "disks.forget.do", "common.action.rename"] as const)
    expect([key, control(t(key))]).toEqual([key, undefined])
})

test("a disk is named, given a use and a habit without losing the rest", async () => {
  open(One, disksOf(diskServer()), {}, { item: BIG })
  await click(await there(t("disks.comes.label")))
  await until(() => page!.asked.length === 1, "the habit")
  await click(await there(t("common.action.rename")))
  await type(await field(t("disks.name.label")), " Attic disk ")
  await click(await inDialog(t("common.action.save")))
  await until(() => page!.asked.length === 2, "the name")
  expect(page!.asked).toEqual([
    { method: "PUT", path: `${API}/${BIG}`, body: { name: "Big", usedFor: "large", comes: true } },
    { method: "PUT", path: `${API}/${BIG}`, body: { name: "Attic disk", usedFor: "large", comes: false } },
  ])
})

test("taking a disk out names what stops and says only at the end that it can be unplugged", async () => {
  const state = open(
    One,
    disksOf(diskServer()),
    {
      [`POST ${API}/${BIG}/close`]: () => {
        const going = order({ do: "close", disk: BIG })
        state.all = disksOf(diskServer({ order: going }))
        return going
      },
    },
    { item: BIG },
  )
  await click(await there(t("disks.out.label")))
  await says(t("disks.out.used", { names: "Photos" }))
  expect(page!.asked).toEqual([])
  await click(await inDialog(t("disks.out.anyway")))
  await says(t("disks.doing.close.text"))
  expect(page!.asked[0]?.body).toEqual({ anyway: true })
  expect(has(t("disks.said.closed.title", { name: "Big" }))).toBe(false)
  state.all = disksOf(
    diskServer({
      disks: [mainDisk(), disk({ state: "closed" })],
      order: order({ do: "close", disk: BIG, code: "ok" }),
    }),
  )
  await says(t("disks.said.closed.title", { name: "Big" }))
})

test("a disk that was taken out and unplugged is not said to be ready for unplugging", async () => {
  open(
    One,
    disksOf(diskServer({ disks: [mainDisk(), disk({ state: "closed", drives: [full({ print: undefined })] })] })),
    {},
    { item: BIG },
  )
  await says(t("disks.said.out.title", { name: "Big" }))
  expect(has(t("disks.said.closed.title", { name: "Big" }))).toBe(false)
  expect(has(t("disks.again.do"))).toBe(false)
})

test("a disk that is still in use must not be unplugged", async () => {
  const at = new Date(2026, 11, 5, 15, 0).getTime() / 1000
  const last: DiskOrder = { number: 5, machine: "", do: "close", disk: BIG, at, code: "busy", endedAt: at }
  open(One, disksOf(diskServer({ order: last })), {}, { item: BIG })
  await says(t("disks.failed.close"))
  await says(t("disks.why.busy"))
})

test("an empty disk is taken out without a warning, an unclear one not at all", async () => {
  open(One, disksOf(diskServer({ disks: [mainDisk(), disk({ things: [] })] })), {}, { item: BIG })
  await click(await there(t("disks.out.label")))
  await click(await inDialog(t("disks.out.do")))
  await until(() => page!.asked.length === 1, "the order")
  expect(page!.asked[0]).toEqual({ method: "POST", path: `${API}/${BIG}/close`, body: {} })
  page!.close()
  open(One, disksOf(diskServer({ disks: [mainDisk(), disk({ things: [], unclear: true })] })), {}, { item: BIG })
  await click(await there(t("disks.out.label")))
  await says(t("disks.error.unclear"))
  expect(control(t("disks.out.do"))).toBeUndefined()
  expect(control(t("disks.out.anyway"))).toBeUndefined()
})

test("a missing disk says what waits for it and can be forgotten after a question", async () => {
  const lost = restingDisk({ comes: false })
  open(One, disksOf(diskServer({ disks: [mainDisk(), lost] })), {}, { item: COPIES })
  await says(t("disks.said.away.waits", { names: t("disks.thing.backups") }))
  expect(control(t("disks.out.label"))).toBeUndefined()
  await click(await there(t("disks.forget.do")))
  await says(t("disks.forget.used", { names: t("disks.thing.backups") }))
  expect(page!.asked).toEqual([])
  await click(await inDialog(t("disks.forget.do")))
  await until(() => page!.asked.length === 1, "the order")
  expect(page!.asked[0]?.path).toBe(`${API}/${COPIES}/forget`)
})

test("a disk with older files is used only after a question", async () => {
  open(One, disksOf(diskServer({ disks: [mainDisk(), disk({ state: "older" })] })), {}, { item: BIG })
  await click(await there(t("disks.older.do")))
  await says(t("disks.older.title", { name: "Big" }))
  expect(page!.asked).toEqual([])
  await click(await inDialog(t("disks.older.do")))
  await until(() => page!.asked.length === 1, "the order")
  expect(page!.asked[0]).toEqual({ method: "POST", path: `${API}/${BIG}/use`, body: { accept: "older" } })
})

test("a disk that does not open can be looked at and is never offered for erasing", async () => {
  open(One, disksOf(diskServer({ disks: [mainDisk(), disk({ state: "broken", free: -1 })] })), {}, { item: BIG })
  await click(await there(t("disks.guest.still")))
  await until(() => page!.asked.length === 1, "the order")
  expect(page!.asked[0]).toEqual({ method: "POST", path: `${API}/guest`, body: { print: "b".repeat(64) } })
  expect(has(t("disks.form.erase"))).toBe(false)
  expect(has(t("disks.offer.erase"))).toBe(false)
})

test("a disk or a drive that is gone says so", async () => {
  for (const [Page, item] of [
    [One, "nothing"],
    [New, "e".repeat(64)],
  ] as const) {
    open(Page, disksOf(diskServer()), {}, { item })
    await says(t("disks.gone.text"))
    page!.close()
  }
})

test("an empty disk is set up with one button, and then leads to the backups", async () => {
  const made = "11111111-2222-4333-8444-555555555555"
  const state = open(
    New,
    disksOf(diskServer({ new: [blank({ advice: { do: "backups" } })] })),
    {
      [`POST ${API}/erase`]: () => {
        const going = order({ do: "erase", drive: blank() })
        state.all = disksOf(diskServer({ new: [blank()], order: going }))
        return going
      },
    },
    { item: EMPTY },
  )
  await says(t("disks.form.recommended", { what: t("disks.for.backups") }))
  await click(await there(t("disks.form.do")))
  await says(t("disks.doing.erase.text"))
  expect(page!.asked).toEqual([
    {
      method: "POST",
      path: `${API}/erase`,
      body: { print: EMPTY, expect: "empty", name: t("disks.form.name.backups"), usedFor: "backups" },
    },
  ])
  state.all = disksOf(
    diskServer({
      disks: [mainDisk(), disk({ id: made, name: "Backup disk", usedFor: "backups" })],
      order: order({ do: "erase", disk: made, code: "ok" }),
    }),
  )
  await says(t("disks.done.backups"))
  await click(await there(t("disks.done.toBackups")))
  expect(location.pathname + location.search).toBe(placePath(made))
})

test("a disk with files is first looked at and erased only with the right characters", async () => {
  const { guest } = example().servers[0]!
  let tries = 0
  const state = open(
    New,
    disksOf(diskServer({ new: [full()] })),
    {
      [`POST ${API}/guest`]: () => {
        state.all = disksOf(diskServer({ new: [full()], guest }))
        return order({ do: "guest", code: "ok" })
      },
      [`POST ${API}/erase`]: () =>
        ++tries === 1 ? new Refusal(422, { code: "typed" }) : order({ do: "erase", drive: full() }),
    },
    { item: FAMILY },
  )
  await click(await there(t("disks.offer.erase")))
  await says(t("disks.offer.looked"))
  expect(control(t("disks.form.erase"))).toBeUndefined()
  await click(await there(t("disks.guest.see")))
  await says("Documents")
  await says(t("disks.guest.open"))
  await click(await there(t("disks.form.erase")))
  const box = await dialog()
  for (const text of ["Seagate Expansion, 4 TB", "NA8X5678", "FAMILY", "Photos, Documents, Tax", t("disks.erase.gone")])
    expect([text, box.textContent?.includes(text)]).toEqual([text, true])
  const press = await inDialog(t("disks.erase.do", { name: "Seagate Expansion, 4 TB" }))
  expect(off(press)).toBe(true)
  const typed = await field(t("disks.erase.serial"))
  await type(typed, "567")
  expect(off(press)).toBe(true)
  await type(typed, "1111")
  await click(press)
  await says(t("disks.error.typed"))
  await type(typed, "5678")
  expect(has(t("disks.error.typed"))).toBe(false)
  await until(() => !off(press), "the button")
  await click(press)
  await until(() => !document.querySelector("[role=dialog]"), "the end of the question")
  expect(page!.asked.filter((a) => a.path.endsWith("/erase")).map((a) => a.body)).toEqual(
    ["1111", "5678"].map((x) => ({
      print: FAMILY,
      expect: "files",
      name: t("disks.form.name.backups"),
      usedFor: "backups",
      typed: x,
    })),
  )
})

test("an erase waits for a new sign-in and then goes on as it was confirmed", async () => {
  let asked = 0
  open(
    New,
    disksOf(diskServer({ new: [blank()] })),
    { [`POST ${API}/erase`]: () => (++asked === 1 ? new Refusal(428) : order({ do: "erase", drive: blank() })) },
    { item: EMPTY },
  )
  await click(await there(t("disks.form.do")))
  await click(await there("signed in again"))
  await until(() => asked === 2, "the order")
  expect(page!.asked[0]?.body).toEqual(page!.asked[1]?.body)
})

test("another disk in its place ends the question with nothing erased", async () => {
  const state = open(
    New,
    disksOf(diskServer({ new: [full({ contents: "unknown", parts: [] })] })),
    {
      [`POST ${API}/erase`]: () => {
        state.all = disksOf(diskServer({ new: [full({ print: "e".repeat(64) })] }))
        return new Refusal(409, { code: "changed" })
      },
    },
    { item: FAMILY },
  )
  await says(t("disks.offer.unknown.text"))
  await click(await there(t("disks.offer.erase")))
  await click(await there(t("disks.form.erase")))
  expect((await dialog()).textContent).toContain(t("disks.erase.unknown"))
  await type(await field(t("disks.erase.serial")), "5678")
  await click(await inDialog(t("disks.erase.do", { name: "Seagate Expansion, 4 TB" })))
  await says(t("disks.why.changed"))
  await says(t("disks.gone.title"))
  expect(document.querySelector("[role=dialog]")).toBeNull()
})

test("a disk of a group warns in the last question too, and one without a number is confirmed by its size", async () => {
  const d = full({ contents: "member", serial: "", bus: "virtio", erase: { by: "size", size: "4 TB" } })
  open(New, disksOf(diskServer({ kind: "server", new: [d] })), {}, { item: FAMILY })
  await says(t("disks.offer.member.text"))
  await click(await there(t("disks.offer.erase")))
  await click(await there(t("disks.form.erase")))
  const box = await dialog()
  for (const text of [t("disks.erase.member"), t("disks.erase.shared"), t("disks.erase.size", { size: "4 TB" })])
    expect([text, box.textContent?.includes(text)]).toEqual([text, true])
})

for (const refused of ["used", "double", "listed"] as const)
  test(`a drive that is refused has no way to erase it: ${refused}`, async () => {
    open(New, disksOf(diskServer({ new: [full({ erase: { refused } })] })), {}, { item: FAMILY })
    await says(t(`disks.offer.${refused}.text`))
    expect(has(t("disks.offer.erase"))).toBe(false)
    expect(has(t("disks.form.erase"))).toBe(false)
  })

test("a disk of a Popcan is used as it is", async () => {
  const d = full({
    contents: "popcan",
    parts: [{ number: 1, size: 4e12, type: "btrfs", label: "popcan", disk: COPIES }],
  })
  open(New, disksOf(diskServer({ new: [d] })), {}, { item: FAMILY })
  await says(t("disks.offer.popcan.text"))
  await type(await field(t("disks.name.label")), "Old")
  await click(await there(t("disks.offer.use")))
  await until(() => page!.asked.length === 1, "the order")
  expect(page!.asked[0]).toEqual({ method: "POST", path: `${API}/${COPIES}/use`, body: { name: "Old" } })
})

test("the record of every erase opens below the list", async () => {
  const done = { number: 1, machine: "", do: "erase", name: "Copies", at: 1_796_000_000, code: "ok" }
  open(List, disksOf(diskServer()), { [`GET ${API}/orders`]: [done] })
  await click(await there(t("disks.history.all")))
  await says(t("disks.history.with", { what: t("disks.history.erase"), name: "Copies" }))
  expect(drivePath({ print: undefined })).toBeUndefined()
})

test("a look at a disk that does not open is told when it fails", async () => {
  const broken = [mainDisk(), disk({ state: "broken", free: -1 })]
  const state = open(
    One,
    disksOf(diskServer({ disks: broken })),
    {
      [`POST ${API}/guest`]: () => {
        state.all = disksOf(
          diskServer({ disks: broken, order: order({ do: "guest", code: "unreadable", endedAt: now() }) }),
        )
        return order({ do: "guest" })
      },
    },
    { item: BIG },
  )
  await click(await there(t("disks.guest.still")))
  await says(t("disks.failed.guest"))
})
