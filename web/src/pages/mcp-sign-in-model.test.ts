import { expect, test } from "bun:test"
import { ApiError } from "../api/request"
import { answerOf, confirmKey, mayOpen, problemKey, returnsHere } from "./mcp-sign-in-model"

const at = (raw: string) => returnsHere(new URL(raw))
const err = (code: unknown) => new ApiError(409, "words", [], { code })

test("reads what the provider sent back, without its own words", () => {
  expect(answerOf("?state=s&code=c&iss=https%3A%2F%2Fauth.example")).toEqual({
    state: "s",
    code: "c",
    error: undefined,
    iss: "https://auth.example",
  })
  expect(answerOf("?state=s&error=access_denied&error_description=call+this+number")).toEqual({
    state: "s",
    code: undefined,
    error: "access_denied",
    iss: undefined,
  })
  for (const bad of [
    "",
    "?code=c",
    "?state=s",
    "?state=a&state=b&code=c",
    "?state=s&code=c&iss=a&iss=b",
    "?state=s&code=c&iss=",
    `?state=s&code=c&iss=${"a".repeat(2049)}`,
  ])
    expect(answerOf(bad)).toBeUndefined()
})

test("knows the addresses providers send the owner back to", () => {
  for (const ok of ["https://panel.example", "http://localhost:8080", "http://127.0.0.1:9000", "http://[::1]:9000"])
    expect(at(ok)).toBe(true)
  for (const bad of ["http://192.0.2.5:8080", "http://localhost.evil.example", "http://panel.example"])
    expect(at(bad)).toBe(false)
})

test("opens only web pages", () => {
  expect(mayOpen("https://auth.example/authorize?x=1")).toBe(true)
  for (const bad of ["javascript:alert(1)", "data:text/html,x", "intent://x", "/agent", ""])
    expect(mayOpen(bad)).toBe(false)
})

test("names a problem by its code only", () => {
  expect(problemKey(err("mix-up"))).toBe("agentp.mcpServers.oauth.problem.mixUp")
  expect(problemKey(err("reach"))).toBe("agentp.mcpServers.failure.reach")
  for (const other of ["toString", "new", 7, undefined]) expect(problemKey(err(other))).toBeUndefined()
  expect(problemKey(new Error("x"))).toBeUndefined()
})

test("says when a client secret goes to the provider too", () => {
  expect(confirmKey({ hasSecret: true })).toBe("agentp.mcpServers.oauth.confirm.withSecret")
  expect(confirmKey({})).toBe("agentp.mcpServers.oauth.confirm.text")
})
