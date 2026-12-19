import { expect, test } from "bun:test"
import { ApiError } from "../api/request"
import { addCaption, MAX_LINES, parseCaptions, reconnectIn, sayProblem } from "./phone-captions"

test("captions are read from the socket", () => {
  expect(parseCaptions(`{"type":"ready","rate":16000}`, false)).toEqual({ type: "ready" })
  expect(parseCaptions(`{"type":"speech"}`, true)).toEqual({ type: "speech" })
  expect(parseCaptions(`{"type":"transcript","id":1,"text":"  the bus is late "}`, true)).toEqual({
    type: "caption",
    text: "the bus is late",
  })
  expect(parseCaptions(`{"type":"transcript","id":1,"text":"hi","app":" Notes "}`, true)).toEqual({
    type: "caption",
    text: "hi",
    app: "Notes",
  })
  expect(parseCaptions(`{"type":"transcript","id":1,"text":"  "}`, true)).toBeNull()
  expect(parseCaptions(new ArrayBuffer(2), true)).toBeNull()
  expect(parseCaptions("{", true)).toBeNull()
})

test("an error before ready ends the stream, after it only a phrase", () => {
  expect(parseCaptions(`{"type":"error","code":"off"}`, false)).toEqual({ type: "problem", problem: "off", ends: true })
  expect(parseCaptions(`{"type":"error","code":"busy"}`, false)).toEqual({
    type: "problem",
    problem: "busy",
    ends: false,
  })
  expect(parseCaptions(`{"type":"error","code":"ended"}`, false)).toEqual({
    type: "problem",
    problem: "failed",
    ends: false,
  })
  expect(parseCaptions(`{"type":"error","id":2,"code":"busy"}`, true)).toEqual({
    type: "problem",
    problem: "slow",
    ends: false,
  })
  expect(parseCaptions(`{"type":"error","id":2,"code":"cloud"}`, true)).toEqual({
    type: "problem",
    problem: "cloud",
    ends: false,
  })
})

test("the history keeps the newest lines", () => {
  let lines = addCaption([], "one", 1, "a")
  expect(lines).toEqual([{ id: "a", text: "one", at: 1 }])
  for (let i = 0; i < MAX_LINES + 5; i++) lines = addCaption(lines, `l${i}`, i, `k${i}`)
  expect(lines).toHaveLength(MAX_LINES)
  expect(lines.at(-1)?.text).toBe(`l${MAX_LINES + 4}`)
  expect(addCaption([], "two", 2, "b", "Notes")).toEqual([{ id: "b", text: "two", at: 2, app: "Notes" }])
})

test("reconnecting waits longer each time, up to half a minute", () => {
  expect(reconnectIn(0)).toBe(1000)
  expect(reconnectIn(3)).toBe(8000)
  expect(reconnectIn(20)).toBe(30_000)
})

test("a failed say is explained by its code", () => {
  expect(sayProblem(new ApiError(409, "x", [], { code: "cloud" }))).toBe("cloud")
  expect(sayProblem(new ApiError(409, "x", [], { code: "busy" }))).toBe("busy")
  expect(sayProblem(new ApiError(502, "x"))).toBe("failed")
  expect(sayProblem(new Error("x"))).toBe("failed")
})
