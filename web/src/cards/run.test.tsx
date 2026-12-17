import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import { chatCard } from "./chat-cards"
import { RunBody, RunCard, timeline } from "./run"
import { readResult, readRun, stopNote, watchRun, type RunState, type WatchDeps } from "./run-model"
import { mutate } from "./testkit"

const png = "data:image/png;base64,iVBORw0KGgo="
const now = () => Math.floor(Date.now() / 1000)
const card = (over: Record<string, unknown> = {}) => ({
  run: "run_1",
  ref: "iki#sync",
  status: "running",
  steps: [
    { at: 1_800_000_000, label: "Open the app" },
    { at: 1_800_000_004, label: "<b>Read</b>" },
  ],
  earlier: 12,
  ranSeconds: 75,
  requests: [],
  canStop: true,
  readAt: now(),
  ...over,
})
const data = (over?: Record<string, unknown>) => ({ run: "run_1", card: card(over) })
const call = () => Promise.resolve({ text: "" })
const draw = (over?: Record<string, unknown>, props = {}) =>
  renderToStaticMarkup(<RunCard data={data(over)} call={call} {...props} />)

test("a run shows its steps, its picture and Stop", () => {
  const html = draw({}, { images: { screen: png } })
  for (const text of ["iki#sync", "Running", "Ran for 1m 15s", "12 earlier steps", "&lt;b&gt;Read", png, ">Stop<"])
    expect(html).toContain(text)
  expect(html).not.toContain("As of")
  expect(timeline(readRun(data())!).map((s) => s.status)).toEqual(["done", "current"])
  expect(timeline(readRun(data({ status: "failed" }))!).at(-1)?.status).toBe("failed")
})

test("there is no Stop without the right, without a host that calls tools, or after the end", () => {
  expect(draw({ canStop: false })).not.toContain(">Stop<")
  expect(draw({}, { call: undefined })).not.toContain(">Stop<")
  expect(draw({ status: "done" })).not.toContain(">Stop<")
})

test("the model hears of a stop only when the run was stopped", () => {
  expect(stopNote(readRun(data({ status: "cancelled" }))!)).toContain("stopped the run run_1")
  expect(stopNote(readRun(data({ status: "done" }))!)).toBeUndefined()
})

test("an old card never passes for the present", () => {
  const old = draw({ readAt: 1_800_000_000 })
  expect(old).toContain("As of")
  expect(old).toContain("2027")
  expect(old).not.toContain('data-tone="agent"')
  expect(draw({ status: "done", readAt: 1_800_000_000, finishedAt: 1_800_000_000 })).not.toContain("As of")
})

test("only a picture from the answer is drawn", () => {
  for (const bad of [
    "https://evil.example/x.png",
    "data:image/svg+xml;base64,PHN2Zy8+",
    'data:image/png;base64,"onload=1',
    "/media/x",
  ])
    expect(draw({}, { images: { screen: bad } })).not.toContain("<img")
})

test("a waiting run says what for, with a way there only over the web", () => {
  const requests = [{ id: "ask_1", title: "Pay 12 EUR?", link: "https://phone.example/inbox/inb_1" }]
  const html = draw({ status: "waiting", requests })
  expect(html).toContain("Pay 12 EUR?")
  expect(html).toContain('href="https://phone.example/inbox/inb_1"')
  expect(draw({ status: "waiting", requests: [{ ...requests[0], link: "javascript:alert(1)" }] })).not.toContain(
    "javascript",
  )
  expect(draw({ status: "waiting" })).toContain("waits for your answer or sign-in")
})

test("long, missing and right-to-left text", () => {
  const html = draw({ ref: "م".repeat(2000), error: "x".repeat(100_000), result: '{"a":1}', cut: true, steps: [] })
  expect(html).toContain('dir="auto"')
  expect(html).toContain("No steps yet")
  expect(html).toContain("Only the beginning is shown")
  expect(html.length).toBeLessThan(30_000)
  for (const bad of [undefined, {}, data({ status: "flying" }), data({ run: "" })])
    expect(renderToStaticMarkup(<RunCard data={bad} />)).toContain("can&#x27;t be shown here")
})

test("no data breaks the reader or the card", () => {
  for (const raw of mutate(data({ requests: [{ id: "a", title: "b", link: "c" }] }), 1500)) {
    const view = readRun(raw)
    if (view) renderToStaticMarkup(<RunBody state={{ view }} fresh />)
  }
})

