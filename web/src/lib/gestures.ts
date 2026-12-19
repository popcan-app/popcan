import type { Size, StreamInput } from "./device-stream"

export type Gesture =
  | "scrollUp"
  | "scrollDown"
  | "scrollLeft"
  | "scrollRight"
  | "longPress"
  | "swipeUp"
  | "swipeDown"
  | "swipeLeft"
  | "swipeRight"

export const SCROLLS = ["scrollUp", "scrollDown", "scrollLeft", "scrollRight"] as const satisfies readonly Gesture[]
export const SWIPES = ["swipeUp", "swipeDown", "swipeLeft", "swipeRight"] as const satisfies readonly Gesture[]

const SCROLL_MS = 400
const SWIPE_MS = 150
const LONG_PRESS_MS = 800

/** The input a gesture button sends, at the middle of the screen: a scroll drags a third of it slowly, a swipe flicks most of it. */
export function gestureInput(g: Gesture, size: Size): StreamInput | null {
  if (size.width <= 0 || size.height <= 0) return null
  const x = Math.round(size.width / 2)
  const y = Math.round(size.height / 2)
  if (g === "longPress") return { type: "swipe", x, y, x2: x, y2: y, ms: LONG_PRESS_MS }
  const swipe = g.startsWith("swipe")
  const share = swipe ? 0.35 : 1 / 6
  const dx = Math.round(size.width * share)
  const dy = Math.round(size.height * share)
  const ms = swipe ? SWIPE_MS : SCROLL_MS
  if (g === "scrollUp" || g === "swipeDown") return { type: "swipe", x, y: y - dy, x2: x, y2: y + dy, ms }
  if (g === "scrollDown" || g === "swipeUp") return { type: "swipe", x, y: y + dy, x2: x, y2: y - dy, ms }
  if (g === "scrollLeft" || g === "swipeRight") return { type: "swipe", x: x - dx, y, x2: x + dx, y2: y, ms }
  return { type: "swipe", x: x + dx, y, x2: x - dx, y2: y, ms }
}
