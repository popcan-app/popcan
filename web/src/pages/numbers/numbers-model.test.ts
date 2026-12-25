import { describe, expect, test } from "bun:test"
import type { ModelRole, NumbersAccount, NumbersLine, SipTrunk, SmsThreadDetail } from "../../api/api.gen"
import {
  accountState,
  canSms,
  centsFromInput,
  centsToInput,
  connectInput,
  connectProblem,
  displayName,
  emptyConnect,
  connectionHost,
  fieldsOf,
  hookState,
  lineBroken,
  lineDoes,
  listeningOf,
  nextMonth,
  sendingNow,
  trunksFor,
  formatMoney,
  isProviderAccount,
  hookBase,
  hookURL,
  labelProblem,
  lineUsage,
  messagesFromInput,
  monthMoney,
  normalizePeer,
  priceUnknownNames,
  preview,
  providers,
  releaseMatches,
  shortLabel,
  validPeer,
  limitChanges,
  shownMessages,
  readsNow,
} from "./numbers-model"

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
    expect(monthMoney(u)).toEqual([
      { currency: "EUR", micros: 50_000 },
      { currency: "USD", micros: 7_420_000 },
    ])
    expect(monthMoney({ spend: [], accounts: [] })).toEqual([])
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

const service: NumbersAccount = {
  id: "ta_1",
  provider: "twilio",
  name: "One",
  calls: false,
  checkedAt: 1,
  created: 1,
  hasSecret: true,
  hookPath: "/h",
  polls: true,
  releases: true,
  signsUrl: true,
}
const sipAccount: NumbersAccount = { ...service, id: "tr_1", provider: "sip", polls: false }
const line: NumbersLine = {
  id: "tl_1",
  account: "ta_1",
  number: "+12025550143",
  label: "Work",
  accent: "primary",
  caps: ["sms", "voice"],
  created: 1,
  enabled: true,
  polledAt: 0,
  provider: "twilio",
  sms: true,
}
const trunk: SipTrunk = {
  id: "tr_1",
  name: "Calls",
  host: "sip.example.net",
  port: 0,
  username: "201",
  created: 1,
  hasPassword: true,
  srtp: true,
  state: "registered",
  transport: "tls",
  line: "tl_1",
}
const route = { line: "tl_1", voice: true, voicemail: true }

describe("lines and accounts", () => {
  test("the state of an account", () => {
    expect(accountState(service, undefined)).toEqual({ link: "on" })
    expect(accountState({ ...service, checkedAt: 0 }, undefined)).toEqual({ link: "connecting" })
    expect(accountState({ ...service, error: "secret" }, undefined)).toEqual({
      link: "failed",
      trouble: "serviceSecret",
    })
    expect(accountState(sipAccount, trunk).link).toBe("on")
    expect(accountState(sipAccount, { ...trunk, state: "registering" }).link).toBe("connecting")
    expect(accountState(sipAccount, { ...trunk, state: "failed" })).toEqual({ link: "failed", trouble: "provider" })
    expect(accountState(sipAccount, undefined).link).toBe("off")
  })
  test("what a line does", () => {
    expect(lineDoes(line, route, false)).toBe("both")
    expect(lineDoes(line, route, true)).toBe("bothPaused")
    expect(lineDoes({ ...line, sms: false }, route, false)).toBe("callsSmsOff")
    expect(lineDoes({ ...line, caps: [] }, route, false)).toBe("calls")
    expect(lineDoes(line, undefined, false)).toBe("sms")
    expect(lineDoes({ ...line, sms: false }, undefined, false)).toBe("nothing")
    expect(lineDoes({ ...line, enabled: false }, route, false)).toBe("off")
  })
  test("what does not get through", () => {
    const accounts = [service, sipAccount]
    const bad: SipTrunk = { ...trunk, state: "failed", error: "auth" }
    expect(lineBroken(line, { accounts }, { routes: [route], trunks: [trunk] })).toBeUndefined()
    expect(lineBroken(line, { accounts }, { routes: [route], trunks: [bad] })).toEqual({
      what: "callsOnly",
      why: "auth",
    })
    const refused: NumbersAccount[] = [{ ...service, error: "auth" }, sipAccount]
    expect(lineBroken(line, { accounts: refused }, { routes: [route], trunks: [bad] })).toEqual({ what: "both" })
    expect(lineBroken(line, { accounts: refused }, { routes: [route], trunks: [trunk] })).toEqual({
      what: "smsOnly",
      why: "serviceAuth",
    })
    expect(lineBroken({ ...line, enabled: false }, { accounts: refused }, { routes: [], trunks: [] })).toBeUndefined()
  })
  test("the SIP accounts of a service's numbers, and its webhook", () => {
    expect(trunksFor("ta_1", [line], [trunk])).toEqual([trunk])
    expect(trunksFor("ta_2", [line], [trunk])).toEqual([])
    expect(hookState({ polls: false })).toBe("none")
    expect(hookState({ polls: true })).toBe("late")
    expect(hookState({ polls: false, hookAt: 5 })).toBe("set")
  })
})

describe("who listens", () => {
  const role: ModelRole = { role: "stt", local: true, address: "studio.home.example", usedModel: "whisper" }
  test("a model at home that moved away stops", () => {
    expect(listeningOf("off", role).who).toBe("off")
    expect(listeningOf("local", role)).toEqual({
      who: "home",
      trouble: undefined,
      model: "whisper",
      host: "studio.home.example",
    })
    expect(listeningOf("local", { ...role, local: false }).trouble).toBe("moved")
    expect(listeningOf("local", { role: "stt", local: false, problem: "unset" }).trouble).toBe("none")
    expect(listeningOf("any", { ...role, local: false }).who).toBe("key")
    expect(listeningOf("any", undefined).trouble).toBeUndefined()
  })
  test("where a connection sends the sound", () => {
    expect(connectionHost({ provider: "openai" })).toBe("api.openai.com")
    expect(connectionHost({ provider: "compatible", baseUrl: "https://speech.example:8443/v1" })).toBe(
      "speech.example:8443",
    )
    expect(connectionHost({ provider: "compatible" })).toBe("")
  })
})

const at = (s: string) => Date.parse(s) / 1000

describe("the month", () => {
  test("ends with the next one", () => {
    expect(nextMonth(at("2026-12-01T00:00:00Z"))).toBe(at("2027-01-01T00:00:00Z"))
    expect(nextMonth(at("2026-01-01T00:00:00Z"))).toBe(at("2026-02-01T00:00:00Z"))
  })
  test("SMS wait for the limit or for a price", () => {
    expect(sendingNow(true, undefined)).toBe("limit")
    expect(sendingNow(false, { stopAtCents: 100, accounts: [acc("a", true)] })).toBe("price")
    expect(sendingNow(false, { stopAtCents: 0, accounts: [acc("a", true)] })).toBe("on")
  })
})
