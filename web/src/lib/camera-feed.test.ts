import { afterEach, expect, test } from "bun:test"
import { feedPath, feedSize, FEED_WIDTH, startCameraFeed } from "./camera-feed"

test("feed frames are scaled down to a fixed width and keep their shape", () => {
  expect(feedSize(1280, 720)).toEqual({ width: FEED_WIDTH, height: 360 })
  expect(feedSize(320, 240)).toEqual({ width: 320, height: 240 })
  expect(feedSize(0, 720)).toBeUndefined()
  expect(feedSize(Number.NaN, 720)).toBeUndefined()
  expect(feedSize(100000, 1)).toEqual({ width: FEED_WIDTH, height: 1 })
})

test("feed path escapes the camera", () => {
  expect(feedPath("back")).toBe("/api/v1/device/camera/feed?camera=back")
  expect(feedPath("x&y=1")).toBe("/api/v1/device/camera/feed?camera=x%26y%3D1")
})

const media = Object.getOwnPropertyDescriptor(navigator, "mediaDevices")
afterEach(() => {
  if (media) Object.defineProperty(navigator, "mediaDevices", media)
  else Reflect.deleteProperty(navigator, "mediaDevices")
})

function camera(getUserMedia: () => Promise<unknown>) {
  Object.defineProperty(navigator, "mediaDevices", { configurable: true, value: { getUserMedia } })
  const seen: string[] = []
  return { seen, on: { live: () => seen.push("live"), end: (why: string) => seen.push(why) } }
}

test("a camera that opens after the page was left is turned off", async () => {
  const asked = Promise.withResolvers<unknown>()
  const c = camera(() => asked.promise)
  let stopped = 0
  const stop = startCameraFeed("back", c.on)
  stop()
  asked.resolve({ getTracks: () => [{ stop: () => stopped++ }] })
  await asked.promise
  await Promise.resolve()
  expect(stopped).toBe(1)
  expect(c.seen).toEqual(["stopped"])
})

test("a refused camera never counts as live", async () => {
  const c = camera(() => Promise.reject(new DOMException("no", "NotAllowedError")))
  startCameraFeed("back", c.on)
  await new Promise((resolve) => {
    setTimeout(resolve, 0)
  })
  expect(c.seen).toEqual(["denied"])
})
