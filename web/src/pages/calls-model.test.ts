import { describe, expect, test } from "bun:test"
import type { CallRecord, SipTrunk } from "../api/api.gen"
import {
  addressProblem,
  answerFromSwitch,
  answerOn,
  audioPath,
  callable,
  callDirection,
  callNote,
  dialLine,
  emptyTrunk,
  forwardOptions,
  listenProblem,
  newLine,
  portsProblem,
  registered,
  routeSummary,
  textSwitch,
  timeMark,
  trunkForm,
  trunkInput,
  trunkProblem,
  upsertItems,
  userProblem,
  voiceLines,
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

const labels = { panel: "This panel", agent: "Built-in agent", number: (n: string) => `Number ${n}` }

describe("call rows", () => {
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
    expect(callNote(call({ media: { kind: "recording", seconds: 3, peaks: [], heard: false } }))).toBe("recording")
    expect(callNote(call({ handledBy: "agent" }))).toBe("agent")
    expect(callNote(call({ handledBy: "user" }))).toBe("user")
    expect(callNote(call({ handledBy: "number" }))).toBe("number")
    expect(callNote(call({ handledBy: "panel" }))).toBeUndefined()
  })
  test("audio path escapes the id", () => {
    expect(audioPath("tc_1")).toBe("/api/v1/calls/tc_1/audio")
    expect(audioPath("../x?y")).toBe("/api/v1/calls/..%2Fx%3Fy/audio")
  })
  test("callable peers", () => {
    expect(callable("+1 (555) 010-0")).toBe(true)
    expect(callable("*100#")).toBe(true)
    expect(callable("anonymous")).toBe(false)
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

describe("agent policies", () => {
  test("the switch maps to never and unknown", () => {
    expect(answerOn("unknown")).toBe(true)
    expect(answerOn("all")).toBe(true)
    expect(answerOn("never")).toBe(false)
    expect(answerOn("")).toBe(false)
    expect(answerFromSwitch(true)).toBe("unknown")
    expect(answerFromSwitch(false)).toBe("never")
  })
})

describe("routing", () => {
  const users = [{ name: "desk" }, { name: "kitchen" }]
  test("forward options list the panel, phones and the agent", () => {
    expect(forwardOptions(users, "panel", labels).map((o) => o.value)).toEqual([
      "panel",
      "user:desk",
      "user:kitchen",
      "agent",
    ])
    expect(forwardOptions([], "", labels)).toHaveLength(2)
  })
  test("an unknown current target stays selectable", () => {
    const o = forwardOptions(users, "number:+15550100", labels)
    expect(o.at(-1)).toEqual({ value: "number:+15550100", label: "Number +15550100" })
    expect(forwardOptions([], "user:gone", labels).at(-1)).toEqual({ value: "user:gone", label: "gone" })
  })
  test("summary", () => {
    const opts = forwardOptions(users, "user:desk", labels)
    expect(routeSummary(undefined, false, opts)).toEqual({ kind: "none" })
    const base = { voice: false, forwarding: false, forwardTo: "panel", voicemail: true }
    expect(routeSummary(base, true, opts)).toEqual({ kind: "noAccount" })
    expect(routeSummary({ ...base, voice: true }, true, opts)).toEqual({ kind: "panel", voicemail: true })
    expect(routeSummary({ ...base, voice: true, forwarding: true, forwardTo: "panel" }, true, opts).kind).toBe("panel")
    expect(
      routeSummary({ ...base, voice: true, forwarding: true, forwardTo: "user:desk", voicemail: false }, true, opts),
    ).toEqual({ kind: "forward", to: "desk", voicemail: false })
  })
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
  test("phone logins", () => {
    expect(userProblem("Desk", [])).toBeUndefined()
    expect(userProblem("desk", [{ name: "desk" }])).toBe("taken")
    expect(userProblem("", [])).toBe("invalid")
    expect(userProblem("a b", [])).toBe("invalid")
    expect(userProblem("x".repeat(33), [])).toBe("invalid")
    expect(userProblem("<script>", [])).toBe("invalid")
  })
  test("registered phones", () => {
    const contact = { expires: 1, secure: false, transport: "udp" as const }
    expect(
      registered([
        { name: "desk", contacts: [contact] },
        { name: "kitchen", contacts: [] },
      ]),
    ).toEqual(["desk"])
  })
  test("network fields", () => {
    expect(listenProblem("")).toBe(false)
    expect(listenProblem(":5060")).toBe(false)
    expect(listenProblem("0.0.0.0:5060")).toBe(false)
    expect(listenProblem("[::]:5060")).toBe(false)
    expect(listenProblem("5060")).toBe(true)
    expect(listenProblem(":99999")).toBe(true)
    expect(portsProblem("40000-40199")).toBe(false)
    expect(portsProblem("40199-40000")).toBe(true)
    expect(portsProblem("80-90")).toBe(true)
    expect(portsProblem("x")).toBe(true)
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
