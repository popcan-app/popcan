import { expect, test } from "bun:test"
import type { AgentStatus } from "../api/api.gen"
import { backendStatus, mcpTokenScopes, parseBudget, problemOf, settingMap, toMessages } from "./agent-model"

const base: AgentStatus = {
  enabled: true,
  consent: true,
  provider: "anthropic",
  model: "claude-sonnet-5-5",
  keySet: true,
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
    [{ ready: false, consent: false, keySet: false }, "consent"],
    [{ ready: false, provider: "none" }, "provider"],
    [{ ready: false, provider: "openai-compatible", keySet: false }, "provider"],
    [{ ready: false, keySet: false }, "key"],
    [{ ready: false, tokensToday: 100 }, "budget"],
    [{ ready: false }, "other"],
  ]
  for (const [patch, want] of cases) expect(problemOf({ ...base, ...patch })).toBe(want)
})

test("backend card status", () => {
  expect(backendStatus(undefined)).toBe("off")
  expect(backendStatus(base)).toBe("connected")
  expect(backendStatus({ ...base, enabled: false, ready: false })).toBe("off")
  expect(backendStatus({ ...base, ready: false, keySet: false })).toBe("signin")
  expect(backendStatus({ ...base, ready: false, tokensToday: 500 })).toBe("error")
})

test("chat items become thread messages", () => {
  const m = toMessages(
    [
      { id: "1.0", role: "you", text: "hi", at: 1 },
      { id: "2.0", role: "tool", at: 2, tool: { name: "devices_list", status: "ok", summary: "2 devices" } },
      { id: "2.1", role: "tool", at: 2 },
      { id: "3.0", role: "agent", text: "done", at: 3 },
    ],
    (at) => `t${at}`,
  )
  expect(m.map((x) => x.role)).toEqual(["you", "tool", "agent", "agent"])
  expect(m[1]?.tool?.name).toBe("devices_list")
  expect(m[2]?.text).toBe("")
  expect(m[3]?.time).toBe("t3")
})

test("settings map and budget input", () => {
  expect(settingMap(undefined).size).toBe(0)
  expect(parseBudget(" 2000000 ")).toBe(2_000_000)
  for (const bad of ["", "-1", "1.5", "1e9", "99999999999"]) expect(parseBudget(bad)).toBeUndefined()
})

test("MCP tokens always carry mcp.use and only known scopes", () => {
  expect(mcpTokenScopes([])).toEqual(["mcp.use"])
  expect(mcpTokenScopes(["skills.read", "skills.read", "mcp.use", "stash.read"])).toEqual(["mcp.use", "skills.read"])
})
