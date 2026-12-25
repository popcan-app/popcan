import { afterEach, expect, mock, test } from "bun:test"
import { click, mount, until, type Mounted } from "../testing/dom"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { PageShell } = await import("./page-shell")
const { StatusProvider } = await import("./status")
const { restore, setNarrow } = await import("../testing/page")

let app: Mounted | undefined

afterEach(() => {
  app?.unmount()
  app = undefined
  restore()
})

const items = ["Today", "Week", "Month", "Year"].map((label) => ({ id: label.toLowerCase(), label }))

async function draw(narrow: boolean, count: number) {
  setNarrow(narrow)
  const picked: string[] = []
  app = mount(
    <StatusProvider>
      <PageShell
        section="usage"
        status="3 runs"
        tabs={{ label: "Period", value: "today", onChange: (id) => picked.push(id), items: items.slice(0, count) }}
      >
        <p>Body</p>
      </PageShell>
    </StatusProvider>,
  )
  await until(() => document.querySelector("h1"), "the page")
  return picked
}

test("on a narrow screen the tabs stand under the title", async () => {
  const picked = await draw(true, 3)
  expect(document.querySelector('header [role="radiogroup"]')).toBeNull()
  const tabs = document.querySelector('[role="radiogroup"][aria-label="Period"]')
  expect(tabs?.querySelectorAll('[role="radio"]')).toHaveLength(3)
  expect(document.querySelector("header")?.textContent).not.toContain("3 runs")
  expect(document.body.textContent).toContain("3 runs")
  await click(tabs!.querySelectorAll('[role="radio"]')[1]!)
  expect(picked).toEqual(["week"])
})

test("four tabs on a narrow screen are one button with a list", async () => {
  await draw(true, 4)
  expect(document.querySelector('[role="radiogroup"]')).toBeNull()
  expect(document.querySelector('[role="combobox"][aria-label="Period"]')?.textContent).toContain("Today")
})

test("on a wide screen the tabs and the status stay in the line of the title", async () => {
  await draw(false, 3)
  expect(document.querySelector('header [role="radiogroup"]')).toBeTruthy()
  expect(document.querySelector("header")?.textContent).toContain("3 runs")
})

test("what is open of a list takes the line of the page on a narrow screen alone", async () => {
  for (const narrow of [true, false]) {
    setNarrow(narrow)
    let left = false
    app = mount(
      <StatusProvider>
        <PageShell
          section="contacts"
          actions={[{ id: "new", label: "New", onSelect: () => undefined }]}
          inside={{
            id: "c1",
            title: "Marta",
            backLabel: "Back to all",
            onBack: () => {
              left = true
            },
            menu: [{ id: "edit", label: "Edit", onSelect: () => undefined }],
          }}
        >
          <p>Body</p>
        </PageShell>
      </StatusProvider>,
    )
    const line = await until(() => document.querySelector("header"), "the line")
    const back = line.querySelector('[aria-label="Back to all"]')
    expect(line.querySelector("h1")?.textContent === "Marta").toBe(narrow)
    expect(line.textContent?.includes("New")).toBe(!narrow)
    expect(line.querySelector('[data-slot="more-menu"]') !== null).toBe(narrow)
    if (back) await click(back)
    expect(left).toBe(narrow)
    app.unmount()
    app = undefined
  }
})
