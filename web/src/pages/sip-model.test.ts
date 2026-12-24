import { describe, expect, test } from "bun:test"
import type { SmsThreadDetail } from "../api/api.gen"
import {
  canSms,
  centsFromInput,
  centsToInput,
  connectInput,
  connectProblem,
  displayName,
  emptyConnect,
  fieldsOf,
  formatMoney,
  isProviderAccount,
  hookBase,
  hookURL,
  labelProblem,
  lineUsage,
  messagesFromInput,
  monthSpend,
  normalizePeer,
  priceUnknownNames,
  policyValue,
  preview,
  providers,
  releaseMatches,
  shortLabel,
  validPeer,
  limitChanges,
  shownMessages,
  readsNow,
} from "./sip-model"

function acc(account: string, priceUnknown: boolean) {
  return {
    account,
    hasBalance: false,
    balance: { micros: 0, currency: "" },
    hasSpend: false,
    monthSpend: { micros: 0, currency: "" },
    checkedAt: 0,
    priceUnknown,
  }
}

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
    expect(
      connectInput({
        provider: "telnyx",
        name: " T ",
        account: "x",
        secret: "",
        publicKey: " k ",
        signatureSecret: "z",
      }),
    ).toEqual({
      provider: "telnyx",
      name: "T",
      publicKey: "k",
    })
    expect(
      connectInput({
        provider: "twilio",
        name: "T",
        account: " AC1 ",
        secret: "s",
        publicKey: "k",
        signatureSecret: "z",
      }),
    ).toEqual({
      provider: "twilio",
      name: "T",
      account: "AC1",
      secret: "s",
    })
  })
})

