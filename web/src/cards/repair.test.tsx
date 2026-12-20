import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import { chatCard } from "./chat-cards"
import { RepairCard } from "./repair"
import { nextRead, readRepair, repairTone } from "./repair-model"
import { mutate } from "./testkit"

const card = (over: Record<string, unknown> = {}) => ({
  id: "rep_1",
  skill: "promo",
  ref: "promo#offers",
  run: "run_1",
  status: "running",
  verdict: { verdict: "upstream", cause: "The site <b>moved</b>", next: "Wait a day" },
  link: "https://phone.example/skills/promo",
  readAt: 1_800_000_000,
  ...over,
})
const draw = (over?: Record<string, unknown>, props = {}) =>
  renderToStaticMarkup(<RepairCard data={{ card: card(over) }} {...props} />)

test("the card puts the agent's verdict apart from the server's status", () => {
  const html = draw()
  for (const text of [
    "promo#offers",
    "The agent is repairing it",
    "The agent says the app or the site changed",
    "The site &lt;b&gt;moved&lt;/b&gt;",
    "Wait a day",
    "never from the agent&#x27;s words",
    'href="https://phone.example/skills/promo"',
  ])
    expect(html).toContain(text)
  expect(html).not.toContain("Evidence")
  expect(html).not.toContain("<button")
  const fixed = draw({ status: "unfixed", verdict: { verdict: "fixed", cause: "Tab renamed" } })
  expect(fixed).toContain("Not repaired")
  expect(fixed).toContain("The agent says it is fixed")
})

test("a fix that broke again says so first", () => {
  const html = draw({ status: "fixed", regressedAt: 1_800_000_100 })
  expect(html).toContain("The fix broke again")
  expect(repairTone(readRepair({ card: card({ status: "fixed", regressedAt: 5 }) })!)).toBe("danger")
  expect(repairTone(readRepair({ card: card({ status: "fixed" }) })!)).toBe("ok")
  expect(draw({ status: "flaky", verdict: undefined })).toContain("Passed when tried again")
})

test("it is read again only while the repair goes on", () => {
  expect(nextRead("running", 0)).toBe(15_000)
  expect(nextRead("asked", 60_000)).toBe(15_000)
  expect(nextRead("running", 2 * 60 * 60_000)).toBeUndefined()
  for (const s of ["fixed", "unfixed", "declined", "flaky"] as const) expect(nextRead(s, 0)).toBeUndefined()
})

test("no data breaks the card", () => {
  for (const bad of [undefined, {}, { card: card({ status: "won" }) }, { card: card({ ref: "" }) }])
    expect(renderToStaticMarkup(<RepairCard data={bad} />)).toContain("can&#x27;t be shown here")
  expect(readRepair({ card: card({ verdict: { verdict: "maybe", cause: "x" } }) })?.verdict).toBeUndefined()
  expect(draw({ link: "javascript:alert(1)" })).not.toContain("href")
  for (const raw of mutate({ card: card() }, 1000)) {
    readRepair(raw)
    renderToStaticMarkup(<RepairCard data={raw} />)
  }
})

test("the panel's chat draws it with a way to the skill", () => {
  const html = renderToStaticMarkup(<>{chatCard("c", "1.0", { name: "repair", data: { card: card() } })}</>)
  expect(html).toContain("Open the skill")
  expect(html).not.toContain("phone.example")
})

test("each verdict has its words", () => {
  expect(draw({ verdict: { verdict: "needs-owner", cause: "Sign in" } })).toContain("only you can clear it")
  expect(draw({ verdict: { verdict: "unfixed", cause: "x" } })).toContain("it is not fixed")
})
