import { afterEach, expect, test } from "bun:test"
import type { MachineMainFinding } from "../../api/api.gen"
import { t } from "../../i18n"
import { click, until } from "../../testing/dom"
import { main } from "../../testing/machines"
import { taking } from "../../testing/main-move"
import { control, openPage, Refusal, says, there } from "../../testing/settings-page"
import { Servers, TakeOver } from "."

let page: ReturnType<typeof openPage> | undefined

afterEach(() => {
  page?.close()
  page = undefined
})

const API = "/api/v1/main-server/taking"
const text = () => document.body.textContent ?? ""
const disabled = (name: string) => control(name)?.matches(":disabled, [aria-disabled=true]")

const thing = (over: Partial<MachineMainFinding>): MachineMainFinding => ({
  machine: "m_attic",
  kind: "app",
  id: "a1",
  title: "Notes",
  fate: "known",
  answer: "",
  copy: "",
  at: 0,
  back: "",
  code: "",
  ...over,
})

test("servers are taken over only after the owner said that the old one is off", async () => {
  let now = taking()
  page = openPage(TakeOver, {
    [`GET ${API}`]: () => now,
    [`POST ${API}`]: () => {
      now = taking({
        state: "takes",
        machines: now.machines.map((m) => (m.state === "here" ? { ...m, state: "taken" } : m)),
      })
      return now
    },
  })
  await there(t("machines.take.do"))
  expect(text()).toContain("sudo popcan-address https://panel.example.com")
  expect(text()).toContain(t("machines.take.off.text"))
  expect(disabled(t("machines.take.do"))).toBe(true)
  await click(document.querySelector("[role=checkbox]")!)
  await until(() => !disabled(t("machines.take.do")), "the button")
  await click(control(t("machines.take.do"))!)
  await says(t("machines.take.takes.title"))
  expect(page.asked).toEqual([{ method: "POST", path: API, body: { off: true, again: false } }])
  expect(document.querySelector('a[href="/settings/servers/lost/m_parents"]')).not.toBeNull()
  expect(document.querySelector("[role=checkbox]")).toBeNull()
})

test("going on without them is asked first", async () => {
  let now = taking()
  page = openPage(TakeOver, {
    [`GET ${API}`]: () => now,
    [`POST ${API}/leave`]: () => {
      now = taking({ state: "left" })
      return now
    },
  })
  await click(await there(t("machines.take.without.do")))
  const box = await until(() => document.querySelector("[role=alertdialog]"), "the question")
  expect(page.asked).toEqual([])
  await click(control(t("machines.take.without.do"), box)!)
  await says(t("machines.take.left.title"))
  expect(text()).not.toContain("popcan-address")
})

test("an old backup does not take servers from the Popcan that took over since without a question", async () => {
  const machines = [
    {
      machine: "m_attic",
      name: "Attic",
      state: "refuses" as const,
      code: "term" as const,
    },
  ]
  page = openPage(TakeOver, {
    [`GET ${API}`]: taking({ backupAt: 0, machines }),
    [`POST ${API}`]: taking({ state: "takes" }),
  })
  await there(t("machines.take.do"))
  expect(text()).not.toContain("1970")
  await click(document.querySelector("[role=checkbox]")!)
  await until(() => !disabled(t("machines.take.do")), "the button")
  await click(control(t("machines.take.do"))!)
  const box = await until(() => document.querySelector("[role=alertdialog]"), "the question")
  expect(box.textContent).toContain("Attic")
  expect(page.asked).toEqual([])
  await click(control(t("machines.take.again.confirm"), box)!)
  await until(() => page!.asked.length === 1, "the order")
  expect(page.asked[0]!.body).toEqual({ off: true, again: true })
})

test("the server's word that a later Popcan took over leads to the second question", async () => {
  let now = taking()
  page = openPage(TakeOver, {
    [`GET ${API}`]: () => now,
    [`POST ${API}`]: (body: { again: boolean }) => {
      if (body.again) return taking({ state: "takes" })
      now = taking({ machines: [{ machine: "m_attic", name: "Attic", state: "refuses", code: "term" }] })
      return new Refusal(409, { code: "later", detail: "raw" })
    },
  })
  await there(t("machines.take.do"))
  await click(document.querySelector("[role=checkbox]")!)
  await until(() => !disabled(t("machines.take.do")), "the button")
  await click(control(t("machines.take.do"))!)
  const box = await until(() => document.querySelector("[role=alertdialog]"), "the question")
  await click(control(t("machines.take.again.confirm"), box)!)
  await until(() => page!.asked.length === 2, "the second order")
  expect(page.asked.map((a) => a.body)).toEqual([
    { off: true, again: false },
    { off: true, again: true },
  ])
})

