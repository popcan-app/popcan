import { afterEach, expect, mock, test } from "bun:test"
import type { CalendarEventItem } from "../api/api.gen"
import { byText, click, type as typeIn, until, type Mounted } from "../testing/dom"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { heading, holding, named, openPage, restore, serve, setNarrow } = await import("../testing/page")
const { dayStart } = await import("@popcan/ui")
const { t } = await import("../i18n")
const { default: Contacts } = await import("./contacts")
const { default: Calendar } = await import("./calendar")
const { default: AgentData } = await import("./agentdata")
const { eventsOn } = await import("./calendar-days")
const { toEvent } = await import("./calendar-model")

let app: Mounted | undefined

afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.replaceChildren()
  restore()
})

const back = (label: string) => document.querySelector<HTMLElement>(`header [aria-label="${label}"]`)!
async function fromMenu(label: string) {
  await click(
    await until(() => document.querySelector('[data-slot="page-header-extra"] [data-slot="more-menu"]'), "More"),
  )
  await click(await until(() => named(label, "[role=menuitem]"), label))
}

const marta = {
  id: "c1",
  name: "Marta Lind",
  phones: [{ value: "+15550142" }],
  emails: [],
  labels: [],
  addresses: [],
  favorite: false,
}

const contacts = () =>
  serve({
    "/contacts": { items: [marta], total: 1 },
    "/contacts/c1": marta,
    "/contacts-duplicates": [],
    "DELETE /contacts/c1": {},
    "/settings": [],
  })

test("a contact takes the place of the list, and is deleted from the menu after a question", async () => {
  setNarrow(true)
  const sent = contacts()
  app = await openPage("/contacts", Contacts)
  await click(await until(() => holding("Marta Lind"), "the contact"))
  await until(() => heading() === "Marta Lind", "the contact in the top line")
  expect(document.querySelector('[data-slot="phone-layout-header"]')).toBeNull()
  await click(back(t("contacts.back")))
  await until(() => heading() === t("shell.section.contacts"), "the list")
  await click(await until(() => holding("Marta Lind"), "the contact"))
  await fromMenu(t("contacts.person.delete"))
  const question = await until(() => document.querySelector('[role="alertdialog"]'), "the question")
  expect(question.textContent).toContain("Delete Marta Lind?")
  expect(sent).toHaveLength(0)
  await click(named(t("common.action.delete"), "button", question)!)
  await until(() => sent.length === 1, "deleted")
  expect(sent[0]?.path).toBe("/contacts/c1")
})

test("the form says when the contact was changed meanwhile", async () => {
  setNarrow(true)
  const sent = serve({
    "/contacts/c1": { ...marta, etag: "aa" },
    "/settings": [],
    "PUT /contacts/c1": () => new Response(JSON.stringify({ detail: "changed" }), { status: 409 }),
  })
  app = await openPage("/contacts?person=c1", Contacts)
  await until(() => heading() === "Marta Lind", "the contact")
  await fromMenu(t("contacts.person.edit"))
  const dialog = await until(() => document.querySelector('[role="dialog"]'), "the form")
  await click(named(t("common.action.save"), '[data-slot="dialog-footer"] button', dialog)!)
  await until(() => dialog.textContent?.includes(t("contacts.edit.changed")), "the refusal")
  expect(sent[0]?.body).toMatchObject({ etag: "aa" })
})

test("a contact that is gone still has a way back to the list", async () => {
  setNarrow(true)
  contacts()
  app = await openPage("/contacts?person=gone", Contacts)
  await until(() => heading() === t("contacts.detail.label"), "the contact")
  await click(back(t("contacts.back")))
  await until(() => heading() === t("shell.section.contacts"), "the list")
})

test("the form of a contact keeps Cancel and Save in view and saves", async () => {
  setNarrow(true)
  const sent = contacts()
  app = await openPage("/contacts?person=c1", Contacts)
  await until(() => heading() === "Marta Lind", "the contact")
  await fromMenu(t("contacts.person.edit"))
  const dialog = await until(() => document.querySelector('[role="dialog"]'), "the form")
  const save = named(t("common.action.save"), '[data-slot="dialog-footer"] button', dialog)!
  await click(save)
  await until(() => sent.length === 1, "saved")
  expect(sent[0]?.body).toMatchObject({ name: "Marta Lind" })
})

const noon = Math.floor(new Date().setHours(12, 0, 0, 0) / 1000)
const event = (over: Partial<CalendarEventItem>): CalendarEventItem =>
  ({
    id: "e1",
    eventId: "e1",
    title: "Dinner",
    start: noon,
    end: noon + 3600,
    allDay: false,
    calendar: "Popcan",
    source: "popcan",
    tone: "primary",
    onDevice: false,
    ...over,
  }) as CalendarEventItem

const zone = () => 0
const at = (day: number, hour = 0) => dayStart(day, zone) / 1000 + hour * 3600

