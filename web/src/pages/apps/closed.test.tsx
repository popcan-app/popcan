import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import type { AppClosed, AppRow } from "../../api/api.gen"
import { eventText } from "../apps-model"
import { AppClosedNote, ClosedCallout, type StoreFacts } from "./closed"

const row = { app: "com.example.bank", package: "com.example.bank", user: 0, label: "Example" } as unknown as AppRow
const store = (over: Partial<StoreFacts>): StoreFacts => ({ links: {}, by: {}, categories: [], ...over })
const shown = (closed: Partial<AppClosed>, facts?: StoreFacts, held = false) =>
  renderToStaticMarkup(
    <ClosedCallout
      row={row}
      closed={{ kind: "crash", display: 0, at: 1, ...closed }}
      store={facts}
      held={held}
      open={() => Promise.resolve()}
      reload={() => {}}
    />,
  )

test("each end says what is known and no more", () => {
  for (const [closed, title, text] of [
    [{ kind: "crash" }, "Example closed itself", "It ran into an error."],
    [{ kind: "crash", own: true }, "Example closed itself", "Popcan cannot see why. Some apps do not run"],
    [{ kind: "quit" }, "Example closed itself", "Popcan cannot see why. Some apps do not run"],
    [{ kind: "missing" }, "Example closed itself", "A part of the app is missing"],
    [{ kind: "memory" }, "Example was closed", "There was not enough memory"],
    [{ kind: "silent" }, "Example was closed", "It stopped answering."],
    [{ kind: "ended" }, "Example was closed", "Popcan cannot see why."],
  ] as const) {
    const html = shown(closed)
    expect(html).toContain(title)
    expect(html).toContain(text)
    expect(html).not.toContain("Some banks")
  }
})

test("only an app of the store's finance category hears of banks, and only when nobody knows why", () => {
  const bank = store({ categories: ["Finance"] })
  expect(shown({ kind: "crash", own: true }, bank)).toContain("Some banks do not run on a phone they cannot check.")
  expect(shown({ kind: "quit" }, bank)).toContain("Popcan cannot see whether that is the reason.")
  for (const closed of [{ kind: "crash" }, { kind: "memory" }, { kind: "missing" }] as const) {
    expect(shown(closed, bank)).not.toContain("Some banks")
  }
})

test("the website shows only when the store knows it", () => {
  expect(shown({})).not.toContain("Website of")
  expect(shown({}, store({}))).not.toContain("Website of")
  const html = shown({}, store({ links: { website: "https://bank.example" } }))
  expect(html).toContain("Website of Example")
  expect(html).toContain('href="https://bank.example"')
})

test("the name of the error is a detail", () => {
  expect(shown({})).not.toContain("Details")
  expect(shown({ error: "com.example.No" })).toContain("com.example.No")
})

const disabled = (html: string) => html.split("<button").filter((b) => b.split(">")[0]?.includes('disabled=""')).length
const note = (r: AppRow) =>
  renderToStaticMarkup(<AppClosedNote row={r} held={false} open={() => Promise.resolve()} reload={() => {}} />)

test("nobody starts an app on a screen an agent works on", () => {
  expect(disabled(shown({}))).toBe(0)
  expect(disabled(shown({}, undefined, true))).toBe(1)
})

test("an app whose last start went well has no note", () => {
  expect(note(row)).toBe("")
  expect(note({ ...row, closed: { kind: "quit", display: 0, at: 1 } })).toContain("Example closed itself")
})

test("the history tells of it", () => {
  const event = { id: "1", at: 1, until: 1, kind: "popcan", action: "closed" } as Parameters<typeof eventText>[0]
  expect(eventText({ ...event, code: "crash" })).toMatchObject({
    actor: "app",
    title: "Closed right after it opened",
    detail: "an error in the app",
  })
  expect(eventText({ ...event, code: "quit" }).detail).toBeUndefined()
})
