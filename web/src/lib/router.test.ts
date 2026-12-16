import { expect, test } from "bun:test"
import { match } from "./router"

test("match", () => {
  expect(match("/devices", "/devices")?.params).toEqual({})
  expect(match("/tasks/:id", "/tasks/d%201")?.params).toEqual({ id: "d 1" })
  expect(match("/tasks/:id", "/tasks")).toBeNull()
  expect(match("/files/*", "/files/a/b")?.params).toEqual({ "*": "a/b" })
  expect(match("/files/*", "/files")?.params).toEqual({ "*": "" })
  expect(match("/x", "/x?q=1")?.query.get("q")).toBe("1")
  expect(match("/", "/")?.params).toEqual({})
})
