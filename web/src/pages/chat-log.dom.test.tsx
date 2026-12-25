import { afterEach, expect, test } from "bun:test"
import type { ChatItem } from "../api/api.gen"
import { click, mount, until, type Mounted } from "../testing/dom"
import { ChatLog } from "./chat-log"

const items = Array.from({ length: 201 }, (_, n): ChatItem => ({
  id: `${n}.0`,
  role: "you",
  text: "Go on",
  at: 1,
  ...(n === 0 ? { files: [{ id: "att_1", name: "a.pdf", type: "application/pdf", kind: "other", size: 1 }] } : {}),
}))

const find = (selector: string) => () => document.querySelector(selector)
const file = find('a[href="/api/v1/agent/chats/chat_1/files/att_1"]')

let app: Mounted | undefined
afterEach(() => app?.unmount())

test("the files of an early message of a long chat are reached through the earlier messages", async () => {
  app = mount(<ChatLog chat="chat_1" items={items} running={false} youLabel={undefined} agentLabel="Agent" />)
  const earlier = await until(find('[data-slot="chat-thread-earlier"]'), "the way to earlier messages")
  expect(file()).toBeNull()
  await click(earlier)
  expect(file()).not.toBeNull()
  expect(earlier.isConnected).toBe(false)
})