test("what an unknown app may do is shown before it is kept, and one without a copy leads to the backups", async () => {
  const films = thing({ id: "a2", title: "Films", fate: "missing" })
  let things = [thing({ fate: "unknown" }), films]
  page = openPage(TakeOver, {
    [`GET ${API}`]: () => taking({ state: "taken", things }),
    [`GET ${API}/apps/m_attic/a1`]: {
      title: "Notes",
      images: ["docker.io/example/notes:1"],
      wishes: [{ code: "outside", service: "", subject: "", write: false }],
    },
    [`POST ${API}/things`]: (body: { id: string }) => {
      if (body.id === "a2") return new Refusal(409, { code: "store", detail: "raw" })
      things = [thing({ fate: "unknown", answer: "take" }), films]
      return taking({ state: "taken", things })
    },
  })
  await click(await there("Keep it: Notes"))
  const box = await until(() => document.querySelector("[role=alertdialog]"), "the question")
  expect(box.textContent).toContain("docker.io/example/notes:1")
  expect(box.textContent).toContain(t("serverapps.wish.outside"))
  expect(page.asked).toEqual([])
  await click(control(t("machines.take.yes.unknown"), box)!)
  await until(() => !control("Keep it: Notes"), "the answer")
  await click(await there("Bring it back: Films"))
  await there(t("machines.take.store"))
  expect(page.asked).toHaveLength(2)
  expect(text()).not.toContain("raw")
})

test("what the backup does not know is answered one by one, and what it knows is only counted", async () => {
  let things = [
    thing({}),
    thing({ id: "a2", title: "", fate: "unknown" }),
    thing({ id: "a3", title: "Films", fate: "missing", machine: "m_old" }),
  ]
  page = openPage(TakeOver, {
    [`GET ${API}`]: () => taking({ state: "taken", things }),
    [`POST ${API}/things`]: (body: { id: string; take: boolean }) => {
      things = things.map((x) => (x.id === body.id ? { ...x, answer: body.take ? "take" : "leave" } : x))
      return taking({ state: "taken", things })
    },
  })
  await says(t("machines.take.app"))
  expect(text()).not.toContain("Notes")
  expect(text()).toContain("1 more is as in the backup.")
  await click(await there(`Leave it off: ${t("machines.take.app")}`))
  await until(() => control(`Keep it: ${t("machines.take.app")}`) === undefined, "the answer")
  await click(await there("Bring it back: Films"))
  await until(() => page!.asked.length === 2, "both answers")
  expect(page.asked.map((a) => a.body)).toEqual([
    { machine: "m_attic", kind: "app", id: "a2", take: false },
    { machine: "m_old", kind: "app", id: "a3", take: true },
  ])
})

test("things found before the word of the owner have no buttons yet", async () => {
  page = openPage(TakeOver, { [`GET ${API}`]: taking({ things: [thing({ fate: "newer" })] }) })
  await says("Notes")
  expect(control("Keep it as it is: Notes")).toBeUndefined()
})

test("an old server that came back and stopped is said", async () => {
  page = openPage(TakeOver, { [`GET ${API}`]: taking({ state: "taken", heard: true }) })
  await says(t("machines.take.heard.title"))
  expect(text()).not.toContain(t("machines.take.unheard"))
})

test("the list of servers leads to taking over, and says nothing without a loss", async () => {
  const list = { "GET /api/v1/machines": [main()] }
  page = openPage(Servers, { ...list, [`GET ${API}`]: taking() })
  await says(t("machines.take.ask.title"))
  page.close()
  page = openPage(Servers, { ...list, [`GET ${API}`]: taking({ state: "none", machines: [] }) })
  await says(t("machines.list.one.title"))
  expect(text()).not.toContain(t("machines.take.ask.title"))
})

