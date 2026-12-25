import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import type { ChatItem, ChatView } from "../api/api.gen"
import { chatReader, mergeChat, messageKeeper, toMessage, withWriting } from "./agent-model"
import { ChatLog, chatImagePath, ToolImages } from "./chat-log"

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
  expect((ChatLog as unknown as { $$typeof: symbol }).$$typeof).toBe(Symbol.for("react.memo"))
  expect((ChatLog as unknown as { compare: unknown }).compare).toBeNull()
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

const log = (items: ChatItem[] | undefined, writing?: string) =>
  renderToStaticMarkup(
    <ChatLog chat="a" items={items} writing={writing} running={false} youLabel={undefined} agentLabel="Agent" />,
  )

test("the log draws the messages of its chat and an empty one without", () => {
  expect(log([say("1.0", "Hello there")])).toContain("Hello there")
  expect(log(undefined)).not.toContain("Hello there")
})

test("a text that is still written stands last, and screen readers wait for its end", () => {
  const html = log([say("1.0", "Hello there")], "Half an ans")
  expect(html.indexOf("Half an ans")).toBeGreaterThan(html.indexOf("Hello there"))
  expect(html).toContain('aria-busy="true"')
  expect(log([say("1.0", "Hello there")])).not.toContain("aria-busy")
})

test("a new message or piece draws no other message again", () => {
  const drawn: string[] = []
  const draw = messageKeeper((it) => {
    drawn.push(it.id)
    return toMessage(it, String, "")
  })
  const held = view("a", 0, 11, [say("9.0", "one"), say("11.0", "two"), call("11.1", "running")])
  const first = draw(held.items)
  const got = mergeChat(held, view("a", 11, 13, [say("11.0", "two"), call("11.1", "ok"), say("12.0", "three")]))
  const second = draw(got.items)
  expect(drawn).toEqual(["9.0", "11.0", "11.1", "11.1", "12.0"])
  expect([second[0] === first[0], second[1] === first[1]]).toEqual([true, true])
  expect(withWriting(second, "Half")[1]).toBe(second[1] as (typeof second)[number])
  expect(withWriting(second, undefined)).toBe(second)
})

test("the text that is written comes with each answer and goes with the one that holds the message", () => {
  const held = view("a", 0, 10, [say("9.0", "one")])
  const during = mergeChat(held, { ...view("a", 10, 10, []), writing: "Half" })
  expect([during.writing, during.items === held.items]).toEqual(["Half", true])
  const after = mergeChat(during, view("a", 10, 11, [say("10.0", "Half and half")]))
  expect([after.writing, after.items.length]).toEqual([undefined, 2])
})

test("the files of a message stand inside it, a picture as a picture", () => {
  const items: ChatItem[] = [
    {
      id: "1.0",
      role: "you",
      text: "Look",
      at: 1,
      files: [
        { id: "att_1", name: "shelf.png", type: "image/png", kind: "picture", size: 2048 },
        { id: "att_2", name: "<b>list.pdf", type: "application/pdf", kind: "other", size: 2048 },
      ],
    },
    say("2.0", "I looked"),
    { id: "3.0", role: "client", text: "And this", at: 1, files: [] },
  ]
  const messages = renderToStaticMarkup(
    <ChatLog chat="chat_1" items={items} running={false} youLabel={undefined} agentLabel="Agent" />,
  ).split('data-slot="chat-message"')
  expect(messages).toHaveLength(4)
  expect(messages[1]).toContain('src="/api/v1/agent/chats/chat_1/files/att_1?picture=true"')
  expect(messages[1]).toContain('href="/api/v1/agent/chats/chat_1/files/att_2"')
  expect(messages[1]).toContain("&lt;b&gt;list.pdf")
  expect(messages[2]).toContain("I looked")
  expect(messages.map((m) => m.includes("chat-message-footer"))).toEqual([false, true, false, false])
  expect([messages[0], messages[2], messages[3]].join("")).not.toContain("/files/")
})
