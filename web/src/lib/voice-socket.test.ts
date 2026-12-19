import { describe, expect, test } from "bun:test"
import { microphoneEnd, parseVoiceMessage } from "./voice-socket"

test("the server's messages are read", () => {
  expect(parseVoiceMessage(`{"type":"ready","rate":16000,"endOfSpeechMs":700}`)).toEqual({
    type: "ready",
    rate: 16000,
    endOfSpeechMs: 700,
  })
  expect(parseVoiceMessage(`{"type":"speech"}`)).toEqual({ type: "speech" })
  expect(parseVoiceMessage(`{"type":"heard","id":2}`)).toEqual({ type: "heard", id: 2 })
  expect(parseVoiceMessage(`{"type":"transcript","id":2,"text":"go back"}`)).toEqual({
    type: "transcript",
    id: 2,
    text: "go back",
  })
  expect(parseVoiceMessage(`{"type":"error","id":3,"code":"cloud"}`)).toEqual({ type: "error", id: 3, code: "cloud" })
  expect(parseVoiceMessage(`{"type":"error","code":"strange"}`)).toEqual({ type: "error", code: "failed" })
})

test("anything else is dropped", () => {
  for (const raw of [
    "",
    "[]",
    "{",
    `{"type":"transcript","id":1}`,
    `{"type":"heard"}`,
    `{"type":"ready"}`,
    `{"type":"x"}`,
  ])
    expect(parseVoiceMessage(raw)).toBeNull()
})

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
