import { expect, test } from "bun:test"
import type { ChatFile } from "../api/api.gen"
import { createElement } from "react"
import { renderToStaticMarkup } from "react-dom/server"
import {
  type Attachments,
  attachmentUrl,
  MAX_FILE_BYTES,
  uploadAttachment,
  uploadQueue,
  useAttachments,
} from "./attachments"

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

const queued = async (queue: File[], room: number, stop = new AbortController()) => {
  const [done, started, failed]: [string[], string[], string[]] = [[], [], []]
  const post = (url: string) => {
    const name = new URLSearchParams(url.split("?")[1]).get("name") ?? ""
    if (name === "stop") stop.abort()
    if (stop.signal.aborted) return Promise.reject(new DOMException("aborted", "AbortError"))
    if (name === "first") queue.push(new File(["x"], "later"))
    return name.startsWith("bad") ? full() : Promise.resolve(Response.json({ id: name }))
  }
  await uploadQueue(
    queue,
    stop.signal,
    {
      hasRoom: () => done.length < room,
      onStart: (name) => started.push(name),
      onDone: (f: ChatFile) => done.push(f.id),
      onFailed: (text) => failed.push(text),
    },
    post,
  )
  return { done, started, failed: failed.at(-1), left: queue.length }
}
const named = (...names: string[]) => names.map((n) => new File(["x"], n))

test("a file that fails is named and the others still go up", async () => {
  const got = await queued(named("bad1", "good", "bad2", "last"), 10)
  expect(got.done).toEqual(["good", "last"])
  expect(got.failed).toContain("bad1")
  expect(got.failed).toContain("bad2")
})

test("a file picked while another goes up waits for its turn", async () => {
  expect((await queued(named("first", "second"), 10)).done).toEqual(["first", "second", "later"])
})

test("files above the limit and those after a cancel are left out", async () => {
  const over = await queued(named("a", "b", "c", "d"), 2)
  expect([over.done, over.started, over.left]).toEqual([["a", "b"], ["a", "b"], 0])
  expect(over.failed).toContain("10")
  const cancelled = await queued(named("a", "stop", "c"), 10)
  expect([cancelled.done, cancelled.failed, cancelled.left]).toEqual([["a"], undefined, 0])
})

const opened = (chat: string): Attachments => {
  let got: Attachments | undefined
  const Probe = () => {
    got = useAttachments(chat, () => undefined)
    return null
  }
  renderToStaticMarkup(createElement(Probe))
  if (!got) throw new Error("not drawn")
  return got
}
const kept = (id: string): ChatFile => ({ id, name: "a.txt", type: "text/plain", kind: "text", size: 1 })

test("the files that wait in a deleted chat go from the panel and the server, those of another chat stay", () => {
  const asked: string[] = []
  const real = globalThis.fetch
  globalThis.fetch = Object.assign(
    (url: string | URL | Request, init?: RequestInit) => {
      asked.push(`${init?.method} ${url instanceof Request ? url.url : url}`)
      return Promise.resolve(new Response(null, { status: 204 }))
    },
    { preconnect: real.preconnect },
  )
  try {
    opened("chat_gone").put([kept("att_1"), kept("att_2")])
    opened("chat_kept").put([kept("att_3")])
    opened("chat_gone").clear()
  } finally {
    globalThis.fetch = real
  }
  expect(opened("chat_gone").files).toEqual([])
  expect(opened("chat_kept").files.map((f) => f.id)).toEqual(["att_3"])
  expect(asked).toEqual(["DELETE /api/v1/agent/files/att_1", "DELETE /api/v1/agent/files/att_2"])
})
