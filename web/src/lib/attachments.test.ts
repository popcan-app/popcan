import { expect, test } from "bun:test"
import { attachmentUrl, MAX_FILE_BYTES, uploadAttachment } from "./attachments"

const { signal } = new AbortController()
const full = () => Promise.resolve(Response.json({ detail: "no space" }, { status: 507 }))

test("a file goes up as its bytes, under its name", async () => {
  const asked: [string, RequestInit][] = []
  const file = new File(["x"], "a & b.txt")
  const got = await uploadAttachment(file, signal, (url, init) => {
    asked.push([url, init])
    return Promise.resolve(Response.json({ id: "att_1", name: "a & b.txt" }))
  })
  expect(got.id).toBe("att_1")
  expect(asked[0]?.[0]).toBe("/api/v1/agent/files?name=a+%26+b.txt")
  expect(asked[0]?.[1].body).toBe(file)
})

test("a refusal says why, and a file that is too large is not sent", async () => {
  expect(await uploadAttachment(new File(["x"], "a"), signal, full).catch((e: Error) => e.message)).toBe("no space")
  const large = { name: "a", size: MAX_FILE_BYTES + 1 } as File
  let sent = false
  const post = () => {
    sent = true
    return full()
  }
  expect(await uploadAttachment(large, signal, post).catch((e: Error) => e.message)).toContain("20 MB")
  expect(sent).toBe(false)
})

test("the address of a file names its chat", () => {
  expect(attachmentUrl("chat_1", "att_1")).toBe("/api/v1/agent/chats/chat_1/files/att_1")
  expect(attachmentUrl("chat_1", "a/b", true)).toBe("/api/v1/agent/chats/chat_1/files/a%2Fb?picture=true")
})