const first = noon - 7 * 86_400
const series = { rrule: "FREQ=WEEKLY", zone: "UTC", repeats: true, etag: "aa" }
const calendar = (events: CalendarEventItem[], one: Partial<CalendarEventItem> = {}) =>
  serve({
    "/calendar": { events, truncated: false },
    "/calendar-sources": {
      sources: [{ id: "popcan:Popcan", name: "Popcan", source: "popcan", tone: "primary", count: 1 }],
      syncAvailable: true,
    },
    "DELETE /calendar/e1": {},
    "DELETE /calendar/e1%402": {},
    "/calendar/e1": event({ start: first, end: first + 3600, ...series, ...one }),
    "/calendar/e1%402": event({ id: "e1@2", ...series, ...one }),
    "PUT /calendar/e1": {},
    "PUT /calendar/e1%402": {},
  })

const openDinner = async (narrow: boolean) => {
  await click(await until(() => holding("Dinner", narrow ? "li button" : "button"), "the event"))
  return until(() => document.querySelector('[role="dialog"]'), "the event")
}

const pickScope = async (all: boolean, button: string) => {
  const radios = await until(() => {
    const found = document.querySelectorAll<HTMLElement>('[role="dialog"] [role="radio"]')
    return found.length === 2 ? found : undefined
  }, "the choice")
  if (all) await click(radios[1]!)
  await click(named(button, '[data-slot="dialog-footer"] button')!)
}

test("the calendar of a narrow screen is a day with its events, and one leads to its question", async () => {
  setNarrow(true)
  const sent = calendar([event({})])
  app = await openPage("/calendar", Calendar)
  const days = await until(() => document.querySelector(`[aria-label="${t("calendar.day.days")}"]`), "the days")
  expect(days.querySelectorAll("button")).toHaveLength(7)
  expect(days.querySelectorAll('[aria-pressed="true"]')).toHaveLength(1)
  await click(named(t("common.action.delete"), "button", await openDinner(true))!)
  const question = await until(() => document.querySelector('[role="alertdialog"]'), "the question")
  expect(question.textContent).toContain("Delete Dinner?")
  await click(named(t("common.action.delete"), "button", question)!)
  await until(() => sent.length === 1, "deleted")
  expect(sent[0]?.method).toBe("DELETE")
})

test("one time of a series goes alone, or every time of it", async () => {
  for (const all of [false, true]) {
    setNarrow(true)
    const sent = calendar([event({ id: "e1@2", ...series })])
    app = await openPage("/calendar", Calendar)
    await click(named(t("common.action.delete"), "button", await openDinner(true))!)
    await pickScope(all, t("common.action.delete"))
    await until(() => sent.length === 1, "deleted")
    expect(sent[0]).toMatchObject({ method: "DELETE", path: all ? "/calendar/e1" : "/calendar/e1%402" })
    app.unmount()
    document.body.replaceChildren()
  }
  app = undefined
})

test("a series is edited from its own start and one time of it from its own, and what the form does not show stays", async () => {
  for (const [narrow, all] of [
    [true, true],
    [false, true],
    [true, false],
  ] as const) {
    setNarrow(narrow)
    const sent = calendar([event({ id: "e1@2", ...series })])
    app = await openPage("/calendar", Calendar)
    await click(named(t("common.action.edit"), "button", await openDinner(narrow))!)
    await pickScope(all, t("common.action.edit"))
    const form = await until(() => document.querySelector("#calendar-event"), "the form")
    expect(form.textContent).toContain(t(all ? "calendar.edit.series" : "calendar.edit.one"))
    expect(form.querySelector('[name="calendar"]') !== null).toBe(all)
    await typeIn('#calendar-event [name="title"]', "Supper")
    await click(await until(() => byText("button", t("common.action.save")), "Save"))
    await until(() => sent.length === 1, "saved")
    const start = all ? first : noon
    expect(sent[0]).toMatchObject({
      method: "PUT",
      path: all ? "/calendar/e1" : "/calendar/e1%402",
      body: { title: "Supper", start, end: start + 3600, rrule: "FREQ=WEEKLY", zone: "UTC", etag: "aa" },
    })
    await until(() => !document.querySelector('[role="dialog"]'), "closed")
    app.unmount()
    document.body.replaceChildren()
  }
  app = undefined
})

test("the reminders and the people that came with an event are shown", async () => {
  setNarrow(true)
  calendar([event({ source: "import" })], {
    rrule: "",
    repeats: false,
    cancelled: true,
    alarms: [{ before: 900 }, { before: 86_400, email: true }, { before: -300, fromEnd: true }],
    people: [
      { name: "Mara Example", address: "mara@example.org", organizer: true, answer: "yes" },
      { address: "teo@example.org", optional: true, answer: "waiting" },
    ],
    morePeople: 3,
  })
  app = await openPage("/calendar", Calendar)
  const shown = await openDinner(true)
  await until(() => shown.textContent?.includes("Mara Example"), "the people")
  for (const text of [
    "Cancelled",
    "15 minutes before it starts",
    "1 day before it starts, by email",
    "5 minutes after it ends",
    "Organizer, Coming",
    "teo@example.org",
    "Optional, No answer yet",
    "and 3 more",
  ])
    expect(shown.textContent).toContain(text)
})

