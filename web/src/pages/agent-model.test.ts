import { expect, test } from "bun:test"
import { toolJson } from "@popcan/ui"
import type { AgentStatus, ChatToolCall, ModelConnection, Setting } from "../api/api.gen"
import {
  chatPollMs,
  chatSaid,
  agentsToAdd,
  addToDraft,
  chatPath,
  chatPick,
  chatRoute,
  firstChat,
  connectionsFor,
  connStatus,
  currencyCode,
  draftProblem,
  emptyDraft,
  emptyPick,
  hostList,
  mcpTokenScopes,
  modelNameOk,
  parseBudget,
  parseLimit,
  problemOf,
  PROVIDERS,
  providerKey,
  riskyMode,
  ruleCount,
  settingMap,
  toMessages,
  toolOutput,
  withProvider,
  type Role,
  startedDraft,
  unsent,
  withDraft,
} from "./agent-model"

const notes = { cut: "[cut]", images: (n: number) => `[${n} images]` }

const base: AgentStatus = {
  enabled: true,
  consent: true,
  provider: "anthropic",
  model: "claude-sonnet-5-5",
  connection: "c1",
  connectionName: "Main",
  connections: 1,
  popcanRules: "",
  approvalMinutes: 10,
  ready: true,
  dailyBudget: 100,
  tokensToday: 0,
  running: 0,
  scopes: [],
  tools: [],
}

test("problems are named in the order the server checks them", () => {
  const cases: [Partial<AgentStatus>, ReturnType<typeof problemOf>][] = [
    [{}, undefined],
    [{ ready: false, enabled: false, consent: false }, "disabled"],
    [{ ready: false, consent: false, connections: 0 }, "consent"],
    [{ ready: false, connections: 0, connection: "" }, "key"],
    [{ ready: false, tokensToday: 100 }, "budget"],
    [{ ready: false }, "other"],
  ]
  for (const [patch, want] of cases) expect(problemOf({ ...base, ...patch })).toBe(want)
})

const conn: ModelConnection = {
  id: "c1",
  name: "Main",
  kind: "model",
  provider: "anthropic",
  model: "claude-sonnet-5-5",
  keySet: true,
  default: true,
  testOk: false,
  createdAt: 1,
}

test("a connection is an error only without a key or after a failed test", () => {
  expect(connStatus(conn)).toBe("connected")
  expect(connStatus({ ...conn, keySet: false })).toBe("error")
  expect(connStatus({ ...conn, testedAt: 5, testOk: false })).toBe("error")
  expect(connStatus({ ...conn, testedAt: 5, testOk: true })).toBe("connected")
})

test("a chat uses its picked connection, or the default when that one is gone", () => {
  const other = { ...conn, id: "c2", default: false }
  expect(chatPick([conn, other], "c2")?.id).toBe("c2")
  expect(chatPick([conn, other], "gone")?.id).toBe("c1")
  expect(chatPick(undefined, "c2")).toBeUndefined()
})

test("connection drafts name the first field that is wrong", () => {
  const ok = { ...emptyDraft, name: "Main", apiKey: "test-key" }
  expect(draftProblem(ok)).toBeUndefined()
  expect(draftProblem({ ...ok, name: " " })).toBe("name")
  expect(draftProblem({ ...ok, model: "a b" })).toBe("model")
  expect(draftProblem({ ...ok, apiKey: "a b" })).toBe("key")
  for (const baseUrl of ["javascript:alert(1)", "https://u:p@example.com", "https://example.com/?a=1", "nope"])
    expect(draftProblem({ ...ok, baseUrl })).toBe("baseUrl")
  expect(draftProblem({ ...ok, baseUrl: "https://gateway.example.com/v1" })).toBeUndefined()
})

test("a server of the owner needs an address and may have no key", () => {
  const own = { ...withProvider(emptyDraft, "compatible"), name: "Home", model: "qwen3" }
  expect(draftProblem(own)).toBe("address")
  expect(draftProblem({ ...own, baseUrl: "http://192.168.1.20:11434/v1" })).toBeUndefined()
  expect(draftProblem({ ...own, baseUrl: "http://nas.lan", apiKey: "a b" })).toBe("key")
  for (const p of ["openai", "gemini", "anthropic"] as const)
    expect(draftProblem({ ...withProvider(own, p), model: "m" })).toBe("key")
  expect(connStatus({ ...conn, provider: "compatible", keySet: false })).toBe("connected")
})

test("another provider starts with its own model", () => {
  const d = withProvider({ ...emptyDraft, name: "Main" }, "openai")
  expect([d.name, d.model]).toEqual(["Main", ""])
  expect(withProvider({ ...d, model: "x" }, "openai").model).toBe("x")
  expect(withProvider(d, "anthropic").model).toBe(emptyDraft.model)
  for (const p of PROVIDERS) expect(providerKey(p)).toBe(`agentp.provider.${p}`)
  expect(providerKey("claude-code")).toBeUndefined()
})

