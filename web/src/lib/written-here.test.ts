import { expect, test } from "bun:test"
import type { ChatItem } from "../api/api.gen"
import { answered, answering, repliesHere, takesBack, writes } from "./written-here"

let n = 0
const item = (role: ChatItem["role"], text: string, more: Partial<ChatItem> = {}): ChatItem => ({
  id: `m${++n}`,
  at: n,
  role,
  text,
  ...more,
})
const chat = () => `chat_${++n}`
const reads = (id: string, items: readonly ChatItem[]) => repliesHere(id, items, items.at(-1)?.id)

test("a reply to a message of this tab is read, one to another tab is not", () => {
  const id = chat()
  writes(id, "Where is my\nparcel?")
  const items = [item("you", "Where is my parcel?"), item("agent", "On its way.")]
  expect(reads(id, items)).toBe(true)
  items.push(item("agent", "It comes at noon."))
  expect(reads(id, items)).toBe(true)
  items.push(item("you", "And the letter?"), item("agent", "Not yet."))
  expect(reads(id, items)).toBe(false)
  writes(id, "Thanks")
  expect(reads(id, items)).toBe(false)
  items.push(item("you", "Thanks"), item("agent", "Gladly."))
  expect(reads(id, items)).toBe(true)
})

test("a message that waits is not taken for the one another tab sent before it", () => {
  const id = chat()
  const items = [item("you", "go on"), item("agent", "Done.")]
  expect(reads(id, items)).toBe(false)
  writes(id, "go on")
  expect(reads(id, items)).toBe(false)
  items.push(item("you", "stop there"), item("agent", "Stopped."))
  expect(reads(id, items)).toBe(false)
  items.push(item("you", "go on"), item("agent", "Going on."))
  expect(reads(id, items)).toBe(true)
})

test("a message taken back or not sent counts no more", () => {
  const id = chat()
  writes(id, "hello")
  takesBack(id)
  expect(reads(id, [item("you", "hello"), item("agent", "Hi.")])).toBe(false)
})

test("a message with a secret comes back with it hidden", () => {
  const id = chat()
  writes(id, "the word is example-word-1")
  expect(reads(id, [item("you", "the word is [secret]"), item("agent", "Noted.")])).toBe(true)
})

test("an answer to a question counts for the tab it was given in", () => {
  const typed = chat()
  const pressed = chat()
  const elsewhere = chat()
  for (const id of [typed, pressed, elsewhere]) writes(id, "book a table")
  const items = [item("you", "book a table"), item("agent", "When?")]
  for (const id of [typed, pressed, elsewhere]) expect(reads(id, items)).toBe(true)
  answering(typed)
  items.push(item("you", "At eight", { question: "When?" }), item("agent", "Booked."))
  answered(pressed)
  expect(reads(typed, items)).toBe(true)
  expect(reads(pressed, items)).toBe(true)
  expect(reads(elsewhere, items)).toBe(false)
})

test("nothing is read before an answer is there, nor in a chat of a client", () => {
  const id = chat()
  writes(id, "hello")
  expect(repliesHere(id, [item("you", "hello")], undefined)).toBe(false)
  expect(reads(id, [item("client", "hello"), item("agent", "Hi.")])).toBe(false)
})