test("an event of the phone is only read", async () => {
  setNarrow(true)
  calendar([event({ source: "device", onDevice: true })])
  app = await openPage("/calendar", Calendar)
  await click(await until(() => holding("Dinner", "li button"), "the event"))
  const shown = await until(() => document.querySelector('[role="dialog"]'), "the event")
  expect(named(t("common.action.edit"), "button", shown)).toBeUndefined()
})

test("what stood beside the calendar is in its menu at both widths", async () => {
  for (const narrow of [true, false]) {
    setNarrow(narrow)
    calendar([event({})])
    app = await openPage("/calendar", Calendar)
    for (const label of [t("calendar.next.title"), t("calendar.sources.title")]) {
      await fromMenu(label)
      const dialog = await until(() => document.querySelector('[role="dialog"]'), label)
      expect(dialog.textContent).toContain(label)
      await click(named(t("ui.dialogContent.closeLabel"), "button", dialog)!)
      await until(() => !document.querySelector('[role="dialog"]'), "closed")
    }
    app.unmount()
    document.body.replaceChildren()
  }
  app = undefined
})

test("an event of several days is on each of them, and one that ends at midnight is not on the next", () => {
  const long = toEvent(event({ id: "long", start: at(10, 9), end: at(12, 9) }))
  const late = toEvent(event({ id: "late", start: at(10, 20), end: at(11) }))
  const on = (day: number) => eventsOn(day, [late, long], zone).map((e) => e.id)
  expect([on(9), on(10), on(11), on(12), on(13)]).toEqual([[], ["long", "late"], ["long"], ["long"], []])
})

test("the rows of a table are a list on a narrow screen, and one opens with all its fields", async () => {
  setNarrow(true)
  const owner = { kind: "skill", id: "parcels" }
  const sent = serve({
    "/agentdata": [{ owner, files: [{ name: "parcels.db", size: 4096, updatedAt: 1 }] }],
    "/tasks": [],
    "/agentdata/skill/parcels/files/parcels.db/tables": [
      {
        name: "parcels",
        rows: 1,
        indexes: [],
        columns: [
          { name: "id", type: "INTEGER", pk: true, notNull: true },
          { name: "tracking", type: "TEXT", pk: false, notNull: false },
          { name: "shop", type: "TEXT", pk: false, notNull: false },
          { name: "locker", type: "TEXT", pk: false, notNull: false },
        ],
      },
    ],
    "/agentdata/skill/parcels/files/parcels.db/tables/parcels/rows": { rows: [[1, "EX-2041", "Test Shop", null]] },
  })
  app = await openPage("/agent-data", AgentData)
  await click(await until(() => holding("parcels.db"), "the data"))
  await until(() => back(t("agentdata.back")), "the data in the top line")
  await click(await until(() => holding("EX-2041", "li button"), "the row"))
  const dialog = await until(() => document.querySelector('[role="dialog"]'), "its fields")
  expect([...dialog.querySelectorAll("dt")].map((e) => e.textContent)).toEqual(["id", "tracking", "shop", "locker"])
  expect(dialog.textContent).toContain(t("agentdata.row.none"))
  await click(named(t("common.action.close"), "button", dialog)!)
  await until(() => !document.querySelector('[role="dialog"]'), "the rows")
  await fromMenu(t("agent.data.actions.reset"))
  const question = await until(() => document.querySelector('[role="alertdialog"]'), "the question")
  expect(sent).toEqual([])
  await click(named(t("agentdata.resetConfirm"), "button", question)!)
  await until(() => sent.length > 0, "the deletion")
})

const store = (id: string) => ({ owner: { kind: "skill", id }, files: [{ name: `${id}.db`, size: 1, updatedAt: 1 }] })

test("the question about the data of one owner stays about it when the list changes", async () => {
  setNarrow(false)
  let owners = [store("parcels")]
  const sent = serve({
    "/agentdata": () => owners,
    "/tasks": [],
    "POST /agentdata/skill/parcels/files/parcels.db/snapshot": { name: "copy.db" },
  })
  const answer = globalThis.fetch
  const held = Promise.withResolvers<void>()
  globalThis.fetch = (async (...asked: Parameters<typeof fetch>) => {
    if (asked[1]?.method === "POST") await held.promise
    return answer(...asked)
  }) as typeof fetch
  app = await openPage("/agent-data", AgentData)
  await until(() => holding("parcels.db"), "the data")
  await fromMenu(t("agent.data.actions.snapshot"))
  await fromMenu(t("agent.data.actions.reset"))
  const question = await until(() => document.querySelector('[role="alertdialog"]'), "the question")
  owners = [store("receipts"), store("parcels")]
  held.resolve()
  await until(() => holding("receipts.db"), "the new list")
  expect(question.textContent).toContain("parcels")
  globalThis.fetch = answer
  await click(named(t("agentdata.resetConfirm"), "button", question)!)
  await until(() => sent.some((s) => /reset|DELETE/.test(`${s.method} ${s.path}`)), "the deletion")
  expect(JSON.stringify(sent.at(-1))).toContain("parcels")
})
