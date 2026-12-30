import { expect, test } from "bun:test"
import messages from "../testdata/speech-messages.json"
import { readListening } from "./wire"

test("reads every example of the server", () => {
  for (const { name, message } of messages.server)
    expect([name, readListening(JSON.stringify(message))] as unknown[]).toEqual([name, message])
})

test("an error it does not know is a failure, and anything else is nothing", () => {
  expect(readListening(`{"type":"error","code":"strange"}`)).toEqual({ type: "error", code: "failed" })
  for (const raw of [
    "",
    "[]",
    "{",
    "null",
    `{"type":"transcript","phrase":1}`,
    `{"type":"transcript","phrase":0,"text":"a"}`,
    `{"type":"transcript","phrase":1,"text":"${"a".repeat(8001)}"}`,
    `{"type":"heard"}`,
    `{"type":"ready","rate":8000,"endOfSpeechMs":700}`,
    `{"type":"speech"}`,
  ])
    expect(readListening(raw)).toBeUndefined()
})
