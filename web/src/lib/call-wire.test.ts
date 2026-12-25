import { describe, expect, test } from "bun:test"
import { closeCodes, readServerMessage, returns } from "./call-wire"
import flows from "./testdata/calls-flows.json"
import messages from "./testdata/calls-messages.json"

const call = {
  id: "tc_1",
  source: { kind: "line", line: "tl_1" },
  direction: "in",
  state: "ringing",
  started: 1,
  recording: "off",
  notice: "none",
  may: ["answer"],
}
const state = (patch: Record<string, unknown>) =>
  JSON.stringify({ type: "state", calls: [{ ...call, ...patch }], waits: [] })

describe("the call contract", () => {
  test("reads every example of the server", () => {
    expect(messages.server.length).toBeGreaterThan(5)
    for (const { name, message } of messages.server) {
      const got = readServerMessage(JSON.stringify(message))
      expect([name, got?.type]).toEqual([name, message.type])
    }
  })

  test("reads everything the flows send to a device", () => {
    let read = 0
    for (const flow of flows.flows) {
      for (const step of flow.steps) {
        const m = "receive" in step ? step.receive : undefined
        if (!m) continue
        read++
        expect([flow.name, readServerMessage(JSON.stringify(m))?.type]).toEqual([flow.name, m.type])
      }
    }
    expect(read).toBeGreaterThan(20)
  })

  test("keeps going past words it does not know yet", () => {
    const got = readServerMessage(state({ state: "ended", reason: "abducted", may: ["answer", "dance"], extra: 1 }))
    expect(got).toMatchObject({ type: "state", calls: [{ reason: "failed", may: ["answer"] }] })
    expect(readServerMessage('{"type":"error","req":1,"code":"surprise"}')).toMatchObject({ code: "failed" })
  })

  test("refuses hostile or malformed messages", () => {
    const bad = [
      "",
      "not json",
      "null",
      "[]",
      '{"type":"unknown"}',
      '{"type":"state"}',
      '{"type":"ok","req":0}',
      '{"type":"media","req":1,"call":"tc_1","sdp":""}',
      JSON.stringify({ type: "media", req: 1, call: "x".repeat(65), sdp: "v=0" }),
      state({ direction: "sideways" }),
      state({ state: "<b>" }),
      state({ name: "n".repeat(401) }),
      state({ held: "yes" }),
      JSON.stringify({ type: "state", calls: Array.from({ length: 33 }, () => call), waits: [] }),
      " ".repeat((256 << 10) + 1),
    ]
    for (const b of bad) expect(readServerMessage(b)).toBeUndefined()
  })

  test("connects again unless the server said not to", () => {
    expect([1000, 1006, closeCodes.slow, closeCodes.full].every(returns)).toBe(true)
    expect([closeCodes.invalid, closeCodes.version, closeCodes.replaced, closeCodes.signedOut].some(returns)).toBe(
      false,
    )
  })
})
