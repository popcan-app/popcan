import { expect, test } from "bun:test"
import { recordingText } from "./recording"

test("a call says how its recording stands", () => {
  expect(recordingText({ recording: "off", notice: "none" })).toBeUndefined()
  expect(recordingText({ recording: "off", notice: "played" })).toBeUndefined()
  expect(recordingText({ recording: "waiting", notice: "playing" })).toBe("callsp.dock.record.waiting")
  expect(recordingText({ recording: "on", notice: "playing" })).toBe("callsp.dock.record.playing")
  expect(recordingText({ recording: "on", notice: "played" })).toBe("callsp.dock.record.on")
  expect(recordingText({ recording: "paused", notice: "played" })).toBe("callsp.dock.record.paused")
  expect(recordingText({ recording: "on", notice: "failed" })).toBe("callsp.dock.record.failed")
})
