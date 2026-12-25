import type { MessageKey } from "../i18n"
import type { Call } from "../lib/call-wire"

/** What a call says about its recording. The owner sees first that the other side was not told. */
export function recordingText(c: Pick<Call, "recording" | "notice">): MessageKey | undefined {
  if (c.notice === "failed") return "callsp.dock.record.failed"
  if (c.recording === "waiting") return "callsp.dock.record.waiting"
  if (c.notice === "playing") return "callsp.dock.record.playing"
  if (c.recording === "paused") return "callsp.dock.record.paused"
  return c.recording === "on" ? "callsp.dock.record.on" : undefined
}
