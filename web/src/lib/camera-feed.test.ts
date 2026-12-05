import { expect, test } from "bun:test"
import { feedPath, feedSize, FEED_WIDTH } from "./camera-feed"

test("feed frames are scaled down to a fixed width and keep their shape", () => {
  expect(feedSize(1280, 720)).toEqual({ width: FEED_WIDTH, height: 360 })
  expect(feedSize(320, 240)).toEqual({ width: 320, height: 240 })
  expect(feedSize(0, 720)).toBeUndefined()
  expect(feedSize(Number.NaN, 720)).toBeUndefined()
  expect(feedSize(100000, 1)).toEqual({ width: FEED_WIDTH, height: 1 })
})

test("feed path escapes the device and camera", () => {
  expect(feedPath("pixel", "back")).toBe("/api/v1/devices/pixel/camera/feed?camera=back")
  expect(feedPath("a/b", "x&y=1")).toBe("/api/v1/devices/a%2Fb/camera/feed?camera=x%26y%3D1")
})
