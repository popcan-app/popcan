import { expect, test } from "bun:test"
import { gestureInput, type Gesture } from "./gestures"

const gestures: Gesture[] = [
  "scrollUp",
  "scrollDown",
  "scrollLeft",
  "scrollRight",
  "longPress",
  "swipeUp",
  "swipeDown",
  "swipeLeft",
  "swipeRight",
]
const size = { width: 1080, height: 2400 }

test("scrolling down drags the content up from the middle", () => {
  expect(gestureInput("scrollDown", size)).toEqual({ type: "swipe", x: 540, y: 1600, x2: 540, y2: 800, ms: 400 })
  expect(gestureInput("scrollUp", size)).toEqual({ type: "swipe", x: 540, y: 800, x2: 540, y2: 1600, ms: 400 })
  expect(gestureInput("scrollRight", size)).toEqual({ type: "swipe", x: 720, y: 1200, x2: 360, y2: 1200, ms: 400 })
})

test("a swipe is a quick flick the way it points", () => {
  expect(gestureInput("swipeLeft", size)).toEqual({ type: "swipe", x: 918, y: 1200, x2: 162, y2: 1200, ms: 150 })
  expect(gestureInput("swipeUp", size)).toEqual({ type: "swipe", x: 540, y: 2040, x2: 540, y2: 360, ms: 150 })
})

test("a long press holds still in the middle", () => {
  expect(gestureInput("longPress", size)).toEqual({ type: "swipe", x: 540, y: 1200, x2: 540, y2: 1200, ms: 800 })
})

test("every gesture stays on the screen and within the server's limits", () => {
  for (const s of [size, { width: 1, height: 1 }, { width: 4096, height: 100 }]) {
    for (const g of gestures) {
      const i = gestureInput(g, s)
      if (i?.type !== "swipe") throw new Error(g)
      for (const [v, max] of [
        [i.x, s.width],
        [i.x2, s.width],
        [i.y, s.height],
        [i.y2, s.height],
      ] as const)
        expect(v >= 0 && v <= max).toBe(true)
      expect(i.ms > 0 && i.ms <= 10_000).toBe(true)
    }
  }
  expect(gestureInput("scrollUp", { width: 0, height: 10 })).toBeNull()
})
