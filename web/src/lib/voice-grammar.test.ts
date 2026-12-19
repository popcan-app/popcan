import { expect, test } from "bun:test"
import {
  codeOf,
  grammarOf,
  match,
  normalize,
  numberOf,
  personal,
  phonetic,
  similarity,
  type Phrase,
  type Prefix,
  type Screen,
} from "./voice-grammar"

const english: Record<Phrase | Prefix, string> = {
  stop: "stop | stop listening | cancel",
  sleep: "go to sleep | sleep",
  wake: "wake up",
  back: "go back | back",
  home: "go home | home",
  recents: "recents | recent apps",
  notifications: "notifications | show notifications",
  scrollUp: "scroll up",
  scrollDown: "scroll down",
  showNumbers: "show numbers",
  hideNumbers: "hide numbers",
  showGrid: "show grid",
  hideGrid: "hide grid",
  moreSquares: "more squares",
  fewerSquares: "fewer squares",
  deleteWord: "delete word | delete that",
  newLine: "new line",
  send: "send | send it",
  fillCode: "fill code | enter the code",
  recognize: "recognize screen",
  reader: "reader | read page",
  tap: "tap | click | press | open",
  longPress: "long press | press and hold",
  type: "type | write",
  confirm: "confirm | allow",
  deny: "deny | refuse",
  assist: "assist | help me",
}

const g = grammarOf({
  phrase: (p) => english[p],
  prefix: (p) => english[p],
  numbers:
    "zero, one | won, two | to | too, three, four | for, five, six, seven, eight | ate, nine, ten, eleven, twelve, thirteen, fourteen, fifteen, sixteen, seventeen, eighteen, nineteen",
  tens: ",, twenty, thirty, forty, fifty, sixty, seventy, eighty, ninety",
})

const screen: Screen = {
  grid: false,
  targets: [
    { id: "a", name: "Send" },
    { id: "b", name: "Search messages" },
    { id: "c", name: "New chat" },
    { id: "d", name: "Settings" },
  ],
}

test("speech models' punctuation and case do not matter", () => {
  expect(normalize("  Go back. ")).toBe("go back")
  expect(normalize("Café, déjà-vu!")).toBe("cafe deja vu")
  expect(match("Go back.", g, screen)).toEqual({ kind: "back" })
  expect(match("HOME", g, screen)).toEqual({ kind: "home" })
  expect(match("Scroll down!", g, screen)).toEqual({ kind: "scrollDown" })
})

test("stop wins over everything", () => {
  expect(match("Stop.", g, screen)).toEqual({ kind: "stop" })
  expect(match("stop listening", g, screen)).toEqual({ kind: "stop" })
})

test("a near miss of a fixed phrase still fits, a different phrase does not", () => {
  expect(match("go bak", g, screen)).toEqual({ kind: "back" })
  expect(match("scrawl down", g, screen)).toEqual({ kind: "scrollDown" })
  expect(match("show numbers please now", g, screen)).toEqual({ kind: "none" })
  expect(match("what's the weather", g, screen)).toEqual({ kind: "none" })
})

test("numbers in digits and words", () => {
  expect(numberOf("7", g)).toBe(7)
  expect(numberOf("seven", g)).toBe(7)
  expect(numberOf("twenty one", g)).toBe(21)
  expect(numberOf("twenty-one", g)).toBe(21)
  expect(numberOf("forty", g)).toBe(40)
  expect(numberOf("for", g)).toBe(4)
  expect(numberOf("twenty twenty", g)).toBeUndefined()
  expect(numberOf("many", g)).toBeUndefined()
  expect(match("tap 7", g, screen)).toEqual({ kind: "tapNumber", number: 7, long: false })
  expect(match("Tap seven.", g, screen)).toEqual({ kind: "tapNumber", number: 7, long: false })
  expect(match("long press 3", g, screen)).toEqual({ kind: "tapNumber", number: 3, long: true })
  expect(match("press and hold twelve", g, screen)).toEqual({ kind: "tapNumber", number: 12, long: true })
  expect(match("12", g, screen)).toEqual({ kind: "tapNumber", number: 12, long: false })
})

test("a bare number picks a square while the grid shows", () => {
  expect(match("five", g, { ...screen, grid: true })).toEqual({ kind: "gridCell", cell: 5 })
  expect(match("more squares", g, { ...screen, grid: true })).toEqual({ kind: "moreSquares" })
})