test("the panel's chat draws the same card without a frame", () => {
  const html = renderToStaticMarkup(<>{chatCard("c", "1.0", { name: "run", data: data() })}</>)
  expect(html).toContain("iki#sync")
  expect(html).not.toContain("<iframe")
})

class World {
  time = 0
  hidden = false
  reads = 0
  shown: RunState[] = []
  lost = 0
  status = "running"
  fail = false
  timers = new Map<number, { at: number; run: () => void }>()
  private id = 0
  private changed = new Set<() => void>()
  private gate: Promise<void> | undefined

  deps: WatchDeps = {
    read: async () => {
      this.reads += 1
      const { status, fail } = this
      if (this.gate) await this.gate
      if (fail) throw new Error("gone")
      return readResult({ text: "", data: data({ status }) })
    },
    show: (s) => this.shown.push(s),
    lost: () => {
      this.lost += 1
    },
    now: () => this.time,
    after: (ms, run) => {
      const id = this.id++
      this.timers.set(id, { at: this.time + ms, run })
      return () => this.timers.delete(id)
    },
    hidden: () => this.hidden,
    onVisibility: (f) => {
      this.changed.add(f)
      return () => this.changed.delete(f)
    },
  }

  hold() {
    const { promise, resolve } = Promise.withResolvers<void>()
    this.gate = promise
    return () => {
      resolve()
      this.gate = undefined
    }
  }

  see(hidden: boolean) {
    this.hidden = hidden
    for (const f of this.changed) f()
  }

  async pass(ms: number) {
    const end = this.time + ms
    for (;;) {
      const due = [...this.timers].filter(([, x]) => x.at <= end).toSorted((a, b) => a[1].at - b[1].at)[0]
      if (!due) break
      this.timers.delete(due[0])
      this.time = due[1].at
      due[1].run()
      await settle()
    }
    this.time = end
  }
}

const settle = () => new Promise((r) => setTimeout(r, 0))

test("it asks often at first, rarely later, and stops when the run ends", async () => {
  const w = new World()
  watchRun(w.deps, 0)
  await w.pass(60_000)
  expect(w.reads).toBe(21)
  await w.pass(60_000)
  expect(w.reads).toBeLessThan(29)
  w.status = "done"
  await w.pass(20_000)
  const { reads } = w
  expect(w.shown.at(-1)?.view.status).toBe("done")
  await w.pass(3_600_000)
  expect(w.reads).toBe(reads)
  expect(w.timers.size).toBe(0)
  expect(w.lost).toBe(0)
})

test("a hidden page asks nothing and asks at once when it is back", async () => {
  const w = new World()
  watchRun(w.deps, 3000)
  await w.pass(3000)
  expect(w.reads).toBe(1)
  w.see(true)
  await w.pass(600_000)
  expect(w.reads).toBe(1)
  w.see(false)
  await w.pass(0)
  expect(w.reads).toBe(2)

  const late = new World()
  const open = late.hold()
  watchRun(late.deps, 0)
  await late.pass(0)
  late.see(true)
  open()
  await settle()
  expect(late.shown.length).toBe(1)
  await late.pass(600_000)
  expect(late.reads).toBe(1)
})

test("it gives up after three failures and after half an hour", async () => {
  const w = new World()
  w.fail = true
  watchRun(w.deps, 0)
  await w.pass(600_000)
  expect([w.reads, w.lost]).toEqual([3, 1])
  const long = new World()
  watchRun(long.deps, 0)
  await long.pass(3 * 3_600_000)
  expect(long.lost).toBe(1)
  expect(long.timers.size).toBe(0)
})

test("an answer from before Stop does not bring the run back", async () => {
  const w = new World()
  const open = w.hold()
  const watch = watchRun(w.deps, 0)
  await w.pass(0)
  watch.accept(readResult({ text: "", data: data({ status: "cancelled" }) })!)
  open()
  await settle()
  expect(w.shown.map((s) => s.view.status)).toEqual(["cancelled"])
  await w.pass(600_000)
  expect(w.reads).toBe(1)
})

test("a host that never answers is given up on", async () => {
  const w = new World()
  w.hold()
  watchRun(w.deps, 0)
  await w.pass(600_000)
  expect([w.reads, w.lost]).toEqual([3, 1])
})
