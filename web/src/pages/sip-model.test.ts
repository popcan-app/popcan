import { describe, expect, test } from "bun:test"
import {
  callDirection,
  canSms,
  connectInput,
  connectProblem,
  emptyConnect,
  hookURL,
  normalizePeer,
  preview,
  shortLabel,
  validPeer,
} from "./sip-model"

describe("connect form", () => {
  test("zadarma and twilio need an account, telnyx a public key", () => {
    const z = emptyConnect("zadarma", "Zadarma")
    expect(connectProblem(z, false)).toBe("account")
    expect(connectProblem({ ...z, account: "k" }, false)).toBe("secret")
    expect(connectProblem({ ...z, account: "k", secret: "s" }, false)).toBeUndefined()
    expect(connectProblem({ ...z, account: "k" }, true)).toBeUndefined()
    const tx = { ...emptyConnect("telnyx", "Telnyx"), secret: "s" }
    expect(connectProblem(tx, false)).toBe("publicKey")
    expect(connectProblem({ ...tx, publicKey: "a".repeat(44) }, false)).toBeUndefined()
    expect(connectProblem({ ...tx, name: " " }, false)).toBe("name")
  })
  test("input drops fields the provider does not use and empty secrets", () => {
    expect(connectInput({ provider: "telnyx", name: " T ", account: "x", secret: "", publicKey: " k " })).toEqual({
      provider: "telnyx",
      name: "T",
      publicKey: "k",
    })
    expect(connectInput({ provider: "twilio", name: "T", account: " AC1 ", secret: "s", publicKey: "k" })).toEqual({
      provider: "twilio",
      name: "T",
      account: "AC1",
      secret: "s",
    })
  })
})

describe("lines and threads", () => {
  test("sms needs the capability and an enabled line", () => {
    expect(canSms({ caps: ["sms", "voice"], enabled: true })).toBe(true)
    expect(canSms({ caps: ["voice"], enabled: true })).toBe(false)
    expect(canSms({ caps: ["sms"], enabled: false })).toBe(false)
  })
  test("short labels", () => {
    expect(shortLabel({ label: "UK", number: "+442038085555" })).toBe("UK")
    expect(shortLabel({ label: "", number: "+442038085555" })).toBe("5555")
    expect(shortLabel({ label: "A very long line label", number: "" })).toHaveLength(14)
  })
  test("preview marks own messages", () => {
    expect(preview({ lastDir: "out", lastText: "hi" }, (s) => `You: ${s}`)).toBe("You: hi")
    expect(preview({ lastDir: "in", lastText: "hi" }, (s) => `You: ${s}`)).toBe("hi")
  })
  test("peers", () => {
    expect(normalizePeer("+7 (900) 123-45-67")).toBe("+79001234567")
    expect(normalizePeer("abc")).toBe("")
    expect(validPeer("12")).toBe(false)
    expect(validPeer("+1".padEnd(20, "1"))).toBe(false)
    expect(validPeer("Greenleaf")).toBe(false)
    expect(validPeer("900")).toBe(true)
  })
  test("call directions", () => {
    expect(callDirection({ direction: "out", status: "completed" })).toBe("outgoing")
    expect(callDirection({ direction: "in", status: "missed" })).toBe("missed")
    expect(callDirection({ direction: "in", status: "answered" })).toBe("incoming")
  })
  test("hook url", () => {
    expect(hookURL("https://popcan.example.com/", "/hooks/x")).toBe("https://popcan.example.com/hooks/x")
  })
})
