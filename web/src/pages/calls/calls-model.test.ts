import { describe, expect, test } from "bun:test"
import type { CallRecord, SipTrunk } from "../../api/api.gen"
import {
  addressProblem,
  audioPath,
  callable,
  calledByName,
  fingerprintText,
  callDirection,
  callNote,
  dialRefusal,
  dialLine,
  emptyTrunk,
  extensionForm,
  namedForm,
  newLine,
  phraseOf,
  portProblem,
  routeSummary,
  textSwitch,
  timeMark,
  trunkForm,
  unseenMissed,
  trunkInput,
  trunkProblem,
  upsertItems,
  voiceLines,
  withTransport,
} from "./calls-model"

function call(p: Partial<CallRecord>): CallRecord {
  return {
    id: "tc_1",
    line: "tl_1",
    peer: "+15550100",
    direction: "in",
    status: "completed",
    duration: 0,
    at: 1,
    source: "popcan",
    blocked: false,
    ...p,
  }
}

describe("call rows", () => {
  test("why the server did not take a dialled call", () => {
    expect(dialRefusal(call({ direction: "out", status: "failed", reason: "certificate" }))).toBe("certificate")
    expect(dialRefusal(call({ direction: "out", status: "failed", reason: "failed" }))).toBeUndefined()
    expect(dialRefusal(undefined)).toBeUndefined()
  })
  test("directions", () => {
    expect(callDirection(call({ direction: "out", status: "failed" }))).toBe("outgoing")
    expect(callDirection(call({ status: "missed" }))).toBe("missed")
    expect(callDirection(call({ status: "voicemail" }))).toBe("missed")
    expect(callDirection(call({ status: "busy" }))).toBe("missed")
    expect(callDirection(call({ status: "answered" }))).toBe("incoming")
    expect(callDirection(call({ status: "blocked" }))).toBe("blocked")
    expect(callDirection(call({ status: "completed", blockedReason: "spam" }))).toBe("blocked")
  })
  test("notes, most important first", () => {
    expect(callNote(call({ blockedReason: "spam", status: "blocked" }))).toBe("spam")
    expect(callNote(call({ blockedReason: "blocked" }))).toBe("blocked")
    expect(callNote(call({ status: "voicemail" }))).toBe("voicemail")
    expect(callNote(call({ media: { kind: "recording", seconds: 3, peaks: [], heard: false, sides: 1 } }))).toBe(
      "recording",
    )
    expect(callNote(call({ handledBy: "agent" }))).toBe("agent")
    expect(callNote(call({ handledBy: "panel" }))).toBeUndefined()
  })
  test("audio path escapes the id", () => {
    expect(audioPath("tc_1")).toBe("/api/v1/calls/tc_1/audio")
    expect(audioPath("../x?y")).toBe("/api/v1/calls/..%2Fx%3Fy/audio")
  })
  test("callers by name", () => {
    for (const peer of ["front_door", "alice", "a.b-1"]) expect(calledByName(peer)).toBe(true)
    for (const peer of ["anonymous", "", "7", "+15550100", "%31%31%32", "0900-x", "a@b", "x".repeat(65)])
      expect(calledByName(peer)).toBe(false)
  })
  test("a fingerprint reads like on the server", () => {
    expect(fingerprintText("0aff10")).toBe("0A:FF:10")
  })
  test("callable peers", () => {
    expect(callable("+1 (555) 010-0")).toBe(true)
    expect(callable("*100#")).toBe(true)
    expect(callable("anonymous")).toBe(false)
    expect(callable("7")).toBe(true)
    expect(callable("")).toBe(false)
    expect(callable("alex@sip.example")).toBe(false)
    expect(callable("‮+15550100")).toBe(false)
    expect(callable("1".repeat(40))).toBe(false)
  })
  test("pages merge without duplicates", () => {
    expect(upsertItems([{ id: "a" }, { id: "b" }], [{ id: "b" }, { id: "c" }]).map((x) => x.id)).toEqual([
      "a",
      "b",
      "c",
    ])
  })
})

