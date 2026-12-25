import { expect, test } from "bun:test"
import {
  failureOf,
  followsDeviceFocus,
  initialMirror,
  parseMessage,
  reduceMirror,
  shareNodes,
  USER_FOCUS_HOLD_MS,
  toMirror,
  windowChange,
  type ServerMessage,
  type WireWindow,
} from "./a11y-mirror"

const password = (n: number) => `Password, ${n} characters`

const chat = (send = "Send", extra: WireWindow[] = []): ServerMessage => ({
  type: "screen",
  source: "bridge",
  windows: [
    {
      id: "w1",
      kind: "app",
      app: "Chat",
      title: "Mia",
      nodes: [
        {
          id: "w1:list",
          role: "list",
          actions: ["scrollForward", "eval"],
          children: [
            { id: "w1:a", role: "text", name: "Hello" },
            { id: "w1:b", role: "text", name: "How are you?" },
          ],
        },
        { id: "w1:field", role: "textbox", name: "Message", value: "On my way" },
        { id: "w1:send", role: "button", name: send, bounds: [10, 20, 30, 40] },
      ],
    },
    ...extra,
  ],
})

test("a screen becomes the kit's windows", () => {
  const s = reduceMirror(initialMirror, chat(), password)
  expect(s.status).toBe("live")
  expect(s.source).toBe("bridge")
  const [w] = s.windows
  expect(w?.app).toBe("Chat")
  expect(w?.nodes[0]?.actions).toEqual(["scrollForward"])
  expect(w?.nodes[2]).toEqual({ id: "w1:send", role: "button", name: "Send", bounds: [10, 20, 30, 40] })
})

test("nodes that did not change stay the same objects", () => {
  const a = reduceMirror(initialMirror, chat(), password)
  const b = reduceMirror(a, chat(), password)
  expect(b.windows).toBe(a.windows)
  const c = reduceMirror(b, chat("Send now"), password)
  expect(c.windows).not.toBe(b.windows)
  const [before] = b.windows
  const [after] = c.windows
  expect(after?.nodes[0]).toBe(before?.nodes[0])
  expect(after?.nodes[1]).toBe(before?.nodes[1])
  expect(after?.nodes[2]).not.toBe(before?.nodes[2])
  expect(after?.nodes[2]?.name).toBe("Send now")
})

test("a child that changes keeps its siblings", () => {
  const prev = [
    toMirror(
      {
        id: "l",
        role: "list",
        children: [
          { id: "a", role: "text", name: "A" },
          { id: "b", role: "text", name: "B" },
        ],
      },
      password,
    ),
  ]
  const next = [
    toMirror(
      {
        id: "l",
        role: "list",
        children: [
          { id: "a", role: "text", name: "A" },
          { id: "b", role: "text", name: "B2" },
          { id: "c", role: "text", name: "C" },
        ],
      },
      password,
    ),
  ]
  const out = shareNodes(prev, next)
  expect(out[0]).not.toBe(prev[0])
  expect(out[0]?.children?.[0]).toBe(prev[0]?.children?.[0])
  expect(out[0]?.children?.map((n) => n.name)).toEqual(["A", "B2", "C"])
})

test("password fields say their length and never a value", () => {
  const n = toMirror({ id: "p", role: "textbox", name: "PIN", password: true, textLength: 4, value: "1234" }, password)
  expect(n.value).toBeUndefined()
  expect(n.state).toBe("Password, 4 characters")
  expect(n.password).toBe(true)
})

test("unknown roles, kinds and bounds are not passed on", () => {
  const s = reduceMirror(
    initialMirror,
    {
      type: "screen",
      source: "tree",
      windows: [
        { id: "w1", kind: "app", nodes: [{ id: "x", role: "marquee", bounds: [1, 2] }] },
        { id: "w2", kind: "overlay", nodes: [] },
      ],
    },
    password,
  )
  expect(s.windows).toHaveLength(1)
  expect(s.windows[0]?.nodes[0]).toEqual({ id: "x", role: "group" })
})

test("an excluded app pauses the mirror and an agent makes it read only", () => {
  const live = reduceMirror(initialMirror, chat(), password)
  const paused = reduceMirror(
    live,
    { type: "screen", source: "bridge", windows: [], paused: "excluded", app: "Bank" },
    password,
  )
  expect(paused.paused).toBe(true)
  expect(paused.pausedApp).toBe("Bank")
  expect(paused.windows).toEqual([])
  const held = reduceMirror(paused, { type: "state", source: "bridge", readOnly: true, agent: "Helper" }, password)
  expect([held.readOnly, held.agent]).toEqual([true, "Helper"])
  expect(reduceMirror(held, { type: "focus", id: "w1:send" }, password).focusId).toBe("w1:send")
})

test("a new window or dialog is announced, the same one is not", () => {
  const a = reduceMirror(initialMirror, chat(), password)
  expect(windowChange(a.windows, a.windows)).toBeUndefined()
  const d = reduceMirror(a, chat("Send", [{ id: "w2", kind: "dialog", title: "Delete?", nodes: [] }]), password)
  expect(windowChange(a.windows, d.windows)).toEqual({ app: "", title: "Delete?" })
  expect(windowChange([], a.windows)).toEqual({ app: "Chat", title: "Mia" })
})

test("messages from the socket are checked", () => {
  expect(parseMessage("nope")).toBeNull()
  expect(parseMessage(`{"type":"eval"}`)).toBeNull()
  expect(parseMessage(`{"type":"screen"}`)).toBeNull()
  expect(parseMessage(`{"type":"announce"}`)).toBeNull()
  expect(parseMessage(`{"type":"done","seq":3}`)).toEqual({ type: "done", seq: 3 })
  expect([failureOf("stale"), failureOf("read_only"), failureOf("not_found"), failureOf("timeout")]).toEqual([
    "stale",
    "readOnly",
    "notFound",
    "failed",
  ])
})

test("the socket's notification changes are counted and the state says whether it sends them", () => {
  const on = reduceMirror(
    initialMirror,
    { type: "state", source: "bridge", readOnly: false, notifications: true },
    password,
  )
  expect(on.notifications).toBe(true)
  const m = parseMessage(`{"type":"notifications"}`)
  expect(m).toEqual({ type: "notifications" })
  const changed = reduceMirror(reduceMirror(on, m!, password), m!, password)
  expect(changed.notificationChanges).toBe(2)
  expect(reduceMirror(changed, { type: "state", source: "tree", readOnly: false }, password).notifications).toBe(false)
})

test("the phone's focus does not pull the panel's away from where the user just moved it", () => {
  expect(followsDeviceFocus("a", undefined, 0)).toBe(true)
  const user = { id: "b", at: 10_000 }
  expect(followsDeviceFocus("a", user, 10_000 + USER_FOCUS_HOLD_MS - 1)).toBe(false)
  expect(followsDeviceFocus("b", user, 10_001)).toBe(true)
  expect(followsDeviceFocus("a", user, 10_000 + USER_FOCUS_HOLD_MS)).toBe(true)
})

test("reading that is off for every app is told apart from an app that is not read", () => {
  const off = reduceMirror(initialMirror, { type: "screen", source: "bridge", windows: [], paused: "off" }, String)
  expect([off.paused, off.readingOff, off.pausedApp]).toEqual([true, true, undefined])
  const kept = reduceMirror(
    off,
    { type: "screen", source: "bridge", windows: [], paused: "excluded", app: "Bank" },
    String,
  )
  expect([kept.paused, kept.readingOff, kept.pausedApp]).toEqual([true, false, "Bank"])
})
