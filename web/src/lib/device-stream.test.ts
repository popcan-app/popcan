import { expect, test } from "bun:test"
import { gesture, keyInput, markAnswer, parseNotice, pickMode, streamPath, toDevice } from "./device-stream"

test("pickMode uses H.264 only with the screen feature and WebCodecs, and falls back", () => {
  expect(pickMode(true, true, false)).toBe("video")
  expect(pickMode(false, true, false)).toBe("jpeg")
  expect(pickMode(true, false, false)).toBe("jpeg")
  expect(pickMode(true, true, true)).toBe("jpeg")
})

test("a mark goes back as it came, and nothing else does", () => {
  expect(markAnswer(parseNotice('{"type":"mark","id":7}'))).toBe('{"type":"mark","id":7}')
  expect(markAnswer(parseNotice('{"type":"mark","id":7,"code":"x"}'))).toBe('{"type":"mark","id":7}')
  for (const m of ['{"type":"mark"}', '{"type":"mark","id":"7"}', '{"type":"size","id":7}', "mark"])
    expect(markAnswer(parseNotice(m))).toBeNull()
})

test("streamPath picks the endpoint for the display", () => {
  expect(streamPath(0, "video", 8)).toBe("/api/v1/device/displays/0/video")
  expect(streamPath(2, "jpeg", 8)).toBe("/api/v1/device/displays/2/stream?fps=8")
  expect(streamPath(0, "video", 8, "viewer", true)).toBe("/api/v1/device/displays/0/video?maxSize=0&bitRate=8000000")
  expect(streamPath(2, "jpeg", 8, "viewer", true)).toBe("/api/v1/device/displays/2/stream?fps=8&maxSize=0")
})

test("streamPath asks for the agent's frame rate when watching an agent", () => {
  expect(streamPath(1, "video", 3, "agent")).toBe("/api/v1/device/displays/1/video?use=agent")
  expect(streamPath(1, "jpeg", 3, "agent")).toBe("/api/v1/device/displays/1/stream?fps=3&use=agent")
  expect(streamPath(1, "video", 3, "viewer")).toBe("/api/v1/device/displays/1/video")
})

test("toDevice maps letterboxed clicks to display pixels", () => {
  const size = { width: 1080, height: 2400 }
  const box = { left: 100, top: 0, width: 600, height: 1200 }
  expect(toDevice(400, 600, box, size)).toEqual({ x: 540, y: 1200 })
  expect(toDevice(130, 0, box, size)).toEqual({ x: 0, y: 0 })
  expect(toDevice(100, 600, box, size)).toBeNull()
  expect(toDevice(400, 600, { left: 0, top: 0, width: 0, height: 0 }, size)).toBeNull()
  expect(toDevice(400, 600, box, { width: 0, height: 0 })).toBeNull()
})

test("toDevice reaches every edge of a screen that fills its box", () => {
  const size = { width: 1080, height: 2400 }
  const box = { left: 10.5, top: 20.25, width: 280, height: 280 / 0.45 }
  const right = box.left + box.width
  const bottom = box.top + box.height
  expect(toDevice(box.left, box.top, box, size)).toEqual({ x: 0, y: 0 })
  expect(toDevice(right, bottom, box, size)).toEqual({ x: 1079, y: 2399 })
  expect(toDevice(box.left + 140, box.top + box.height / 2, box, size)).toEqual({ x: 540, y: 1200 })
  expect(toDevice(box.left - 1, box.top, box, size)).toBeNull()
  expect(toDevice(right + 1, bottom, box, size)).toBeNull()
})

test("gesture tells taps from swipes and clamps duration", () => {
  expect(gesture({ x: 10, y: 10 }, { x: 14, y: 12 }, 80)).toEqual({ type: "tap", x: 10, y: 10 })
  expect(gesture({ x: 10, y: 10 }, { x: 10, y: 800 }, 10_000)).toEqual({
    type: "swipe",
    x: 10,
    y: 10,
    x2: 10,
    y2: 800,
    ms: 2000,
  })
})

test("keyInput sends named keys, single characters and nothing for shortcuts", () => {
  expect(keyInput("Backspace", false, false)).toEqual({ type: "key", code: 67 })
  expect(keyInput("я", false, false)).toEqual({ type: "text", text: "я" })
  expect(keyInput("👍", false, false)).toEqual({ type: "text", text: "👍" })
  expect(keyInput("c", true, false)).toBeNull()
  expect(keyInput("Shift", false, false)).toBeNull()
})

test("parseNotice rejects junk", () => {
  expect(parseNotice('{"type":"size","width":1,"height":2}')).toEqual({ type: "size", width: 1, height: 2 })
  expect(parseNotice("[")).toBeNull()
  expect(parseNotice("null")).toBeNull()
  expect(parseNotice('{"type":1}')).toBeNull()
})

test("a scaled picture is only for the eye: the size message decides where a tap lands", () => {
  const n = parseNotice('{"type":"size","width":1080,"height":2400}')
  const size = { width: n?.width ?? 0, height: n?.height ?? 0 }
  const picture = { left: 0, top: 0, width: 576, height: 1280 }
  expect(toDevice(518, 1240, picture, size)).toEqual({ x: 971, y: 2325 })
  expect(toDevice(576, 1280, picture, size)).toEqual({ x: 1079, y: 2399 })
  const turned = { left: 0, top: 0, width: 1280, height: 576 }
  expect(toDevice(1240, 58, turned, { width: 2400, height: 1080 })).toEqual({ x: 2325, y: 109 })
})
