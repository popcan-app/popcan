import type { Capture, DeviceCapture } from "../../api/api.gen"
import type { MessageKey } from "../../i18n"

export type CaptureChoice = "default" | "always" | "task" | "never"

export function captureChoice(c: Capture): CaptureChoice {
  return c.own ? c.mode : "default"
}

export function captureChoices(c: Capture): readonly (readonly [CaptureChoice, MessageKey])[] {
  const out: (readonly [CaptureChoice, MessageKey])[] = [
    ["default", c.default === "always" ? "apps.extras.capture.defaultOn" : "apps.extras.capture.defaultOffChoice"],
    ["always", "apps.extras.capture.always"],
  ]
  if (c.own && c.mode === "task") out.push(["task", "apps.extras.capture.task"])
  out.push(["never", "apps.extras.capture.never"])
  return out
}

export function isCaptureChoice(v: string): v is CaptureChoice {
  return v === "default" || v === "always" || v === "task" || v === "never"
}

const NOTES: Record<Capture["state"], MessageKey> = {
  on: "apps.extras.capture.on",
  window: "apps.extras.capture.window",
  "owner-off": "apps.extras.capture.ownerOff",
  "default-off": "apps.extras.capture.defaultOff",
  "no-consent": "apps.extras.capture.noConsent",
  restart: "apps.extras.capture.restart",
  unsupported: "apps.extras.capture.unsupported",
}

export function captureNote(c: Capture): MessageKey {
  return NOTES[c.state]
}

export function capturePinned(c: Capture): string | undefined {
  const on = c.state === "on" || c.state === "window" || c.state === "restart"
  return on && c.pinned.length > 0 ? c.pinned.join(", ") : undefined
}

export type DeviceCaptureNote = {
  key: "settings.network.capture.pending" | "settings.network.capture.unsupported"
  restart: boolean
}

export function deviceCaptureNote(state: DeviceCapture["state"]): DeviceCaptureNote | undefined {
  if (state === "restart") return { key: "settings.network.capture.pending", restart: true }
  if (state === "unsupported") return { key: "settings.network.capture.unsupported", restart: false }
  return undefined
}

export function captureBody(next: CaptureChoice): { mode: CaptureChoice; consent?: boolean } {
  return next === "always" || next === "task" ? { mode: next, consent: true } : { mode: next }
}
