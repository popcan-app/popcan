import { afterEach, expect, jest, test } from "bun:test"
import { createBridge, PROTOCOL, type BridgeEvents, type MessageLike, type Port, toolResult } from "./bridge"
import { isRecord } from "./card-props"

const HOST = "https://host.example"
const CALL_LIMIT = 120_000

function setup(events: BridgeEvents = {}) {
  const host = { name: "host" }
  const sent: { message: Record<string, unknown>; origin: string }[] = []
  const handlers = new Set<(event: MessageLike) => void>()
  const port: Port = {
    host,
    send: (message, origin) => sent.push({ message: message as Record<string, unknown>, origin }),
    listen: (handler) => {
      handlers.add(handler)
      return () => handlers.delete(handler)
    },
  }
  const raw = (event: MessageLike) => handlers.forEach((h) => h(event))
  const from = (data: unknown, origin = HOST) => raw({ source: host, origin, data: rpc(data) })
  const bridge = createBridge(port, "widget-preview", events)
  const last = () => sent.at(-1)?.message ?? {}
  const connect = async (result: object = {}) => {
    const done = bridge.connect()
    from({ id: last().id, result })
    return done
  }
  return { bridge, sent, raw, from, last, connect, handlers }
}

function rpc(data: unknown): unknown {
  return isRecord(data) ? { jsonrpc: "2.0", ...data } : data
}

const ready = {
  hostCapabilities: { serverTools: {}, updateModelContext: { text: {} } },
  hostContext: { theme: "dark" },
}
const widget = { method: "ui/notifications/tool-result", params: { content: [], structuredContent: { id: "w" } } }

afterEach(() => {
  jest.useRealTimers()
})

test("the handshake asks for the specified version, reads the theme and says it is ready", async () => {
  const themes: string[] = []
  const h = setup({ theme: (s) => themes.push(s) })
  const info = await h.connect(ready)
  expect(h.sent[0]?.message).toMatchObject({
    jsonrpc: "2.0",
    method: "ui/initialize",
    params: { protocolVersion: PROTOCOL },
  })
  expect(h.sent[1]).toEqual({
    message: { jsonrpc: "2.0", method: "ui/notifications/initialized", params: {} },
    origin: HOST,
  })
  expect(info).toEqual({ canCall: true, canNote: true, canOpen: false })
  expect(themes).toEqual(["dark"])
})

test("a host that offers nothing gives a card without calls or notes", async () => {
  expect(await setup().connect({})).toEqual({ canCall: false, canNote: false, canOpen: false })
  expect(await setup().connect({ hostCapabilities: "all" })).toEqual({ canCall: false, canNote: false, canOpen: false })
})

test("messages from another window or another origin are ignored", async () => {
  const results: unknown[] = []
  const themes: string[] = []
  const h = setup({ result: (r) => results.push(r.data), theme: (s) => themes.push(s) })
  const connecting = h.bridge.connect()
  const id = h.last().id
  h.raw({ source: {}, origin: HOST, data: { jsonrpc: "2.0", id, result: ready } })
  h.raw({ source: null, origin: HOST, data: { jsonrpc: "2.0", id, result: ready } })
  expect(themes).toEqual([])
  h.from({ id, result: {} })
  await connecting

  h.raw({ source: {}, origin: HOST, data: { jsonrpc: "2.0", ...widget } })
  h.from(widget, "https://evil.example")
  h.from({ method: "ui/notifications/host-context-changed", params: { theme: "dark" } }, "https://evil.example")
  expect(results).toEqual([])
  expect(themes).toEqual([])

  h.from(widget)
  expect(results).toEqual([{ id: "w" }])
})

test("another window cannot answer a call", async () => {
  const h = setup()
  await h.connect(ready)
  let settled = false
  const call = h.bridge.call("widget_define", { id: "w" }).finally(() => {
    settled = true
  })
  const id = h.last().id
  h.raw({ source: {}, origin: HOST, data: { jsonrpc: "2.0", id, result: { content: [] } } })
  h.from({ id, result: { content: [] } }, "https://evil.example")
  h.from({ id: String(id), result: { content: [] } })
  await Promise.resolve()
  expect(settled).toBe(false)
  h.from({ id, result: { content: [{ type: "text", text: "saved" }] } })
  expect((await call).text).toBe("saved")
})

test("nothing counts before the handshake, and malformed messages are dropped", async () => {
  const results: unknown[] = []
  const h = setup({ result: (r) => results.push(r.data) })
  h.from(widget)
  await h.connect(ready)
  const sent = h.sent.length
  for (const data of [null, "x", 1, [], {}, { id: 99, result: {} }, { method: 5 }, { method: "unknown" }]) h.from(data)
  h.raw({ source: undefined, origin: HOST, data: widget })
  h.raw({ source: { name: "host" }, origin: HOST, data: { ...widget, jsonrpc: "2.0" } })
  expect(results).toEqual([])
  expect(h.sent.length).toBe(sent)
})

