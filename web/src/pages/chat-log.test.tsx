import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import type { ChatItem, ChatView } from "../api/api.gen"
import { chatReader, mergeChat } from "./agent-model"
import { ChatList, ChatLog, chatImagePath, ToolImages } from "./chat-log"

const say = (id: string, text: string): ChatItem => ({ id, role: "agent", text, at: 1 })
const call = (id: string, status: "running" | "ok", card = false): ChatItem => ({
  id,
  role: "tool",
  at: 1,
  tool: { name: "shot", status, ...(card ? { card: { name: "code", data: {} } } : {}) },
})
const view = (id: string, from: number, next: number, items: ChatItem[], display?: number): ChatView =>
  ({
    chat: { id, status: "idle" },
    from,
    next,
    items,
    pending: [],
    ...(display === undefined ? {} : { display }),
  }) as unknown as ChatView

test("an answer takes the place of what the chat has from there on", () => {
  const held = view("a", 0, 11, [say("9.0", "one"), say("11.0", "two"), call("11.1", "running")], 3)
  const got = mergeChat(held, view("a", 11, 13, [say("11.0", "two"), call("11.1", "ok"), say("12.0", "three")]))
  expect(got.items.map((i) => i.id)).toEqual(["9.0", "11.0", "11.1", "12.0"])
  expect(got.items[2]?.tool?.status).toBe("ok")
  expect(got.items[0]).toBe(held.items[0] as ChatItem)
  expect([got.next, got.display]).toEqual([13, 3])
})

test("the messages stay the same object while nothing in them changed, so they are not drawn again", () => {
  const held = view("a", 0, 11, [say("9.0", "one"), call("11.0", "running")])
  expect(mergeChat(held, view("a", 11, 11, [call("11.0", "running")])).items).toBe(held.items)
  const done = view("a", 0, 12, held.items)
  expect(mergeChat(done, view("a", 12, 12, [])).items).toBe(done.items)
  for (const part of [ChatLog, ChatList]) {
    expect((part as unknown as { $$typeof: symbol }).$$typeof).toBe(Symbol.for("react.memo"))
    expect((part as unknown as { compare: unknown }).compare).toBeNull()
  }
})

test("a whole answer and another chat replace everything", () => {
  const held = view("a", 0, 11, [say("9.0", "one")])
  const whole = view("a", 0, 3, [say("2.0", "back")])
  expect(mergeChat(held, whole)).toBe(whole)
  const other = view("b", 0, 3, [])
  expect(mergeChat(held, other)).toBe(other)
})

test("only the latest ten cards stay", () => {
  const cards = Array.from({ length: 10 }, (_, i) => call(`${i + 1}.0`, "ok", true))
  const got = mergeChat(
    view("a", 0, 11, cards),
    view("a", 11, 13, [call("11.0", "ok", true), call("12.0", "ok", true)]),
  )
  expect(got.items.map((i) => i.tool?.card !== undefined)).toEqual([
    false,
    false,
    ...Array.from({ length: 10 }, () => true),
  ])
  expect(cards[0]?.tool?.card).toBeDefined()
})

test("answers that come in another order lose nothing", async () => {
  const asked: { from?: number; answer: (v: ChatView) => void }[] = []
  const read = chatReader(({ from }) => new Promise((answer) => asked.push({ from, answer })))
  const first = read("a")
  asked[0]?.answer(view("a", 0, 10, [say("9.0", "one")]))
  await first
  const slow = read("a")
  const fast = read("a")
  asked[2]?.answer(view("a", 10, 12, [say("10.0", "two"), say("11.0", "three")]))
  expect((await fast).items).toHaveLength(3)
  const late = read("a")
  asked[1]?.answer(view("a", 10, 11, [say("10.0", "two")]))
  expect((await slow).items).toHaveLength(2)
  asked[3]?.answer(view("a", 12, 13, [say("12.0", "four")]))
  expect((await late).items.map((i) => i.id)).toEqual(["9.0", "10.0", "11.0", "12.0"])
  void read("a")
  void read("b")
  expect(asked.map((a) => a.from)).toEqual([undefined, 10, 10, 12, 13, undefined])
})

test("the images of a call are links with words, loaded when they are seen", () => {
  const html = renderToStaticMarkup(
    <ToolImages chat="chat/1" item="4.1" tool={{ name: "<b>shot</b>", status: "ok", images: 2 }} />,
  )
  expect(chatImagePath("chat/1", "4.1", 1)).toBe("/api/v1/agent/chats/chat%2F1/items/4.1/images/1")
  expect(html).toContain('src="/api/v1/agent/chats/chat%2F1/items/4.1/images/1"')
  expect(html).toContain("Image 2 of 2 from &lt;b&gt;shot&lt;/b&gt;")
  expect(html.match(/loading="lazy"/g)).toHaveLength(2)
})

const log = (items: ChatItem[] | undefined) =>
  renderToStaticMarkup(<ChatLog chat="a" items={items} running={false} youLabel={undefined} agentLabel="Agent" />)

test("the log draws the messages of its chat and an empty one without", () => {
  expect(log([say("1.0", "Hello there")])).toContain("Hello there")
  expect(log(undefined)).not.toContain("Hello there")
})
