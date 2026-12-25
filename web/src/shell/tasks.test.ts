import { expect, test } from "bun:test"
import { recentLook } from "./tasks"

test("a run in the queue and a stopped one say so in words", () => {
  expect(recentLook("live")).toEqual({ state: "live" })
  expect(recentLook("queued")).toEqual({ state: "waiting", waitingLabel: "In the queue" })
  expect(recentLook("stopped")).toEqual({ state: "done", doneLabel: "Stopped" })
})
