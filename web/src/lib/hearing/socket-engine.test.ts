import { expect, test } from "bun:test"
import { FakeClock } from "./fake"
import { RETRY_MS, SocketEngine, type LineHandlers } from "./socket-engine"
import type { Answer, Phrase } from "./types"

function setUp() {
  const clock = new FakeClock()
  const answers: Answer[] = []
  const lines: { h: LineHandlers; got: unknown[]; readyState: number; closed: boolean }[] = []
  const engine = new SocketEngine(
    "chat",
    (h) => {
      const line = {
        h,
        got: [] as unknown[],
        readyState: 0,
        closed: false,
        send: (d: string | Int16Array) => void line.got.push(typeof d === "string" ? JSON.parse(d) : [...d]),
        close: () => void (line.closed = true),
      }
      lines.push(line)
      return line
    },
    (a) => answers.push(a),
    clock,
  )
  const opens = () => {
    lines.at(-1)!.readyState = 1
    lines.at(-1)!.h.open()
  }
  const breaks = () => {
    lines.at(-1)!.readyState = 3
    lines.at(-1)!.h.close()
  }
  const says = (m: object) => lines.at(-1)!.h.message(JSON.stringify(m))
  return { clock, answers, lines, engine, opens, breaks, says }
}

const phrase = (n: number, ended: boolean, ...sound: number[]): Phrase => ({
  n,
  chunks: [Int16Array.from(sound)],
  samples: sound.length,
  ended,
})
const start = (n: number) => ({ type: "start", phrase: n, use: "chat" })
const end = { type: "end" }

test("what was said before the line was there goes out once it is", () => {
  const { engine, lines, opens, says, answers } = setUp()
  const p = phrase(1, false, 1, 2)
  engine.take(p)
  p.chunks.push(Int16Array.of(3))
  engine.more(p, Int16Array.of(3))
  opens()
  engine.more(p, Int16Array.of(4))
  engine.end()
  expect(lines[0]!.got).toEqual([start(1), [1, 2], [3], [4], end])
  says({ type: "partial", phrase: 1, text: "go" })
  says({ type: "transcript", phrase: 1, text: "Go back" })
  says({ type: "transcript", phrase: 1, text: "again" })
  expect(answers).toEqual([
    { type: "words", phrase: 1, text: "go" },
    { type: "text", phrase: 1, text: "Go back" },
  ])
})

test("a phrase that comes from the device does not cut off the one that is being said", () => {
  const { engine, lines, opens } = setUp()
  const said = phrase(2, false, 5)
  engine.take(said)
  opens()
  engine.take(phrase(1, true, 1))
  engine.more(said, Int16Array.of(6))
  expect(lines[0]!.got).toEqual([start(2), [5], start(1), [1], end, start(2), [5], [6]])
})

test("a broken line sends what has no answer again, the one being said last", () => {
  const { engine, lines, opens, breaks, says, clock, answers } = setUp()
  engine.take(phrase(1, true, 1))
  engine.take(phrase(2, true, 2))
  opens()
  says({ type: "nothing", phrase: 1 })
  engine.take(phrase(3, false, 3))
  breaks()
  clock.pass(RETRY_MS[0])
  opens()
  expect(lines).toHaveLength(2)
  expect(lines[1]!.got).toEqual([start(2), [2], end, start(3), [3]])
  expect(answers).toEqual([{ type: "text", phrase: 1, text: "" }])
})

test("a server that stays away fails what waits, and a new phrase tries it again", () => {
  const { engine, lines, breaks, clock, answers } = setUp()
  engine.take(phrase(1, true, 1))
  breaks()
  for (const ms of RETRY_MS) {
    clock.pass(ms)
    breaks()
  }
  expect(answers).toEqual([{ type: "failed", phrase: 1, code: "closed" }])
  expect(lines).toHaveLength(RETRY_MS.length + 1)
  engine.take(phrase(2, true, 2))
  expect(lines).toHaveLength(RETRY_MS.length + 2)
})

test("errors go to their phrase, and one without a phrase to all", () => {
  const { engine, opens, says, answers } = setUp()
  for (const n of [1, 2, 3]) engine.take(phrase(n, true, n))
  opens()
  says({ type: "error", phrase: 2, code: "consent" })
  says({ type: "error", code: "bad_input" })
  expect(answers).toEqual([
    { type: "failed", phrase: 2, code: "consent" },
    { type: "failed", phrase: 1, code: "bad_input" },
    { type: "failed", phrase: 3, code: "bad_input" },
  ])
})

test("dropping the last one tells the server, and after close nothing comes", () => {
  const { engine, lines, opens, says, answers } = setUp()
  const [a, b] = [phrase(1, true, 1), phrase(2, true, 2)]
  engine.take(a)
  engine.take(b)
  opens()
  engine.drop(a)
  expect(lines[0]!.got).not.toContainEqual({ type: "cancel" })
  engine.drop(b)
  expect(lines[0]!.got.at(-1)).toEqual({ type: "cancel" })
  engine.close()
  says({ type: "transcript", phrase: 2, text: "late" })
  expect(lines[0]!.closed).toBe(true)
  expect(answers).toEqual([])
})

test("long sound is split into messages the server takes", () => {
  const { engine, lines, opens } = setUp()
  engine.take({ n: 1, chunks: [new Int16Array(40_000)], samples: 40_000, ended: true })
  opens()
  expect(lines[0]!.got.filter(Array.isArray).map((m) => m.length)).toEqual([16_000, 16_000, 8000])
})
