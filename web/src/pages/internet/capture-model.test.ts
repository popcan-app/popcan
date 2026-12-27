import { describe, expect, test } from "bun:test"
import type { Capture } from "../../api/api.gen"
import {
  captureBody,
  captureChoice,
  captureChoices,
  captureNote,
  deviceCaptureNote,
  isCaptureChoice,
} from "./capture-model"

const cap = (over: Partial<Capture> = {}): Capture => ({
  package: "lt.example.app",
  mode: "always",
  own: false,
  default: "always",
  state: "on",
  pinned: [],
  ...over,
})

describe("capture model", () => {
  test("an app without a choice shows the default", () => {
    expect(captureChoice(cap())).toBe("default")
    expect(captureChoices(cap())[0]).toEqual(["default", "apps.extras.capture.defaultOn"])
    expect(captureChoices(cap({ default: "never", mode: "never", state: "default-off" }))[0]).toEqual([
      "default",
      "apps.extras.capture.defaultOffChoice",
    ])
  })

  test("the browser has a default of its own", () => {
    const c = cap({ package: "org.chromium.chrome@10", default: "never", mode: "never", state: "browser" })
    expect(captureChoices(c)[0]).toEqual(["default", "apps.extras.capture.browserChoice"])
    expect(captureNote(c)).toBe("apps.extras.capture.browser")
  })

  test("the owner's choice is shown and task only when chosen", () => {
    expect(captureChoice(cap({ own: true, mode: "never", state: "owner-off" }))).toBe("never")
    expect(captureChoices(cap()).map(([c]) => c)).toEqual(["default", "always", "never"])
    expect(captureChoices(cap({ own: true, mode: "task", state: "window" })).map(([c]) => c)).toEqual([
      "default",
      "always",
      "task",
      "never",
    ])
  })

  test("notes", () => {
    expect(captureNote(cap({ state: "restart" }))).toBe("apps.extras.capture.restart")
    expect(captureNote(cap({ own: true, mode: "never", state: "owner-off" }))).toBe("apps.extras.capture.ownerOff")
    expect(captureNote(cap({ state: "unsupported" }))).toBe("apps.extras.capture.unsupported")
  })

  test("devices that need a restart or an image update", () => {
    expect(deviceCaptureNote("restart")).toEqual({ key: "settings.network.capture.pending", restart: true })
    expect(deviceCaptureNote("unsupported")).toEqual({ key: "settings.network.capture.unsupported", restart: false })
    expect(deviceCaptureNote("on")).toBeUndefined()
    expect(deviceCaptureNote("default-off")).toBeUndefined()
  })

  test("what is sent", () => {
    expect(captureBody("always")).toEqual({ mode: "always", consent: true })
    expect(captureBody("never")).toEqual({ mode: "never" })
    expect(captureBody("default")).toEqual({ mode: "default" })
    expect(isCaptureChoice("sometimes")).toBe(false)
  })
})