describe("dialing", () => {
  const routes = [
    { line: "a", voice: false },
    { line: "b", voice: true },
    { line: "c", voice: true },
  ]
  test("voice lines", () => {
    expect(voiceLines(routes)).toEqual(["b", "c"])
    expect(voiceLines([])).toEqual([])
  })
  test("the first preferred line with voice wins, else the first voice line", () => {
    const voice = voiceLines(routes)
    expect(dialLine(voice, "c", "b")).toBe("c")
    expect(dialLine(voice, "a", "c")).toBe("c")
    expect(dialLine(voice, undefined, "")).toBe("b")
    expect(dialLine([], "a")).toBeUndefined()
  })
})

test("what happens to a call on a line", () => {
  expect(routeSummary(undefined, false)).toBe("none")
  expect(routeSummary({ voice: false, voicemail: true }, true)).toBe("noAccount")
  expect(routeSummary({ voice: true, voicemail: true }, true)).toBe("voicemail")
  expect(routeSummary({ voice: true, voicemail: false }, true)).toBe("panel")
})

describe("sip account form", () => {
  const valid = { ...emptyTrunk("Home SIP"), host: "sip.example.com", username: "alex", password: "pw" }
  test("problems in field order", () => {
    expect(trunkProblem({ ...valid, name: " " }, false)).toBe("name")
    expect(trunkProblem({ ...valid, host: "bad host" }, false)).toBe("host")
    expect(trunkProblem({ ...valid, host: "-x.example" }, false)).toBe("host")
    expect(trunkProblem({ ...valid, host: "[2001:db8::1]" }, false)).toBeUndefined()
    expect(trunkProblem({ ...valid, port: "70000" }, false)).toBe("port")
    expect(trunkProblem({ ...valid, port: "0" }, false)).toBe("port")
    expect(trunkProblem({ ...valid, port: "5061" }, false)).toBeUndefined()
    expect(trunkProblem({ ...valid, username: "" }, false)).toBe("username")
    expect(trunkProblem({ ...valid, password: "" }, false)).toBe("password")
    expect(trunkProblem({ ...valid, password: "" }, true)).toBeUndefined()
    expect(trunkProblem({ ...valid, number: "5550100" }, false)).toBe("number")
    expect(trunkProblem({ ...valid, number: "+1 555 0100" }, false)).toBeUndefined()
    expect(trunkProblem({ ...valid, host: "a".repeat(300) }, false)).toBe("host")
  })
  test("input for a new line or an existing one", () => {
    expect(trunkInput({ ...valid, port: " 5060 ", number: "+15550100" }, false)).toEqual({
      name: "Home SIP",
      host: "sip.example.com",
      transport: "udp",
      srtp: false,
      username: "alex",
      password: "pw",
      port: 5060,
      number: "+15550100",
    })
    const attached = trunkInput({ ...valid, line: "tl_1", number: "+15550100" }, false)
    expect(attached.line).toBe("tl_1")
    expect(attached.number).toBeUndefined()
    const edited = trunkInput({ ...valid, password: "", line: "tl_1" }, true)
    expect(edited.password).toBeUndefined()
    expect(edited.line).toBeUndefined()
  })
  test("editing starts from the stored account without its password", () => {
    const t: SipTrunk = {
      id: "ta_1",
      name: "Home",
      host: "sip.example.com",
      port: 0,
      transport: "tls",
      srtp: true,
      username: "alex",
      hasPassword: true,
      state: "registered",
      created: 1,
      line: "tl_1",
    }
    expect(trunkForm(t)).toEqual({
      name: "Home",
      host: "sip.example.com",
      port: "",
      transport: "tls",
      srtp: true,
      domain: "",
      username: "alex",
      authUser: "",
      password: "",
      number: "",
      line: "tl_1",
    })
    expect(trunkForm({ ...t, line: undefined }).line).toBe(newLine)
  })
})