test("the host's requests get an answer and nothing else", async () => {
  const h = setup()
  await h.connect(ready)
  h.from({ id: "a", method: "ping" })
  expect(h.last()).toEqual({ jsonrpc: "2.0", id: "a", result: {} })
  h.from({ id: 7, method: "ui/resource-teardown", params: {} })
  expect(h.last()).toEqual({ jsonrpc: "2.0", id: 7, result: {} })
  h.from({ id: 8, method: "tools/call", params: { name: "x" } })
  expect(h.last()).toMatchObject({ id: 8, error: { code: -32601 } })
})

test("only the two known themes reach the card", async () => {
  const themes: string[] = []
  const h = setup({ theme: (s) => themes.push(s) })
  await h.connect({})
  for (const theme of ["light", "solarized", 5, "dark"])
    h.from({ method: "ui/notifications/host-context-changed", params: { theme } })
  expect(themes).toEqual(["light", "dark"])
})

test("a refused call fails with the host's reason, cut short", async () => {
  const h = setup()
  await h.connect(ready)
  const call = h.bridge.call("widget_define", {})
  h.from({ id: h.last().id, error: { code: 1, message: "x".repeat(5000) } })
  const err = await call.catch((e: unknown) => e)
  expect(err).toBeInstanceOf(Error)
  expect((err as Error).message.length).toBe(2000)
})

test("a silent host and a closed card end the calls", async () => {
  const h = setup()
  await h.connect(ready)
  const closed = h.bridge.call("widget_define", {}).catch((e: unknown) => String(e))
  h.bridge.close()
  expect(await closed).toContain("closed")
  expect(h.handlers.size).toBe(0)

  jest.useFakeTimers()
  const silent = setup()
  const waiting = silent.bridge.connect().catch((e: unknown) => String(e))
  jest.advanceTimersByTime(CALL_LIMIT)
  expect(await waiting).toContain("did not answer")
})

test("a size is told once, and only after the handshake", async () => {
  const h = setup()
  h.bridge.resized(300, 200)
  expect(h.sent).toEqual([])
  await h.connect({})
  const before = h.sent.length
  h.bridge.resized(300, 200)
  h.bridge.resized(300, 200)
  h.bridge.resized(300, 240)
  expect(h.sent.slice(before).map((s) => s.message.params)).toEqual([
    { width: 300, height: 200 },
    { width: 300, height: 240 },
  ])
})

test("an opaque host origin is answered without naming it", async () => {
  const h = setup()
  const connecting = h.bridge.connect()
  h.from({ id: h.last().id, result: {} }, "null")
  await connecting
  expect(h.sent.at(-1)?.origin).toBe("*")
  h.from({ id: 1, method: "ping" }, "https://evil.example")
  expect(h.last().method).toBe("ui/notifications/initialized")
})

test("a host on a scheme postMessage may not match is still answered", async () => {
  for (const scheme of ["vscode-webview://abc", "app://host", "file://", ""]) {
    const h = setup()
    const connecting = h.bridge.connect()
    h.from({ id: h.last().id, result: {} }, scheme)
    await connecting
    expect(h.sent.at(-1)?.origin).toBe("*")
    h.from({ id: 1, method: "ping" }, HOST)
    expect(h.last().method).toBe("ui/notifications/initialized")
  }
})

test("a call outlives the host asking the owner to allow it", async () => {
  jest.useFakeTimers()
  const h = setup()
  await h.connect(ready)
  const call = h.bridge.call("widget_define", {}).catch((e: unknown) => String(e))
  jest.advanceTimersByTime(CALL_LIMIT * 2)
  h.from({ id: h.last().id, result: { content: [{ type: "text", text: "saved" }] } })
  expect(await call).toMatchObject({ text: "saved" })
})

test("a tool result is read without trusting its shape", () => {
  expect(toolResult(null)).toEqual({ text: "", failed: false, data: undefined, meta: {} })
  expect(
    toolResult({
      content: [{ type: "text", text: "a" }, { type: "image", data: "x" }, null, { type: "text", text: 4 }],
      isError: true,
      structuredContent: { id: "w" },
      _meta: { k: 1 },
    }),
  ).toEqual({ text: "a", failed: true, data: { id: "w" }, meta: { k: 1 } })
  expect(toolResult({ _meta: [], content: {} }).meta).toEqual({})
  expect(toolResult({ structuredContent: "brief", _meta: { "app.popcan/card": "full" } }).data).toBe("full")
})
