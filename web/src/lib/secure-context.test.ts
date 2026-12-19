import { expect, test } from "bun:test"
import { captureBlock } from "./secure-context"

test("the microphone is refused over plain http before anything else", () => {
  expect(captureBlock({ isSecureContext: false, getUserMedia: false, audioWorklet: false })).toBe("insecure")
  expect(captureBlock({ isSecureContext: true, getUserMedia: false, audioWorklet: true })).toBe("unsupported")
  expect(captureBlock({ isSecureContext: true, getUserMedia: true, audioWorklet: true })).toBeUndefined()
})
