import { expect, test } from "bun:test"
import { chatEventsPath, watchWidgets, type Source } from "./widget-events"

class Fake implements Source {
  readyState = 1
  closed = false
  readonly on = new Map<string, () => void>()
  addEventListener(type: string, f: () => void) {
    this.on.set(type, f)
  }
  fire(type: "changed" | "open" | "error") {
    this.on.get(type)?.()
  }
  close() {
    this.closed = true
  }
}

function bench() {
  const sources: Fake[] = []
  const timers = new Map<number, { ms: number; f: () => void }>()
  let n = 0
  let calls = 0
  const live: boolean[] = []
  const stop = watchWidgets(
    () => {
      const s = new Fake()
      sources.push(s)
      return s
    },
    () => calls++,
    {
      after: (ms, f) => {
        const id = n++
        timers.set(id, { ms, f })
        return () => timers.delete(id)
      },
    },
    (up) => live.push(up),
  )
  const run = () => {
    const all = [...timers.values()]
    timers.clear()
    for (const x of all) x.f()
  }
  return { sources, timers, run, stop, calls: () => calls, live }
}

test("the first open loads once, for changes made before the stream was up", () => {
  const b = bench()
  b.sources[0]?.fire("open")
  b.run()
  expect(b.calls()).toBe(1)
  b.sources[0]?.fire("open")
  b.run()
  expect(b.calls()).toBe(1)
})

test("many changes at once load the widgets once", () => {
  const b = bench()
  b.sources[0]?.fire("open")
  b.run()
  for (let i = 0; i < 5; i++) b.sources[0]?.fire("changed")
  b.run()
  expect(b.calls()).toBe(2)
  b.sources[0]?.fire("changed")
  b.run()
  expect(b.calls()).toBe(3)
})

test("a lost connection is noticed once and again when it is back", () => {
  const b = bench()
  for (let i = 0; i < 3; i++) b.sources[0]?.fire("error")
  b.run()
  expect(b.calls()).toBe(1)
  b.sources[0]?.fire("open")
  b.run()
  expect(b.calls()).toBe(2)
  expect(b.sources).toHaveLength(1)
})

test("after a refusal it connects again later, and not after it was stopped", () => {
  const b = bench()
  const first = b.sources[0]
  if (!first) throw new Error("not opened")
  first.readyState = 2
  first.fire("error")
  first.fire("error")
  b.run()
  expect(first.closed).toBe(true)
  expect(b.sources).toHaveLength(2)
  b.sources[1]?.fire("changed")
  b.stop()
  expect(b.sources[1]?.closed).toBe(true)
  expect(b.timers.size).toBe(0)
})

test("it says when the stream is up and when it is lost", () => {
  const b = bench()
  expect(b.live).toEqual([])
  b.sources[0]?.fire("open")
  b.sources[0]?.fire("error")
  b.sources[0]?.fire("open")
  expect(b.live).toEqual([true, false, true])
})

test("a chat's events have a path of their own", () => {
  expect(chatEventsPath("chat_1")).toBe("/api/v1/agent/chats/chat_1/events")
  expect(chatEventsPath("a/b")).toBe("/api/v1/agent/chats/a%2Fb/events")
})
