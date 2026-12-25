import { expect, test } from "bun:test"
import { ApiError } from "../../api/request"
import { deviceFailure, settingsPath, afterReply } from "./inbox-model"
import { settingsPageOf } from "../settings/map"

test("the settings button opens a page the settings have", () => {
  expect(settingsPageOf(settingsPath.slice("/settings/".length))).toBe("notifications")
})

test("deviceFailure tells a notification gone from the device from an action it dropped", () => {
  const cases: [Parameters<typeof deviceFailure>[0], unknown, ReturnType<typeof deviceFailure>][] = [
    ["notification", new ApiError(410, "gone"), "gone"],
    ["notification", new ApiError(409, "conflict"), "noAction"],
    ["notification", new ApiError(503, "unavailable"), undefined],
    ["notification", new Error("network"), undefined],
    ["approval", new ApiError(409, "not pending"), undefined],
  ]
  for (const [kind, e, want] of cases) expect(deviceFailure(kind, e)).toBe(want)
})

test("a reply that went leaves the box, words typed meanwhile stay", () => {
  expect(afterReply(" on my way ", "on my way")).toBe("")
  expect(afterReply("on my way, wait", "on my way")).toBe("on my way, wait")
})
