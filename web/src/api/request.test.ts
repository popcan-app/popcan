import { afterAll, afterEach, expect, spyOn, test } from "bun:test"
import { ApiError, request } from "./request"

const fetched = spyOn(globalThis, "fetch")
afterEach(() => fetched.mockReset())
afterAll(() => fetched.mockRestore())

async function failure(res: Response): Promise<ApiError> {
  fetched.mockResolvedValueOnce(res)
  const err = await request("GET", "/x", undefined, undefined).catch((e: unknown) => e)
  if (!(err instanceof ApiError)) throw new Error("not an ApiError")
  return err
}

test("a failed request keeps the problem body", async () => {
  const body = { detail: "does not compile", problems: [{ id: "p1" }] }
  const err = await failure(Response.json(body, { status: 422 }))
  expect(err.status).toBe(422)
  expect(err.message).toBe("does not compile")
  expect(err.body).toEqual(body)
})

test("a body that is no JSON object falls back to the status text", async () => {
  for (const text of ["<html>", "null"]) {
    const err = await failure(new Response(text, { status: 502, statusText: "Bad Gateway" }))
    expect(err.message).toBe("Bad Gateway")
  }
})
