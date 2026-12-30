import { afterEach, beforeEach, expect, jest, test } from "bun:test"
import "../testing/dom"
import { parseSpoken, speak, speaking, stopSpeaking } from "./voice-speak"

class Line extends EventTarget {
  static readonly OPEN = 1
  static all: Line[] = []
  static get last(): Line {
    return Line.all.at(-1)!
  }
  readyState = 0
  sent: Record<string, unknown>[] = []
  constructor() {
    super()
    Line.all.push(this)
  }
  send(data: string) {
    this.sent.push(JSON.parse(data) as Record<string, unknown>)
  }
  close() {
    this.readyState = 3
  }
  opens() {
    this.readyState = 1
    this.dispatchEvent(new Event("open"))
  }
  breaks() {
    this.readyState = 3
    this.dispatchEvent(new Event("close"))
  }
  says(message: object) {
    this.dispatchEvent(new MessageEvent("message", { data: JSON.stringify(message) }))
  }
  sentence(n: number) {
    this.says({ type: "sentence", n, of: 5, mime: "audio/wav", language: "lt" })
    this.dispatchEvent(new MessageEvent("message", { data: new ArrayBuffer(n) }))
  }
}

class Player extends EventTarget {
  static last: Player
  static refuses = false
  src = ""
  error = null
  paused = true
  constructor() {
    super()
    Player.last = this
  }
  play() {
    this.paused = false
    return Player.refuses ? Promise.reject(new Error("not allowed")) : Promise.resolve()
  }
  pause() {
    this.paused = true
  }
  ends() {
    this.dispatchEvent(new Event("ended"))
  }
}

const real = { WebSocket: globalThis.WebSocket, Audio: globalThis.Audio, URL: globalThis.URL }
let open = new Set<string>()

class Urls extends URL {
  static override createObjectURL(b: Blob): string {
    const url = `blob:${b.size}`
    open.add(url)
    return url
  }
  static override revokeObjectURL(url: string) {
    open.delete(url)
  }
}

beforeEach(() => {
  Object.assign(globalThis, { WebSocket: Line, Audio: Player, URL: Urls })
  Line.all = []
  Player.refuses = false
  open = new Set()
  jest.useFakeTimers()
})

afterEach(() => {
  stopSpeaking()
  jest.useRealTimers()
  Object.assign(globalThis, real)
})

const starts = (text: string) => {
  const done = speak(text)
  Line.last.opens()
  return done
}

test("sentences are played one after the other and each is told", async () => {
  const done = starts("**Hello**")
  const line = Line.last
  expect(line.sent).toEqual([{ type: "start", text: "**Hello**", from: 1, waiting: 0, language: "" }])
  expect(speaking()).toBe(false)
  line.sentence(1)
  line.sentence(2)
  expect(speaking()).toBe(true)
  expect(Player.last.src).toBe("blob:1")
  Player.last.ends()
  expect(Player.last.src).toBe("blob:2")
  expect(line.sent.slice(1)).toEqual([{ type: "played" }])
  Player.last.ends()
  expect(speaking()).toBe(true)
  line.sentence(3)
  line.says({ type: "end" })
  expect(speaking()).toBe(true)
  Player.last.ends()
  await done
  expect(speaking()).toBe(false)
  expect(open.size).toBe(0)
})

test("stop closes the line and drops what was not played", async () => {
  const done = starts("Hello")
  Line.last.sentence(1)
  Line.last.sentence(2)
  stopSpeaking()
  await done
  expect(Line.last.readyState).toBe(3)
  expect(Player.last.paused).toBe(true)
  expect(open.size).toBe(0)
  Line.last.breaks()
  jest.advanceTimersByTime(60_000)
  expect(Line.all).toHaveLength(1)
})

test("a new text ends the one before it", async () => {
  const first = starts("One")
  const line = Line.last
  const second = starts("Two")
  await first
  expect(line.readyState).toBe(3)
  line.sentence(1)
  expect(speaking()).toBe(false)
  Line.last.says({ type: "end" })
  await second
})

test("a broken line goes on from the next sentence, once one is wanted", () => {
  void starts("Hello")
  Line.last.sentence(1)
  Line.last.sentence(2)
  Line.last.says({ type: "sentence", n: 3, of: 5, mime: "audio/wav", language: "lt" })
  Line.last.breaks()
  jest.advanceTimersByTime(60_000)
  expect(Line.all).toHaveLength(1)
  Player.last.ends()
  jest.advanceTimersByTime(500)
  expect(Line.all).toHaveLength(2)
  Line.last.opens()
  expect(Line.last.sent).toEqual([{ type: "start", text: "Hello", from: 3, waiting: 1, language: "lt" }])
  Line.last.sentence(3)
  Player.last.ends()
  expect(Player.last.src).toBe("blob:3")
})

test("a line that stays gone is given up", async () => {
  const done = speak("Hello").then(
    () => "read",
    () => "failed",
  )
  for (let i = 0; i < 10; i++) {
    Line.last.breaks()
    jest.advanceTimersByTime(60_000)
  }
  expect(await done).toBe("failed")
  expect(Line.all).toHaveLength(5)
})

test("what came before an error is still heard", async () => {
  const done = starts("Hello").then(
    () => "read",
    () => "failed",
  )
  Line.last.sentence(1)
  Line.last.says({ type: "error", code: "failed" })
  expect(speaking()).toBe(true)
  Player.last.ends()
  expect(await done).toBe("failed")
})

test("a browser that plays nothing ends the work", async () => {
  Player.refuses = true
  const done = starts("Hello")
  Line.last.sentence(1)
  await done
  expect(Line.last.readyState).toBe(3)
})

test("messages of another form are nothing", () => {
  for (const raw of ["", "null", "[]", '{"type":"sentence","n":1,"mime":"text/html"}', '{"type":"other"}'])
    expect(parseSpoken(raw)).toBeNull()
})
