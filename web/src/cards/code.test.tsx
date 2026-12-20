import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import { chatCard } from "./chat-cards"
import { CodeCard } from "./code"
import { PlainCodeCard } from "./code-plain"
import { languageOf, readCode } from "./code-model"
import { mutate } from "./testkit"

const card = (over: Record<string, unknown> = {}) => ({
  path: "shared/money.ts",
  code: 'export const rate = () => "<b>2</b>"\n',
  firstLine: 1,
  readAt: 1_800_000_000,
  ...over,
})
const draw = (over?: Record<string, unknown>, props = {}) =>
  renderToStaticMarkup(<CodeCard data={{ card: card(over) }} {...props} />)

test("a file's name says its language", () => {
  expect(languageOf("shared/money.ts")).toBe("ts")
  expect(languageOf("apps/x/Index.TSX")).toBe("tsx")
  expect(languageOf("tasks/a/TASK.md")).toBe("md")
  expect(languageOf(".gitignore")).toBe("")
  expect(languageOf("a.b/README")).toBe("")
})

test("the card shows the code as text, highlighted where it can be", () => {
  const html = draw()
  expect(html).toContain("shared/money.ts")
  expect(html).toContain("&lt;b&gt;2&lt;/b&gt;")
  expect(html).not.toContain("<b>2")
  expect(html).toContain("Draft")
  expect(html).toContain("As of")
  expect(html).not.toContain("<button")
  expect(draw({ main: true })).toContain("Main")
  expect(draw({ path: "x.unknown" })).toContain("export const rate")
})

test("a part of a file says where it starts and that it is cut", () => {
  const html = draw({ firstLine: 40, nextLine: 90, cut: true })
  expect(html).toContain("From line 40")
  expect(html).toContain("Only part of this file is shown")
  expect(draw()).not.toContain("Only part")
  expect(readCode({ card: card({ code: "x".repeat(40_000) }) })?.cut).toBe(true)
})

test("only the panel offers to copy, and only where there is a clipboard", () => {
  expect(draw({}, { panel: true })).not.toContain("<button")
  const g = globalThis as { isSecureContext?: boolean }
  g.isSecureContext = true
  const nav = Object.getOwnPropertyDescriptor(globalThis.navigator, "clipboard")
  Object.defineProperty(globalThis.navigator, "clipboard", {
    value: { writeText: () => Promise.resolve() },
    configurable: true,
  })
  try {
    expect(draw({}, { panel: true })).toContain("<button")
    expect(draw({}, { panel: false })).not.toContain("<button")
  } finally {
    Reflect.deleteProperty(g, "isSecureContext")
    if (nav) Object.defineProperty(globalThis.navigator, "clipboard", nav)
    else Reflect.deleteProperty(globalThis.navigator, "clipboard")
  }
})

test("no data breaks the card", () => {
  for (const bad of [undefined, {}, { card: card({ path: "" }) }, { card: card({ code: 3 }) }])
    expect(renderToStaticMarkup(<CodeCard data={bad} />)).toContain("can&#x27;t be shown here")
  for (const raw of mutate({ card: card() }, 1000)) {
    readCode(raw)
    renderToStaticMarkup(<CodeCard data={raw} />)
  }
})

test("the panel's chat draws it", () => {
  const html = renderToStaticMarkup(<>{chatCard("c", "1.0", { name: "code", data: { card: card() } })}</>)
  expect(html).toContain("shared/money.ts")
})

test("the card for hosts shows the same file as plain text", () => {
  const html = renderToStaticMarkup(<PlainCodeCard data={{ card: card({ firstLine: 7, cut: true }) }} />)
  for (const text of ["shared/money.ts", "&lt;b&gt;2&lt;/b&gt;", "From line 7", "Only part of this file"])
    expect(html).toContain(text)
  expect(html).not.toContain("<button")
  for (const raw of mutate({ card: card() }, 300)) renderToStaticMarkup(<PlainCodeCard data={raw} />)
  expect(renderToStaticMarkup(<PlainCodeCard data={{}} />)).toContain("can&#x27;t be shown here")
})