test("a place that is not used says why, and goes on with the owner's word", async () => {
  let now = taking({
    state: "taken",
    things: [thing({ machine: "", fate: "missing", answer: "take", copy: "waits" })],
    stores: [
      { id: "bp_usb", name: "USB disk", looks: false, trouble: "locked" },
      { id: "bp_nas", name: "NAS", looks: true, trouble: "" },
      { id: "bp_far", name: "Far", looks: false, trouble: "away" },
    ],
  })
  page = openPage(TakeOver, {
    [`GET ${API}`]: () => now,
    "POST /api/v1/backups-places/bp_usb/accept": () => {
      now = taking({
        state: "taken",
        things: [thing({ machine: "", fate: "missing", answer: "take", copy: "none" })],
      })
      return { place: null }
    },
  })
  const name = t("machines.take.answerFor", { answer: t("machines.take.stores.go"), name: "USB disk" })
  await click(await there(name))
  expect(text()).toContain(t("machines.take.stores.locked"))
  expect(text()).toContain(t("machines.take.stores.looks"))
  expect(text()).toContain(t("backups.trouble.away"))
  expect(text()).toContain(t("machines.take.copy.waits"))
  const box = await until(() => document.querySelector("[role=alertdialog]"), "the question")
  expect(page.asked).toEqual([])
  await click(control(t("machines.take.stores.go"), box)!)
  await says(t("machines.take.copy.none"))
  expect(page.asked).toEqual([{ method: "POST", path: "/api/v1/backups-places/bp_usb/accept", body: { off: true } }])
  expect(text()).not.toContain("USB disk")
})

const lostApp = (id: string, title: string, over: Partial<MachineMainFinding> = {}) =>
  thing({ machine: "m_old", id, title, fate: "missing", copy: "has", ...over })

const both = (copied: number) =>
  taking({
    state: "taken",
    things: [
      thing({ machine: "m_old", fate: "missing", copy: "has", at: copied }),
      thing({ fate: "older", at: 1_700_000_000 }),
    ],
  })

const buttons = () =>
  [...document.querySelectorAll("button")]
    .map((b) => b.getAttribute("aria-label") ?? "")
    .filter((x) => x.endsWith(": Notes"))

test("a Popcan without other servers brings every app back with one button and says how far each is", async () => {
  let things = [lostApp("a1", "Notes"), lostApp("a2", "Films", { copy: "none" })]
  page = openPage(TakeOver, {
    [`GET ${API}`]: () => taking({ state: "left", machines: [], things }),
    [`POST ${API}/apps`]: () => {
      things = [lostApp("a1", "Notes", { answer: "take", back: "comes" }), things[1]!]
      return taking({ state: "left", machines: [], things })
    },
  })
  await click(await there(t("machines.take.all.do")))
  await says(t("machines.take.back.comes"))
  expect(page.asked).toEqual([{ method: "POST", path: `${API}/apps`, body: undefined }])
  expect(text()).toContain(t("machines.take.copy.none"))
  expect(text()).toContain(t("machines.take.all.working"))
  expect(control(t("machines.take.all.do"))).toBeUndefined()
  page.close()
  things = [lostApp("a1", "Notes", { answer: "take", back: "failed", code: "disk" })]
  page = openPage(TakeOver, { [`GET ${API}`]: taking({ state: "left", machines: [], things }) })
  await there(t("machines.take.all.do"))
  expect(text()).toContain(t("serverapps.why.disk"))
})

test("while no other server came, the page says what it waits for and lets the owner go on", async () => {
  page = openPage(TakeOver, {
    [`GET ${API}`]: taking({
      state: "takes",
      machines: [{ machine: "m_attic", name: "Attic", state: "away", code: "" }],
    }),
    [`POST ${API}/leave`]: taking({ state: "left", machines: [] }),
  })
  await says(t("machines.take.takes.none.title"))
  await click(control(t("machines.take.without.do"))!)
  const box = await until(() => document.querySelector("[role=alertdialog]"), "the question")
  await click(control(t("machines.take.without.do"), box)!)
  await until(() => page!.asked.length === 1, "the order")
  expect(page.asked[0]!.path).toBe(`${API}/leave`)
})

test("an old server whose address nobody knows is said, with what to do", async () => {
  page = openPage(TakeOver, { [`GET ${API}`]: taking({ state: "taken", lost: [] }) })
  await says(t("machines.take.lost.title"))
  expect(text()).not.toContain(t("machines.take.unheard"))
  page.close()
  page = openPage(TakeOver, { [`GET ${API}`]: taking({ state: "taken" }) })
  await says(t("machines.take.unheard"))
  expect(text()).not.toContain(t("machines.take.lost.title"))
})

