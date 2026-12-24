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
