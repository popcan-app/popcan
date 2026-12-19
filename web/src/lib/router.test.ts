import { expect, test } from "bun:test"
import { match, ownPath } from "./router"

test("match", () => {
  expect(match("/inbox", "/inbox")?.params).toEqual({})
  expect(match("/tasks/:id", "/tasks/d%201")?.params).toEqual({ id: "d 1" })
  expect(match("/tasks/:id", "/tasks")).toBeNull()
  expect(match("/files/*", "/files/a/b")?.params).toEqual({ "*": "a/b" })
  expect(match("/files/*", "/files")?.params).toEqual({ "*": "" })
  expect(match("/x", "/x?q=1")?.query.get("q")).toBe("1")
  expect(match("/", "/")?.params).toEqual({})
})

test("only plain clicks on links of the panel stay in it", () => {
  const click = { button: 0, metaKey: false, ctrlKey: false, shiftKey: false, altKey: false, defaultPrevented: false }
  const home = "https://phone.example"
  expect(ownPath(click, `${home}/agent/7?a=1`, "", home)).toBe("/agent/7?a=1")
  expect(ownPath({ ...click, metaKey: true }, `${home}/agent`, "", home)).toBeUndefined()
  expect(ownPath({ ...click, button: 1 }, `${home}/agent`, "", home)).toBeUndefined()
  expect(ownPath(click, `${home}/agent`, "_blank", home)).toBeUndefined()
  expect(ownPath(click, "https://other.example/agent", "", home)).toBeUndefined()
  expect(ownPath(click, `${home}/api/v1/files`, "", home)).toBeUndefined()
  expect(ownPath(click, "javascript:alert(1)", "", home)).toBeUndefined()
  expect(ownPath(click, "", "", home)).toBeUndefined()
  expect(ownPath(click, `${home}/docs?p=1#usage`, "", home, "/docs?p=1")).toBeUndefined()
  expect(ownPath(click, `${home}/docs#usage`, "", home, "/inbox")).toBe("/docs")
})

test("a broken address is no page instead of an error", () => {
  expect(match("/apps/:app", "/apps/%E0%A4%A")).toBeNull()
  expect(match("/files/*", "/files/a/%")).toBeNull()
})
