import { expect, test } from "bun:test"
import { FakeClock, FakeEngine } from "./fake"
import { KEEP_MS, Ledger } from "./ledger"
import type { Heard as Any, Place } from "./types"
import { MAX_PHRASE } from "./wire"

const PATIENCE = 1500

type Heard = Extract<Any, { type: "phrase" | "failed" }>

function setUp(first: Place = "device") {
  const clock = new FakeClock()
  const heard: Any[] = []
  const engines = {} as Record<Place, FakeEngine>
  const at = { place: first }
  const ledger = new Ledger({
    engines: {
      device: (answer) => (engines.device = new FakeEngine(answer)),
      server: (answer) => (engines.server = new FakeEngine(answer)),
    },
    place: () => at.place,
    patience: () => PATIENCE,
    on: (e) => heard.push(e),
    clock,
  })
  let sample = 0
  const says = (ends = true) => {
    ledger.begin()
    for (let i = 0; i < 3; i++) ledger.push(Int16Array.of(++sample, ++sample))
    if (ends) ledger.end()
  }
  const results = () => heard.filter((e) => e.type === "phrase" || e.type === "failed")
  return { clock, heard, engines, at, ledger, says, results }
}

const text = (phrase: number, said: string): Heard => ({ type: "phrase", phrase, text: said })
const failed = (phrase: number, code: "failed" | "busy" | "timeout" | "closed"): Heard => ({
  type: "failed",
  phrase,
  code,
})

interface Row {
  name: string
  run: (t: ReturnType<typeof setUp>) => void
  want: Heard[]
  /** The sound the server got of each phrase. */
  server?: Record<number, number[]>
}

const FIRST = [1, 2, 3, 4, 5, 6]

const rows: Row[] = [
  {
    name: "the device hears it alone",
    run: ({ says, engines }) => {
      says()
      engines.device.says(1, "yes")
    },
    want: [text(1, "yes")],
  },
  {
    name: "the device breaks before the end",
    run: ({ says, engines, ledger, at }) => {
      says(false)
      at.place = "server"
      engines.device.fails(1)
      ledger.push(Int16Array.of(7))
      ledger.end()
      engines.server.says(1, "yes")
    },
    want: [text(1, "yes")],
    server: { 1: [...FIRST, 7] },
  },
  {
    name: "the device breaks after the end",
    run: ({ says, engines }) => {
      says()
      engines.device.fails(1)
      engines.server.says(1, "yes")
    },
    want: [text(1, "yes")],
    server: { 1: FIRST },
  },
  {
    name: "the device breaks with a phrase waiting behind another that is still said",
    run: ({ says, engines }) => {
      says()
      says(false)
      engines.device.fails(1)
      engines.device.fails(2)
      engines.server.says(1, "one")
    },
    want: [text(1, "one")],
    server: { 1: FIRST, 2: [7, 8, 9, 10, 11, 12] },
  },
  {
    name: "the device breaks after its answer",
    run: ({ says, engines }) => {
      says()
      engines.device.says(1, "yes")
      engines.device.fails(1)
    },
    want: [text(1, "yes")],
  },
  {
    name: "the device is late and the server answers",
    run: ({ says, engines, clock }) => {
      says()
      clock.pass(PATIENCE)
      engines.server.says(1, "server")
      engines.device.says(1, "device")
    },
    want: [text(1, "server")],
    server: { 1: FIRST },
  },
  {
    name: "the device is late and still first",
    run: ({ says, engines, clock }) => {
      says()
      clock.pass(PATIENCE)
      engines.device.says(1, "device")
      engines.server.says(1, "server")
    },
    want: [text(1, "device")],
    server: { 1: FIRST },
  },
  {
    name: "the device is late and the server fails",
    run: ({ says, engines, clock }) => {
      says()
      clock.pass(PATIENCE)
      engines.server.fails(1)
      engines.device.says(1, "device")
    },
    want: [text(1, "device")],
    server: { 1: FIRST },
  },
  {
    name: "the server is away while the phrase is said",
    run: ({ says, engines, ledger }) => {
      says(false)
      engines.device.fails(1)
      engines.server.fails(1, "closed")
      ledger.push(Int16Array.of(7))
      ledger.end()
    },
    want: [failed(1, "closed")],
  },
  {
    name: "both fail and it is tried again",
    run: ({ says, engines, ledger, clock }) => {
      says()
      engines.device.fails(1)
      engines.server.fails(1, "closed")
      clock.pass(KEEP_MS - 1)
      ledger.again()
      engines.server.says(1, "yes")
    },
    want: [failed(1, "closed"), text(1, "yes")],
    server: { 1: FIRST },
  },
  {
    name: "the sound is gone after a minute",
    run: ({ says, engines, ledger, clock }) => {
      says()
      engines.device.fails(1)
      engines.server.fails(1, "closed")
      engines.server.got.clear()
      clock.pass(KEEP_MS)
      ledger.again()
    },
    want: [failed(1, "closed")],
    server: {},
  },
  {
    name: "nobody ever answers",
    run: ({ says, clock }) => {
      says()
      clock.pass(KEEP_MS)
    },
    want: [failed(1, "timeout")],
    server: { 1: FIRST },
  },
  {
    name: "texts come out in the order they were said",
    run: ({ says, engines }) => {
      says()
      says()
      engines.device.says(2, "yes")
      engines.device.says(1, "shall I?")
    },
    want: [text(1, "shall I?"), text(2, "yes")],
  },
  {
    name: "the setting turns to the server in the middle of a phrase",
    run: ({ says, engines, ledger, at }) => {
      says()
      says(false)
      at.place = "server"
      ledger.leaveDevice()
      ledger.end()
      engines.device.says(1, "late")
      engines.server.says(1, "one")
      engines.server.says(2, "two")
    },
    want: [text(1, "one"), text(2, "two")],
    server: { 1: FIRST, 2: [7, 8, 9, 10, 11, 12] },
  },
  {
    name: "more wait than may",
    run: ({ says, engines }) => {
      for (let i = 0; i < 5; i++) says()
      for (let i = 1; i <= 4; i++) engines.device.says(i, String(i))
    },
    want: [text(1, "1"), text(2, "2"), text(3, "3"), text(4, "4"), failed(5, "busy")],
  },
]

