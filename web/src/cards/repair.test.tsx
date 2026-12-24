import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import { chatCard } from "./chat-cards"
import { RepairCard } from "./repair"
import { nextRead, readRepair, repairTone, watchRepair, type RepairView } from "./repair-model"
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

test("a fix that loosened a check names it as text", () => {
  const html = draw({ status: "fixed", check: ['assert "some" is removed or <i>weaker</i>', 4] })
  expect(html).toContain("Check this fix")
  expect(html).toContain("assert &quot;some&quot; is removed or &lt;i&gt;weaker&lt;/i&gt;")
  expect(draw({ status: "fixed" })).not.toContain("Check this fix")
  expect(readRepair({ card: card({ check: Array.from({ length: 50 }, (_, i) => `c${i}`) }) })?.check).toHaveLength(20)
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

function watchBench(answers: (() => Promise<RepairView | undefined>)[], hidden = () => false) {
  let now = 0
  const timers: { ms: number; f: () => void }[] = []
  const seen: string[] = []
  let reads = 0
  const stop = watchRepair("rep_1", {
    read: () => {
      const a = answers[Math.min(reads, answers.length - 1)]
      reads += 1
      return a ? a() : Promise.resolve(undefined)
    },
    after: (ms, f) => {
      const t = { ms, f }
      timers.push(t)
      return () => timers.splice(timers.indexOf(t) >>> 0, 1)
    },
    hidden,
    now: () => now,
    onView: (v) => seen.push(v.status),
  })
  const tick = async () => {
    await Promise.resolve()
    await Promise.resolve()
    const t = timers.shift()
    if (!t) return undefined
    now += t.ms
    t.f()
    await Promise.resolve()
    await Promise.resolve()
    return t.ms
  }
  return { stop, tick, seen, reads: () => reads, timers }
}

const answer =
  (status: string, id = "rep_1") =>
  () =>
    Promise.resolve(readRepair({ card: card({ status, id }) }))

test("the card reads its repair again every 15 s until it is settled", async () => {
  const b = watchBench([answer("running"), answer("running"), answer("fixed")])
  expect(b.reads()).toBe(1)
  expect(await b.tick()).toBe(15_000)
  expect(await b.tick()).toBe(15_000)
  expect(await b.tick()).toBeUndefined()
  expect(b.seen).toEqual(["running", "running", "fixed"])
  expect(b.reads()).toBe(3)
})

test("the card waits while the tab is hidden", async () => {
  let hidden = true
  const b = watchBench([answer("fixed")], () => hidden)
  expect(b.reads()).toBe(0)
  expect(await b.tick()).toBe(1000)
  expect(b.reads()).toBe(0)
  hidden = false
  await b.tick()
  expect(b.reads()).toBe(1)
  expect(b.seen).toEqual(["fixed"])
})

test("the card gives up after three failed reads", async () => {
  const b = watchBench([
    () => Promise.reject(new Error("down")),
    answer("running", "rep_other"),
    () => Promise.resolve(undefined),
  ])
  while ((await b.tick()) !== undefined);
  expect(b.reads()).toBe(3)
  expect(b.seen).toEqual([])
})

test("the card stops reading after two hours and after it is gone", async () => {
  const b = watchBench([answer("running")])
  let n = 0
  while ((await b.tick()) !== undefined) n++
  expect(n).toBe(2 * 60 * 4)
  const c = watchBench([answer("running")])
  c.stop()
  await c.tick()
  expect(c.seen).toEqual([])
  expect(c.timers).toHaveLength(0)
})
