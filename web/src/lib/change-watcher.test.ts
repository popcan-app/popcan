import { expect, test } from "bun:test"
import { changeWatcher, type Schedule } from "./change-watcher"

const flush = () => new Promise((r) => setTimeout(r, 0))

function harness() {
  const ticks: (() => void)[] = []
  let visible = true
  let stamp = "a"
  let fetches = 0
  const schedule: Schedule = {
    every(tick) {
      ticks.push(tick)
      return () => ticks.splice(ticks.indexOf(tick), 1)
    },
    visible: () => visible,
  }
  const w = changeWatcher(() => {
    fetches++
    return Promise.resolve(stamp)
  }, schedule)
  const tick = async () => {
    for (const t of ticks) t()
    await flush()
  }
  return {
    w,
    ticks,
    tick,
    flush,
    set: (s: string) => (stamp = s),
    hide: (h: boolean) => (visible = !h),
    fetches: () => fetches,
  }
}

test("listeners hear a changed stamp once, not the first one", async () => {
  const h = harness()
  let a = 0
  let b = 0
  const offA = h.w.subscribe(() => a++)
  const offB = h.w.subscribe(() => b++)
  await h.flush()
  expect(h.ticks.length).toBe(1)
  await h.tick()
  expect([a, b]).toEqual([0, 0])
  h.set("b")
  await h.tick()
  await h.tick()
  expect([a, b]).toEqual([1, 1])
  offA()
  h.set("c")
  await h.tick()
  expect([a, b]).toEqual([1, 2])
  offB()
  expect(h.ticks.length).toBe(0)
})

test("a hidden page does not poll", async () => {
  const h = harness()
  let n = 0
  const off = h.w.subscribe(() => n++)
  await h.flush()
  const before = h.fetches()
  h.hide(true)
  h.set("b")
  await h.tick()
  expect(h.fetches()).toBe(before)
  expect(n).toBe(0)
  h.hide(false)
  await h.tick()
  expect(n).toBe(1)
  off()
})

test("a new first subscriber starts from a fresh stamp", async () => {
  const h = harness()
  let n = 0
  h.w.subscribe(() => n++)()
  h.set("b")
  const off = h.w.subscribe(() => n++)
  await h.flush()
  await h.tick()
  expect(n).toBe(0)
  off()
})
