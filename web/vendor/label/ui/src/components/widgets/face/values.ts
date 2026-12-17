import type { FaceValue } from "./context"
import type { FaceTapValue } from "./nodes"
import type { WidgetFaceBlock, WidgetTimerBlock } from "./schema"

export function nextFaceValue(block: WidgetFaceBlock, before: FaceValue | undefined, value: FaceTapValue): FaceValue {
  const now = before ?? {}
  if (block.type === "check" && value.kind === "check") return { ...now, done: { ...now.done, [value.id]: value.done } }
  if (block.type === "counter" && value.kind === "count") {
    const count = Math.round(((now.count ?? block.value) + value.delta) * 1e6) / 1e6
    return { ...now, count, last: value.undo ? 0 : value.delta }
  }
  if (block.type === "choice" && value.kind === "choice") return { ...now, chosen: value.id }
  if (block.type === "prompt" && value.kind === "prompt") {
    const { text: _unsent, ...rest } = now
    return { ...rest, sent: true }
  }
  return now
}

/** Seconds to the end, or since the start. */
export function remaining(block: WidgetTimerBlock, now: number | undefined): number | undefined {
  if (now === undefined) return undefined
  if (block.ends !== undefined) return Math.max(0, Math.ceil((block.ends - now) / 1000))
  return block.starts === undefined ? undefined : Math.max(0, Math.floor((now - block.starts) / 1000))
}