test("roles offer the connections that can do them", () => {
  const list = [
    { ...conn, id: "claude" },
    { ...conn, id: "gpt", provider: "openai" },
    { ...conn, id: "home", provider: "compatible" },
    { ...conn, id: "cli", kind: "external" as const, provider: "claude-code" },
  ]
  const ids = (role: Role) => connectionsFor(role, list).map((c) => c.id)
  expect(ids("agent")).toEqual(["claude", "gpt", "home", "cli"])
  expect(ids("fast")).toEqual(["claude", "gpt", "home"])
  expect(ids("vision")).toEqual(["claude", "gpt", "home"])
  for (const role of ["image", "stt", "tts", "embedding"] as const) {
    expect(ids(role)).toEqual(["gpt", "home"])
    expect(emptyPick(role)).toBe("agentp.role.none")
  }
  expect(emptyPick("agent")).toBeUndefined()
  expect(emptyPick("fast")).toBe("agentp.role.sameAsAgent")
})

const setting = (key: string, value: string): Setting => ({
  key,
  value,
  kind: "bool",
  default: "",
  group: "approvals",
  isSet: true,
})

test("limits and currencies", () => {
  for (const [text, want] of [
    ["20", "20"],
    [" 0 ", "0"],
    ["007", "7"],
    ["1000001", undefined],
    ["-1", undefined],
    ["2.5", undefined],
    ["", undefined],
  ] as const)
    expect(parseLimit(text)).toBe(want)
  expect(currencyCode(" eur ")).toBe("EUR")
  expect(currencyCode("EURO")).toBeUndefined()
})

const mode = (auto: string, block: string) =>
  riskyMode(
    new Map(Object.entries({ "approvals.auto": auto, "agent.blockRisky": block }).map(([k, v]) => [k, setting(k, v)])),
  )

test("rules and the approval mode", () => {
  expect(ruleCount("one\n\n  \ntwo")).toBe(2)
  expect(mode("true", "false")).toBe("auto")
  expect(mode("false", "false")).toBe("ask")
  expect(mode("true", "true")).toBe("block")
  expect(riskyMode(new Map())).toBe("ask")
})

test("chat items become thread messages", () => {
  const m = toMessages(
    [
      { id: "1.0", role: "you", text: "hi", at: 1 },
      { id: "2.0", role: "tool", at: 2, tool: { name: "device_status", status: "ok", summary: "running" } },
      { id: "2.1", role: "tool", at: 2 },
      { id: "3.0", role: "agent", text: "done", at: 3 },
      { id: "4.0", role: "client", text: "more", at: 4 },
    ],
    (at) => `t${at}`,
    notes,
  )
  expect(m.map((x) => x.role)).toEqual(["you", "tool", "agent", "agent", "you"])
  expect(m[1]?.tool?.name).toBe("device_status")
  expect(m[1]?.tool?.result).toBeUndefined()
  expect(m[2]?.text).toBe("")
  expect(m[3]?.time).toBe("t3")
})

const call = (tool: Partial<ChatToolCall>): ChatToolCall => ({ name: "x", status: "ok", ...tool })

test("tool output goes to the result, or to the error of a failed call, with notes for cuts and images", () => {
  const cases: [ChatToolCall, ReturnType<typeof toolOutput>][] = [
    [call({}), {}],
    [call({ output: '{"a":1}' }), { result: '{"a":1}' }],
    [call({ output: "denied", status: "error" }), { error: "denied" }],
    [call({ output: "abc", cut: true }), { result: "[cut]\nabc" }],
    [call({ images: 2 }), { result: "[2 images]" }],
    [call({ output: "shot", images: 1, cut: true }), { result: "[cut]\n[1 images]\nshot" }],
    [call({ output: "<b>x</b>" }), { result: "<b>x</b>" }],
  ]
  for (const [tool, want] of cases) expect(toolOutput(tool, notes)).toEqual(want)
})

test("the cut and images notes survive the kit's clipping of a full 8 KiB output", () => {
  for (const output of ["a".repeat(8192), `{"a":"${"b".repeat(8184)}"}`]) {
    const { result } = toolOutput(call({ output, cut: true, images: 3 }), notes)
    const shown = toolJson(result).text
    expect(shown.startsWith("[cut]\n[3 images]\n")).toBe(true)
  }
})

test("settings map and budget input", () => {
  expect(settingMap(undefined).size).toBe(0)
  expect(parseBudget(" 2000000 ")).toBe(2_000_000)
  for (const bad of ["", "-1", "1.5", "1e9", "99999999999"]) expect(parseBudget(bad)).toBeUndefined()
})

test("MCP tokens always carry mcp.use and only known scopes", () => {
  expect(mcpTokenScopes([], "dev")).toEqual(["mcp.use"])
  expect(mcpTokenScopes(["skills.read", "skills.read", "mcp.use", "stash.read"], "dev")).toEqual([
    "mcp.use",
    "skills.read",
  ])
  expect(mcpTokenScopes(["agent.chat", "devices.control", "stash.read"], "lite")).toEqual([
    "mcp.use",
    "agent.chat",
    "devices.control",
  ])
  expect(mcpTokenScopes(["agent.chat"], "dev")).toEqual(["mcp.use"])
})

