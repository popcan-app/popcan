import { describe, expect, test } from "bun:test"
import { createSaved, MAX_QUEUED } from "./saved"

interface Settings {
  killSwitch: boolean
  reconnect: number
}

interface Put {
  body: Settings
  resolve: (v: Settings) => void
  reject: (e: Error) => void
}

const first: Settings = { killSwitch: false, reconnect: 10 }

function server() {
  const state = { value: first }
  const puts: Put[] = []
  const saved = createSaved(() => Promise.resolve(state.value))
  const save = (patch: Partial<Settings>) =>
    saved.save({
      apply: (cur) => ({ ...cur, ...patch }),
      send: (body) => new Promise<Settings>((resolve, reject) => puts.push({ body, resolve, reject })),
    })
  const answer = (i: number) => {
    const p = puts[i]!
    state.value = p.body
    p.resolve(p.body)
  }
  return { state, puts, saved, save, answer }
}

const settle = async () => {
  for (let i = 0; i < 10; i++) await Promise.resolve()
}

describe("saving", () => {
  test("a failed save keeps earlier saves, here and in the next request", async () => {
    const s = server()
    await s.saved.load()
    const a = s.save({ killSwitch: true })
    s.answer(0)
    await a
    const b = s.save({ reconnect: 30 })
    expect(s.saved.get().value).toEqual({ killSwitch: true, reconnect: 30 })
    s.puts[1]!.reject(new Error("offline"))
    expect(await b.catch((e: Error) => e.message)).toBe("offline")
    expect(s.saved.get()).toEqual({ value: { killSwitch: true, reconnect: 10 }, saving: false })
    void s.save({ reconnect: 5 })
    expect(s.puts[2]!.body).toEqual({ killSwitch: true, reconnect: 5 })
  })

  test("quick changes go one at a time and each starts from the last answer", async () => {
    const s = server()
    await s.saved.load()
    const a = s.save({ killSwitch: true })
    const b = s.save({ reconnect: 30 })
    expect(s.puts).toHaveLength(1)
    expect(s.saved.get()).toEqual({ value: { killSwitch: true, reconnect: 30 }, saving: true })
    s.answer(0)
    await a
    expect(s.saved.get()).toEqual({ value: { killSwitch: true, reconnect: 30 }, saving: true })
    await settle()
    expect(s.puts[1]!.body).toEqual({ killSwitch: true, reconnect: 30 })
    s.answer(1)
    await b
    expect(s.state.value).toEqual({ killSwitch: true, reconnect: 30 })
    expect(s.saved.get().saving).toBe(false)
  })

  test("a failed change is dropped alone; the ones behind it still go", async () => {
    const s = server()
    await s.saved.load()
    const a = s.save({ killSwitch: true }).catch(() => "failed")
    const b = s.save({ reconnect: 30 })
    s.puts[0]!.reject(new Error("x"))
    expect(await a).toBe("failed")
    await settle()
    expect(s.puts[1]!.body).toEqual({ killSwitch: false, reconnect: 30 })
    s.answer(1)
    await b
    expect(s.saved.get().value).toEqual({ killSwitch: false, reconnect: 30 })
  })

  test("after a failure the server's current value is read before the error is reported", async () => {
    const s = server()
    await s.saved.load()
    const a = s.save({ killSwitch: true })
    s.state.value = { killSwitch: true, reconnect: 5 }
    s.puts[0]!.reject(new Error("timeout"))
    await a.catch(() => {})
    expect(s.saved.get().value).toEqual({ killSwitch: true, reconnect: 5 })
  })

  test("nothing is sent before the first load, and the queue is bounded", async () => {
    const s = server()
    expect(await s.save({ reconnect: 5 }).catch(() => "refused")).toBe("refused")
    await s.saved.load()
    for (let i = 0; i < MAX_QUEUED; i++) void s.save({ reconnect: i })
    expect(await s.save({ reconnect: 99 }).catch(() => "refused")).toBe("refused")
    expect(s.puts).toHaveLength(1)
  })
})

function reads() {
  const pending: ((v: number) => void)[] = []
  const saved = createSaved(() => new Promise<number>((r) => pending.push(r)))
  return { pending, saved }
}

describe("polling", () => {
  test("a poll that started before a save cannot bring the old value back", async () => {
    const { pending, saved } = reads()
    const l1 = saved.load()
    pending[0]!(1)
    await l1
    const old = saved.load()
    await saved.save({ apply: () => 2, send: () => Promise.resolve(2) })
    pending[1]!(1)
    await old
    expect(saved.get().value).toBe(2)
    const fresh = saved.load()
    pending[2]!(3)
    await fresh
    expect(saved.get().value).toBe(3)
  })

  test("answers that arrive out of order keep the newest request", async () => {
    const { pending, saved } = reads()
    const a = saved.load()
    const b = saved.load()
    pending[1]!(2)
    await b
    pending[0]!(1)
    await a
    expect(saved.get().value).toBe(2)
  })

  test("subscribers hear every change until they leave, and the snapshot is stable", async () => {
    const { pending, saved } = reads()
    let n = 0
    const off = saved.subscribe(() => n++)
    const l = saved.load()
    pending[0]!(1)
    await l
    expect(n).toBe(1)
    expect(saved.get()).toBe(saved.get())
    off()
    await saved.save({ apply: () => 2, send: () => Promise.resolve(2) })
    expect(n).toBe(1)
  })
})