test("of an app that lies in two places the newer one is offered first", async () => {
  page = openPage(TakeOver, { [`GET ${API}`]: both(1_700_100_000) })
  await there("Bring it back: Notes")
  expect(buttons()).toEqual(["Bring it back: Notes", "Use the one on Attic: Notes", "Leave it out: Notes"])
  page.close()
  page = openPage(TakeOver, { [`GET ${API}`]: both(1_600_000_000), [`POST ${API}/things`]: taking({ state: "taken" }) })
  await click(await there("Use the one on Attic: Notes"))
  expect(buttons()[0]).toBe("Use the one on Attic: Notes")
  await until(() => page!.asked.length === 1, "the answer")
  expect(page.asked[0]!.body).toEqual({ machine: "m_attic", kind: "app", id: "a1", take: true })
})

test("an app that waits for another server says so and can come back at once", async () => {
  const waits = thing({ machine: "m_old", fate: "missing", copy: "has", at: 5, back: "waits", code: "side" })
  page = openPage(TakeOver, {
    [`GET ${API}`]: () => taking({ state: "takes", things: [waits] }),
    [`POST ${API}/answer`]: () =>
      taking({ state: "takes", things: [{ ...waits, answer: "take", back: "", code: "" }] }),
  })
  await says(t("machines.take.back.side"))
  expect(control(t("machines.take.all.do"))).toBeUndefined()
  await click(await there(t("machines.take.answerFor", { answer: t("machines.take.yes.missing"), name: "Notes" })))
  await until(() => page!.asked.length > 0, "the answer")
  expect(page.asked[0]!.body).toMatchObject({ machine: "m_old", id: "a1", take: true })
})

test("an app with a newer one elsewhere says that its copies are read, then that the owner has to choose", async () => {
  const older = thing({ machine: "m_attic", fate: "older", at: 9 })
  const show = (over: object) => {
    const missing = thing({ machine: "m_old", fate: "missing", copy: "has", at: 5, ...over })
    return { [`GET ${API}`]: () => taking({ state: "takes", things: [missing, older] }) }
  }
  page = openPage(TakeOver, show({ back: "waits", code: "reads" }))
  await says(t("machines.take.back.reads"))
  page.close()
  page = openPage(TakeOver, show({ code: "asks" }))
  await says(t("machines.take.back.asks"))
  await there(t("machines.take.answerFor", { answer: t("machines.take.older.do", { name: "Attic" }), name: "Notes" }))
  expect(control(t("machines.take.all.do"))).toBeUndefined()
  page.close()
  page = openPage(TakeOver, show({ code: "asks", copy: "none", at: 0 }))
  await says(t("machines.take.copy.none"))
  expect(text()).not.toContain(t("machines.take.back.asks"))
})

test("what an app left on another server stays on offer after its copy is back", async () => {
  const things = [
    thing({ id: "a9", machine: "m_old", fate: "missing", answer: "take", copy: "has", at: 5, back: "back" }),
    thing({ id: "a9", machine: "m_attic", fate: "older", at: 9 }),
  ]
  page = openPage(TakeOver, {
    [`GET ${API}`]: () => taking({ state: "taken", things }),
    [`POST ${API}/answer`]: () => taking({ state: "taken" }),
  })
  const instead = t("machines.take.instead.do", { name: "Attic" })
  await click(await there(t("machines.take.answerFor", { answer: instead, name: "Notes" })))
  const box = await until(() => document.querySelector("[role=alertdialog]"), "the question")
  expect(page.asked).toEqual([])
  await click(control(t("machines.take.older.do", { name: "Attic" }), box)!)
  await until(() => page!.asked.length > 0, "the answer")
  expect(page.asked[0]!.body).toMatchObject({ machine: "m_attic", id: "a9", take: true })
})

test("the phone is on the page also after the others were left", async () => {
  const phone = thing({ machine: "m_old", kind: "phone", id: "p1", title: "", fate: "missing" })
  page = openPage(TakeOver, { [`GET ${API}`]: () => taking({ state: "left", things: [phone] }) })
  await there(
    t("machines.take.answerFor", { answer: t("machines.take.yes.missing"), name: t("machines.one.runs.phone") }),
  )
})