for (const { name, run, want, server } of rows)
  test(name, () => {
    const t = setUp()
    run(t)
    expect(t.results()).toEqual(want)
    if (server) expect(Object.fromEntries(t.engines.server?.got ?? [])).toEqual(server)
  })

test("the setting turns to the device only for the next phrase", () => {
  const { says, at, ledger, engines, heard } = setUp("server")
  says(false)
  at.place = "device"
  ledger.push(Int16Array.of(7))
  ledger.end()
  says()
  expect([...engines.server.got.keys()]).toEqual([1])
  expect([...engines.device.got.keys()]).toEqual([2])
  expect(heard).toEqual([
    { type: "place", place: "server" },
    { type: "place", place: "device" },
  ])
})

test("live words come from whoever has the phrase now", () => {
  const { says, engines, ledger, heard } = setUp()
  says(false)
  engines.device.words(1, "one")
  engines.device.fails(1)
  engines.device.words(1, "one two")
  engines.server.words(1, "won")
  ledger.end()
  engines.server.says(1, "one two three")
  engines.server.words(1, "won")
  expect(heard.filter((e) => e.type === "words").map((e) => e.text)).toEqual(["one", "won"])
})

test("nothing of a cancelled phrase comes, and no timer stays", () => {
  const { says, engines, ledger, clock, results } = setUp()
  says()
  says(false)
  ledger.cancel()
  engines.device.says(1, "yes")
  expect(results()).toEqual([])
  expect(engines.device.dropped).toEqual([1, 2])
  expect(clock.waits).toBe(0)
  says()
  engines.device.says(3, "go on")
  expect(results()).toEqual([text(3, "go on")])
  expect(clock.waits).toBe(0)
})

test("a phrase that was none holds up nothing", () => {
  const { says, engines, ledger, results } = setUp()
  says()
  says(false)
  ledger.forget()
  says()
  engines.device.says(3, "three")
  engines.device.says(1, "one")
  expect(results()).toEqual([text(1, "one"), text(3, "three")])
})

test("a phrase longer than the longest goes on as the next one", () => {
  const { ledger, engines } = setUp()
  ledger.begin()
  for (let i = 0; i < 4; i++) ledger.push(new Int16Array(MAX_PHRASE / 4 + 1))
  ledger.end()
  expect([...engines.device.got.values()].map((v) => v.length)).toEqual([MAX_PHRASE, 4])
  expect(engines.device.ended).toEqual([1, 2])
})
