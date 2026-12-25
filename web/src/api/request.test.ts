import { afterEach, expect, test } from "bun:test"
import { ApiError, onRefused, request } from "./request"

const realFetch = globalThis.fetch
afterEach(() => {
  globalThis.fetch = realFetch
})

async function failure(body: string, status = 422): Promise<ApiError> {
  globalThis.fetch = Object.assign(() => Promise.resolve(new Response(body, { status })), {
    preconnect: realFetch.preconnect,
  })
  try {
    await request("PUT", "/api/v1/network/rules", undefined, {})
  } catch (e) {
    if (e instanceof ApiError) return e
  }
  throw new Error("no ApiError")
}

test("a 422 keeps the fields the server names", async () => {
  const e = await failure(
    JSON.stringify({
      detail: "invalid rules",
      errors: [{ location: "body.rules[2].conditions[0].value", message: "invalid value for net", value: "x" }],
    }),
  )
  expect(e.message).toBe("invalid rules")
  expect(e.errors).toEqual([{ location: "body.rules[2].conditions[0].value", message: "invalid value for net" }])
})

test("a malformed error list never breaks the error itself", async () => {
  expect((await failure(JSON.stringify({ detail: "x", errors: "no" }))).errors).toEqual([])
  expect((await failure(JSON.stringify({ detail: "x", errors: [null, 1, { message: "m" }] }))).errors).toEqual([
    { location: "", message: "m" },
  ])
  expect((await failure("not json", 500)).errors).toEqual([])
})

test("a failed request keeps the problem body", async () => {
  const body = { detail: "does not compile", problems: [{ id: "p1" }] }
  expect((await failure(JSON.stringify(body))).body).toEqual(body)
  expect((await failure("null", 502)).status).toBe(502)
})

test("only an answer that refuses the sign-in is heard, and not after listening stopped", async () => {
  let heard = 0
  const stop = onRefused(() => heard++)
  expect((await failure("{}", 401)).status).toBe(401)
  expect(heard).toBe(1)
  await failure("{}", 403)
  await failure("{}", 500)
  expect(heard).toBe(1)
  stop()
  await failure("{}", 401)
  expect(heard).toBe(1)
})

function counted(): { sent: string[]; answer: (status?: number) => void } {
  const sent: string[] = []
  const waiting: ((r: Response) => void)[] = []
  globalThis.fetch = Object.assign(
    (url: string, init?: RequestInit) => {
      sent.push(`${init?.method} ${url}`)
      return new Promise<Response>((done) => waiting.push(done))
    },
    { preconnect: realFetch.preconnect },
  ) as typeof fetch
  return {
    sent,
    answer: (status = 200) => {
      for (const done of waiting.splice(0)) done(new Response(JSON.stringify({ id: sent.length }), { status }))
    },
  }
}

const post = (path: string, body: unknown = { name: "a" }) => request("POST", path, undefined, body)

test("the same form sent twice makes one thing", async () => {
  const f = counted()
  const both = [post("/api/v1/twice"), post("/api/v1/twice")]
  f.answer()
  expect(await Promise.all(both)).toEqual([{ id: 1 }, { id: 1 }])
  expect(await post("/api/v1/twice")).toEqual({ id: 1 })
  expect(f.sent).toEqual(["POST /api/v1/twice"])
})

test("the same words a moment later are a request of their own", async () => {
  const f = counted()
  const first = post("/api/v1/later")
  f.answer()
  await first
  await Bun.sleep(550)
  const second = post("/api/v1/later")
  f.answer()
  expect(await second).toEqual({ id: 2 })
})

test("other words, a change between them and a failure make a request of their own", async () => {
  const f = counted()
  const first = [post("/api/v1/own"), post("/api/v1/own", { name: "b" }), post("/api/v1/own")]
  const change = request("PUT", "/api/v1/setting", undefined, {})
  const after = post("/api/v1/own")
  expect(f.sent).toHaveLength(5)
  const ends = Promise.allSettled([...first, change, after])
  f.answer(500)
  expect((await ends).map((e) => e.status)).toEqual(Array.from({ length: 5 }, () => "rejected"))
  const again = post("/api/v1/own")
  f.answer()
  expect(await again).toEqual({ id: 6 })
})

test("each press on the phone and on a widget counts", () => {
  const f = counted()
  for (const path of [
    "/api/v1/device/displays/0/key",
    "/api/v1/device/notifications/n1/action",
    "/api/v1/device/text",
    "/api/v1/widgets/w1/tap",
  ])
    for (let i = 0; i < 2; i++) void post(path)
  expect(f.sent).toHaveLength(8)
})