describe("sip server", () => {
  test("network fields", () => {
    expect(portProblem("20000")).toBe(false)
    for (const bad of ["80", "65536", "20000-20099", "x", ""]) expect(portProblem(bad)).toBe(true)
    expect(addressProblem("")).toBe(false)
    expect(addressProblem("203.0.113.7")).toBe(false)
    expect(addressProblem("voip.example.com")).toBe(false)
    expect(addressProblem("http://x")).toBe(true)
  })
})

test("recordings leave the network only when the owner agreed to it", () => {
  const home = { address: "nas.local:9000", local: true }
  const away = { address: "api.openai.com", local: false, problem: "consent" as const }
  expect(textSwitch("off", home)).toEqual({
    on: false,
    place: "local",
    address: "nas.local:9000",
    stopped: false,
    next: "local",
  })
  expect(textSwitch("off", away)).toMatchObject({ on: false, place: "away", next: "any" })
  expect(textSwitch("local", home)).toMatchObject({ on: true, stopped: false })
  expect(textSwitch("local", away)).toMatchObject({ on: true, stopped: true })
  expect(textSwitch("any", away)).toMatchObject({ on: true, stopped: false })
  expect(textSwitch("any", { local: false, problem: "unset" })).toMatchObject({ on: true, place: "unset" })
  expect(textSwitch(undefined, undefined)).toMatchObject({ on: false, place: "unset", address: "" })
})

test("a place in a recording reads as a time", () => {
  expect([0, 61, 3599, 3600, 7325, -5].map(timeMark)).toEqual([
    "00:00",
    "01:01",
    "59:59",
    "1:00:00",
    "2:02:05",
    "00:00",
  ])
})

test("one side of a recording has its own address", () => {
  expect(audioPath("tc_1", "both")).toBe("/api/v1/calls/tc_1/audio")
  expect(audioPath("tc_1", "them")).toBe("/api/v1/calls/tc_1/audio?side=them")
})

test("the phrase follows the language and whether a model listens", () => {
  const phrases = [
    { language: "de", recorded: "de 1", transcribed: "de 2" },
    { language: "en", recorded: "en 1", transcribed: "en 2" },
  ]
  expect(phraseOf(phrases, "de", "off")).toBe("de 1")
  expect(phraseOf(phrases, "de", "local")).toBe("de 2")
  expect(phraseOf(phrases, "xx", undefined)).toBe("en 1")
  expect(phraseOf([], "de", "any")).toBe("")
})

describe("a connection to an own SIP server", () => {
  const trunk: SipTrunk = {
    id: "ta_1",
    name: "Office",
    host: "pbx.example.com",
    port: 5071,
    transport: "tls",
    srtp: true,
    domain: "office.example.com",
    username: "1001",
    authUser: "a1001",
    hasPassword: true,
    line: "tl_1",
    state: "registered",
    created: 1,
  }
  test("the next extension needs only its name and password", () => {
    const f = extensionForm(trunk)
    expect(trunkProblem(namedForm(f), false)).toBe("username")
    expect(trunkInput(namedForm({ ...f, username: " 1002 ", password: "pw" }), false)).toEqual({
      name: "1002",
      host: "pbx.example.com",
      port: 5071,
      transport: "tls",
      srtp: true,
      domain: "office.example.com",
      username: "1002",
      password: "pw",
    })
    expect(namedForm({ ...f, name: "Kitchen", username: "1002" }).name).toBe("Kitchen")
  })
  test("sound is encrypted together with TLS and never without it", () => {
    const f = emptyTrunk("Office")
    expect(withTransport(f, "tls").srtp).toBe(true)
    expect(withTransport(withTransport(f, "tls"), "udp").srtp).toBe(false)
    expect(trunkInput({ ...f, transport: "tcp", srtp: true }, false).srtp).toBe(false)
    expect(trunkInput({ ...trunkForm(trunk), srtp: false }, true).srtp).toBe(false)
  })
})

test("the history marks missed calls as seen and leaves voicemail unheard", () => {
  const media = { kind: "voicemail" as const, seconds: 3, peaks: [], heard: false, sides: 1 }
  expect(unseenMissed([{ id: "a", unseen: true }, { id: "b" }, { id: "c", unseen: true, media }])).toEqual(["a"])
})
