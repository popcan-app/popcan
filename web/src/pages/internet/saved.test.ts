import { describe, expect, test } from "bun:test"
import type { DNSInput, DNSSettings, SafetyInput, SafetyView } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { dnsInput } from "./dns-model"
import { isStale } from "./errors"
import { safetyInput } from "./exits-model"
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

function versioned<V extends { version: number }, I extends { version?: number }>(
  start: V,
  input: (value: V) => I,
  merge: (value: V, body: I) => V,
) {
  const state = { value: start }
  const put = (body: I): Promise<V> => {
    if (body.version !== undefined && body.version !== state.value.version) {
      return Promise.reject(new ApiError(409, "stale"))
    }
    state.value = { ...merge(state.value, body), version: state.value.version + 1 }
    return Promise.resolve(state.value)
  }
  const tab = async () => {
    const saved = createSaved<V>(() => Promise.resolve(state.value))
    await saved.load()
    const save = (patch: Partial<V>) =>
      saved.save({ apply: (cur) => ({ ...cur, ...patch }), send: (next) => put(input(next)) })
    return { saved, save }
  }
  return { state, tab }
}

const failure = (e: unknown) => e

describe("two windows", () => {
  test("a stale window cannot turn the kill switch back off", async () => {
    const s = versioned<SafetyView, SafetyInput>(
      { killSwitch: false, reconnect: 10, version: 0, vpnDns: true, lan: "auto", lanSubnets: [] },
      safetyInput,
      (value, body) => ({ ...value, ...body, version: value.version }),
    )
    const [a, b] = [await s.tab(), await s.tab()]
    await a.save({ killSwitch: true })
    expect(isStale(await b.save({ reconnect: 30 }).catch(failure))).toBe(true)
    expect(s.state.value).toEqual({
      killSwitch: true,
      reconnect: 10,
      version: 1,
      vpnDns: true,
      lan: "auto",
      lanSubnets: [],
    })
    expect(b.saved.get()).toEqual({ value: s.state.value, saving: false })
    await b.save({ reconnect: 30 })
    expect(s.state.value).toEqual({
      killSwitch: true,
      reconnect: 30,
      version: 2,
      vpnDns: true,
      lan: "auto",
      lanSubnets: [],
    })
  })

  test("quick changes in one window are never stale to each other", async () => {
    const s = versioned<SafetyView, SafetyInput>(
      { killSwitch: false, reconnect: 10, version: 0, vpnDns: true, lan: "auto", lanSubnets: [] },
      safetyInput,
      (value, body) => ({ ...value, ...body, version: value.version }),
    )
    const a = await s.tab()
    await Promise.all([
      a.save({ killSwitch: true }),
      a.save({ reconnect: 30 }),
      a.save({ vpnDns: false, lan: "auto", lanSubnets: [] }),
    ])
    expect(s.state.value).toEqual({
      killSwitch: true,
      reconnect: 30,
      version: 3,
      vpnDns: false,
      lan: "auto",
      lanSubnets: [],
    })
  })

  test("a stale window cannot bring old DNS settings back", async () => {
    const start: DNSSettings = {
      all: false,
      allow: [],
      blocks: { ads: false, adult: false, malware: false },
      custom: [],
      devices: {},
      fallback: false,
      lists: [],
      protocol: "doh",
      resolver: "quad9",
      version: 4,
    }
    const s = versioned<DNSSettings, DNSInput>(start, dnsInput, (value, body) => ({
      ...value,
      ...body,
      version: value.version,
    }))
    const [a, b] = [await s.tab(), await s.tab()]
    await a.save({ blocks: { ads: true, adult: true, malware: true } })
    expect(isStale(await b.save({ fallback: true }).catch(failure))).toBe(true)
    expect(b.saved.get().value).toEqual(s.state.value)
    await b.save({ fallback: true })
    expect(s.state.value).toMatchObject({ blocks: { ads: true, adult: true, malware: true }, fallback: true })
  })
})