describe("lines and threads", () => {
  test("sms needs the capability and an enabled line", () => {
    expect(canSms({ caps: ["sms", "voice"], enabled: true, sms: true })).toBe(true)
    expect(canSms({ caps: ["voice"], enabled: true, sms: true })).toBe(false)
    expect(canSms({ caps: ["sms"], enabled: false, sms: true })).toBe(false)
    expect(canSms({ caps: ["sms"], enabled: true, sms: false })).toBe(false)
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
  test("hook url", () => {
    expect(hookURL("https://popcan.example.com/", "/hooks/x")).toBe("https://popcan.example.com/hooks/x")
  })
})

describe("new providers", () => {
  test("vonage needs a signature secret, plivo an auth id", () => {
    expect(providers).toContain("vonage")
    expect(providers).toContain("plivo")
    expect(fieldsOf("vonage")).toEqual({ account: true, publicKey: false, signatureSecret: true })
    expect(fieldsOf("plivo")).toEqual({ account: true, publicKey: false, signatureSecret: false })
    const v = { ...emptyConnect("vonage", "Vonage"), account: "k", secret: "s" }
    expect(connectProblem(v, false)).toBe("signatureSecret")
    expect(connectProblem({ ...v, signatureSecret: " sig " }, false)).toBeUndefined()
    expect(connectProblem(v, true)).toBeUndefined()
    expect(connectInput({ ...v, signatureSecret: " sig " })).toEqual({
      provider: "vonage",
      name: "Vonage",
      account: "k",
      secret: "s",
      signatureSecret: "sig",
    })
    expect(connectInput({ ...v, secret: "" })).toEqual({ provider: "vonage", name: "Vonage", account: "k" })
    expect(connectProblem(emptyConnect("plivo", "Plivo"), false)).toBe("account")
  })
})

describe("usage and limits", () => {
  test("money", () => {
    expect(formatMoney({ micros: 7_420_000, currency: "USD" }, "en")).toBe("$7.42")
    expect(formatMoney({ micros: 33_300, currency: "" }, "en")).toBe("0.03")
    expect(formatMoney({ micros: 1_000_000, currency: "ZZZ" }, "en")).toContain("1.00")
  })
  test("month spend prefers what the service reports", () => {
    const u = {
      spend: [
        { micros: 15_800, currency: "USD" },
        { micros: 50_000, currency: "EUR" },
      ],
      accounts: [
        {
          account: "a",
          hasBalance: true,
          balance: { micros: 1, currency: "USD" },
          hasSpend: true,
          monthSpend: { micros: 7_420_000, currency: "USD" },
          checkedAt: 1,
          priceUnknown: false,
        },
      ],
    }
    expect(monthSpend(u, "en")).toBe("€0.05 · $7.42")
    expect(monthSpend({ spend: [], accounts: [] }, "en")).toBeUndefined()
  })
  test("services whose price is unknown", () => {
    const accounts = [
      { id: "a", name: "Twilio US" },
      { id: "b", name: "Zadarma" },
      { id: "c", name: "  " },
    ]
    const u = { accounts: [acc("a", true), acc("b", false), acc("c", true), acc("gone", true)] }
    expect(priceUnknownNames(u, accounts)).toEqual(["Twilio US"])
    expect(priceUnknownNames(undefined, accounts)).toEqual([])
    expect(priceUnknownNames({ accounts: [] }, accounts)).toEqual([])
  })
  test("limit input", () => {
    expect(centsFromInput("")).toBe(0)
    expect(centsFromInput("20")).toBe(2000)
    expect(centsFromInput("20.5")).toBe(2050)
    expect(centsFromInput("7,42")).toBe(742)
    expect(centsFromInput("-1")).toBeUndefined()
    expect(centsFromInput("1.234")).toBeUndefined()
    expect(centsFromInput("abc")).toBeUndefined()
    expect(centsFromInput("9999999")).toBeUndefined()
    expect(centsToInput(0)).toBe("")
    expect(centsToInput(2005)).toBe("20.05")
    expect(messagesFromInput("")).toBe(0)
    expect(messagesFromInput(" 50 ")).toBe(50)
    expect(messagesFromInput("5.5")).toBeUndefined()
    expect(messagesFromInput("12345678")).toBeUndefined()
  })
  test("line usage", () => {
    const u = { lines: [{ line: "l1", sent: 3, cost: [{ micros: 23_700, currency: "USD" }] }] }
    expect(lineUsage(u, "l1", "en")).toEqual({ sent: 3, cost: "$0.02" })
    expect(lineUsage(u, "l2", "en")).toEqual({ sent: 0 })
    expect(lineUsage(undefined, "l1", "en")).toEqual({ sent: 0 })
  })
})

describe("release, settings and names", () => {
  test("release needs the exact number typed", () => {
    expect(releaseMatches("+1 555 0101", "+15550101")).toBe(true)
    expect(releaseMatches("15550101", "+15550101")).toBe(false)
    expect(releaseMatches("+15550102", "+15550101")).toBe(false)
    expect(releaseMatches("", "+15550101")).toBe(false)
    expect(releaseMatches("Greenleaf", "Greenleaf")).toBe(false)
  })
  test("line name is required", () => {
    expect(labelProblem("  ")).toBe("nameRequired")
    expect(labelProblem("US")).toBeUndefined()
  })
  test("policies fall back on unknown values", () => {
    expect(policyValue("codes", ["nothing", "codes", "everything"], "nothing")).toBe("codes")
    expect(policyValue("all", ["nothing", "codes", "everything"], "nothing")).toBe("nothing")
    expect(policyValue(undefined, ["never", "ask"], "ask")).toBe("ask")
  })
  test("names and hook base", () => {
    expect(displayName({ name: "Mira Okafor", peer: "+15550142" })).toBe("Mira Okafor")
    expect(displayName({ name: " ", peer: "+15550142" })).toBe("+15550142")
    expect(displayName({ peer: "+15550142" })).toBe("+15550142")
    expect(hookBase("https://popcan.example.com", "http://localhost:8080")).toBe("https://popcan.example.com")
    expect(hookBase("", "http://localhost:8080")).toBe("http://localhost:8080")
    expect(hookBase(undefined, "http://localhost:8080")).toBe("http://localhost:8080")
  })
})

describe("sip accounts", () => {
  test("are not provider accounts", () => {
    const base = {
      id: "ta_1",
      name: "x",
      calls: false,
      checkedAt: 0,
      created: 0,
      hasSecret: true,
      hookPath: "/hooks/x",
      polls: false,
      releases: false,
      signsUrl: false,
    }
    expect(isProviderAccount({ ...base, provider: "sip" })).toBe(false)
    expect(isProviderAccount({ ...base, provider: "twilio" })).toBe(true)
  })
})

test("a limit is stored only when it is known and changed", () => {
  const stored = { stopAtCents: 1500, stopAtMessages: 100 }
  expect(limitChanges(undefined, undefined, "50")).toBeUndefined()
  expect(limitChanges(undefined, "", "")).toBeUndefined()
  expect(limitChanges(stored, undefined, "50")).toEqual([["numbers.stopAtMessages", "50"]])
  expect(limitChanges(stored, "", undefined)).toEqual([["numbers.stopAtCents", "0"]])
  expect(limitChanges(stored, "15.00", "100")).toEqual([])
  expect(limitChanges(stored, "x", undefined)).toBeUndefined()
})

const thread = (unread: number, ...ids: string[]) => ({
  unread,
  messages: ids.map((id): SmsThreadDetail["messages"][number] => ({
    id,
    at: 1,
    direction: "in",
    text: "",
    lure: false,
    blocked: false,
    source: "poll",
  })),
})

test("a conversation is read once per message it shows, so that it can be marked unread again", () => {
  expect(readsNow(thread(1, "a"), undefined)).toBe(true)
  expect(readsNow(thread(0, "a"), undefined)).toBe(false)
  expect(readsNow(thread(1, "a"), "a")).toBe(false)
  expect(readsNow(thread(1, "a", "b"), "a")).toBe(true)
  expect(readsNow(thread(1, "late", "a"), shownMessages(thread(0, "a")))).toBe(true)
  expect(readsNow(thread(1, "a", "b"), shownMessages(thread(0, "a", "b")))).toBe(false)
})
