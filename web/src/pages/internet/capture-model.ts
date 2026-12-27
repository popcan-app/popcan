import type { Capture, DeviceCapture } from "../../api/api.gen"
import type { MessageKey } from "../../i18n"

export type CaptureChoice = "default" | "always" | "task" | "never"

export function captureChoice(c: Capture): CaptureChoice {
  return c.own ? c.mode : "default"
}

const BROWSER = "org.chromium.chrome"

function defaultChoice(c: Capture): MessageKey {
  if (c.default === "always") return "apps.extras.capture.defaultOn"
  return c.package.split("@")[0] === BROWSER
    ? "apps.extras.capture.browserChoice"
    : "apps.extras.capture.defaultOffChoice"
}

export function captureChoices(c: Capture): readonly (readonly [CaptureChoice, MessageKey])[] {
  const out: (readonly [CaptureChoice, MessageKey])[] = [
    ["default", defaultChoice(c)],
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
  browser: "apps.extras.capture.browser",
  "no-consent": "apps.extras.capture.noConsent",
  restart: "apps.extras.capture.restart",
  unsupported: "apps.extras.capture.unsupported",
}

export function captureNote(c: Capture): MessageKey {
  return NOTES[c.state]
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
