import { describe, expect, test } from "bun:test"
import { microphoneEnd } from "./voice-socket"

describe("microphoneEnd", () => {
  test("reads why the server closed the microphone", () => {
    expect(microphoneEnd(JSON.stringify({ type: "microphone" }))).toBeUndefined()
    expect(microphoneEnd(JSON.stringify({ type: "error", code: "busy" }))).toBe("busy")
    expect(microphoneEnd(JSON.stringify({ type: "error", code: "unsupported" }))).toBe("unsupported")
    expect(microphoneEnd(JSON.stringify({ type: "error", code: "bad_input" }))).toBe("failed")
    expect(microphoneEnd("{")).toBeUndefined()
    expect(microphoneEnd(new ArrayBuffer(2))).toBeUndefined()
  })
})