const ext: ModelConnection = {
  ...conn,
  id: "ext_1",
  name: "Some agent",
  kind: "external",
  keySet: false,
  state: "ready",
}

test("an external agent's card follows its state, not a key", () => {
  for (const [patch, want] of [
    [{}, "connected"],
    [{ state: "installing" }, "signing"],
    [{ state: "sign-in" }, "signin"],
    [{ state: "error" }, "error"],
    [{ state: "off" }, "off"],
    [{ testedAt: 5, testOk: false }, "error"],
    [{ testedAt: 5, testOk: true }, "connected"],
  ] as const)
    expect(connStatus({ ...ext, ...patch })).toBe(want)
})

test("an external agent that is not ready is its own problem", () => {
  const s = { ...base, ready: false }
  expect(problemOf(s, { ...ext, state: "sign-in" })).toBe("external")
  expect(problemOf(s, ext)).toBe("other")
  expect(problemOf(s, conn)).toBe("other")
  expect(problemOf(base, { ...ext, state: "sign-in" })).toBeUndefined()
})

test("a chat never moves from a removed external agent to the default", () => {
  expect(chatPick([conn], "ext_gone")).toBeUndefined()
  expect(chatPick([conn, ext], "ext_1")?.id).toBe("ext_1")
})

test("model names and agents to add", () => {
  for (const [name, want] of [
    ["", true],
    ["sonnet", true],
    ["claude-opus-5-5[1m]", false],
    ["--flag", false],
    ["a b", false],
  ] as const)
    expect(modelNameOk(name)).toBe(want)
  const a = {
    id: "a",
    name: "A",
    vendor: "V",
    version: "1",
    termsUrl: "",
    pickModel: true,
    hosts: [],
    models: [],
    connected: true,
  }
  expect(agentsToAdd([a, { ...a, id: "b", connected: false }]).map((x) => x.id)).toEqual(["b"])
  expect(agentsToAdd(undefined)).toEqual([])
})

test("chat routes", () => {
  const cases: [string | undefined, string, string | undefined][] = [
    [undefined, "/agent", undefined],
    ["", "/agent/new", ""],
    ["chat_1", "/agent/chat_1", "chat_1"],
    ["a b/c", "/agent/a%20b%2Fc", "a b/c"],
  ]
  for (const [id, path, back] of cases) {
    expect(chatPath(id)).toBe(path)
    const param = path.split("/")[2]
    expect(chatRoute(param === undefined ? undefined : decodeURIComponent(param))).toBe(back)
  }
})

test("the hosts of an agent read as a sentence", () => {
  expect(hostList(["github.com", "api.github.com", ".githubcopilot.com"], "en")).toBe(
    "github.com, api.github.com, and *.githubcopilot.com",
  )
  expect(hostList(["chatgpt.com"], "en")).toBe("chatgpt.com")
})

test("chatSaid puts waiting for the owner first", () => {
  expect(chatSaid("running", 1)).toBe("waits")
  expect(chatSaid("running", 0)).toBe("working")
  expect(chatSaid("failed", 0)).toBe("failed")
  expect(chatSaid("idle", 0)).toBe("replied")
})

test("a chat is read often only while no stream tells that it changed", () => {
  expect(chatPollMs(false, false, false)).toBe(0)
  expect(chatPollMs(false, false, true)).toBe(0)
  expect(chatPollMs(true, false, false)).toBe(1500)
  expect(chatPollMs(false, true, false)).toBe(5000)
  expect(chatPollMs(true, true, true)).toBe(15_000)
  expect(chatPollMs(true, false, true)).toBe(15_000)
})

test("an address without a chat opens the newest, and a deleted chat is not opened again", () => {
  expect(firstChat([{ id: "b" }, { id: "a" }])).toBe("b")
  expect(firstChat([{ id: "b" }, { id: "a" }], "b")).toBe("a")
  expect(firstChat([{ id: "b" }], "b")).toBe("")
  expect(chatPath(firstChat([]))).toBe("/agent/new")
})

test("every chat keeps its own draft", () => {
  let drafts = withDraft(withDraft({}, "a", "for a"), "", "for a new one")
  drafts = addToDraft(drafts, "a", "too")
  expect(drafts).toEqual({ a: "for a too", "": "for a new one" })
  expect(addToDraft({}, "b", "said")).toEqual({ b: "said" })
  expect(withDraft(drafts, "a", "")).toEqual({ "": "for a new one" })
  expect(unsent({}, "a", "lost")).toEqual({ a: "lost" })
  expect(unsent({ a: "next" }, "a", "lost")).toEqual({ a: "lost\nnext" })
})

test("words typed while a new chat starts go on in that chat", () => {
  expect(startedDraft({ "": "and more", a: "x" }, "b")).toEqual({ a: "x", b: "and more" })
  expect(startedDraft({ a: "x" }, "b")).toEqual({ a: "x" })
})