test("tap a name on the screen", () => {
  expect(match("tap send", g, screen)).toEqual({ kind: "tapName", id: "a", name: "Send", long: false })
  expect(match("click settings", g, screen)).toEqual({ kind: "tapName", id: "d", name: "Settings", long: false })
  expect(match("open search messages", g, screen)).toEqual({
    kind: "tapName",
    id: "b",
    name: "Search messages",
    long: false,
  })
  expect(match("tap search massages", g, screen)).toEqual({
    kind: "tapName",
    id: "b",
    name: "Search messages",
    long: false,
  })
  expect(match("tap the moon", g, screen)).toEqual({ kind: "none" })
  expect(match("long press new chat", g, screen)).toEqual({ kind: "tapName", id: "c", name: "New chat", long: true })
})

test("two names alike are not guessed between", () => {
  const twins: Screen = {
    grid: false,
    targets: [
      { id: "x", name: "Reply" },
      { id: "y", name: "Reply" },
    ],
  }
  expect(match("tap reply", g, twins)).toEqual({ kind: "ambiguous", ids: ["x", "y"], long: false })
})

test("dictation keeps what was said after the prefix", () => {
  expect(match("Type: I'm late, sorry.", g, screen)).toEqual({ kind: "type", text: "I'm late, sorry." })
  expect(match("write hello", g, screen)).toEqual({ kind: "type", text: "hello" })
  expect(match("delete word", g, screen)).toEqual({ kind: "deleteWord" })
  expect(match("New line.", g, screen)).toEqual({ kind: "newLine" })
  expect(match("send it", g, screen)).toEqual({ kind: "send" })
})

test("sound alike", () => {
  expect(phonetic("next")).toBe(phonetic("nekst"))
  expect(phonetic("12")).toBe("12")
  expect(similarity("send", "send")).toBe(1)
  expect(similarity("send", "")).toBe(0)
  expect(similarity("scroll down", "scrawl down")).toBeGreaterThan(0.8)
})

test("a hundred phrases take far less than the budget", () => {
  const big: Screen = {
    grid: false,
    targets: Array.from({ length: 300 }, (_, i) => ({ id: String(i), name: `Item number ${i}` })),
  }
  const start = performance.now()
  for (let i = 0; i < 100; i++) match("tap item number 250", g, big)
  expect((performance.now() - start) / 100).toBeLessThan(50)
})

test("an approval is confirmed only by its two digits after the fixed word", () => {
  expect(match("confirm 4 2", g, screen)).toEqual({ kind: "confirm", code: "42", allow: true })
  expect(match("Confirm four two.", g, screen)).toEqual({ kind: "confirm", code: "42", allow: true })
  expect(match("deny forty two", g, screen)).toEqual({ kind: "confirm", code: "42", allow: false })
  expect(match("confirm it", g, screen)).toEqual({ kind: "none" })
  expect(match("confirm 4 0", g, screen)).toEqual({ kind: "none" })
  expect(codeOf("9 9", g)).toBe("99")
  expect(codeOf("ten", g)).toBeUndefined()
  expect(codeOf("1 2 3", g)).toBeUndefined()
})

test("assist takes the goal as it was said", () => {
  expect(match("Help me book a table for two", g, screen)).toEqual({ kind: "assist", goal: "book a table for two" })
})

test("the new fixed commands are commands", () => {
  expect(match("fill code", g, screen)).toEqual({ kind: "fillCode" })
  expect(match("recognize screen", g, screen)).toEqual({ kind: "recognize" })
  expect(match("read page", g, screen)).toEqual({ kind: "reader" })
})

test("an app's own voice command wins over a name on the screen, never over stop", () => {
  const own: Screen = { ...screen, commands: ["fire", "jump"] }
  expect(match("fire", g, own)).toEqual({ kind: "appCommand", index: 0 })
  expect(match("Jump!", g, own)).toEqual({ kind: "appCommand", index: 1 })
  expect(match("stop", g, { ...screen, commands: ["stop"] })).toEqual({ kind: "stop" })
})

test("the owner's own phrases stand for what they mean", () => {
  const mine = [
    { said: "gow bak", means: "go back" },
    { said: "nex", means: "scroll down" },
  ]
  expect(personal("Gow bak", mine)).toBe("go back")
  expect(personal("nex", mine)).toBe("scroll down")
  expect(personal("open the door", mine)).toBe("open the door")
  expect(match(personal("gow bak", mine), g, screen)).toEqual({ kind: "back" })
})
