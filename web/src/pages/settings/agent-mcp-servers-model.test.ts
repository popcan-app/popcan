import { describe, expect, test } from "bun:test"
import type { ExternalServer } from "../../api/api.gen"
import {
  draftOk,
  EMPTY_DRAFT,
  failureKey,
  overLimit,
  schemaText,
  serverNameOk,
  serverStatus,
  serverUrlOk,
  toolUse,
  toolPatch,
} from "./agent-mcp-servers-model"

const tool = {
  name: "find",
  title: "",
  description: "",
  schema: {},
  hash: "h1",
  enabled: true,
  mutates: true,
  ask: true,
  state: "ok" as const,
  offered: true,
}

const server = (over: Partial<ExternalServer>): ExternalServer => ({
  id: "mcps_1",
  name: "notes",
  url: "https://notes.example.com/mcp",
  auth: "none",
  private: false,
  reach: "chat",
  enabled: true,
  checkedAt: 1,
  tools: [],
  ...over,
})

describe("MCP servers", () => {
  test("takes the names agents see", () => {
    for (const ok of ["a", "notes", "gh-2", "abcdefghijkl"]) expect(serverNameOk(ok)).toBe(true)
    for (const bad of ["", "Notes", "2gh", "a_b", "abcdefghijklm", "a b"]) expect(serverNameOk(bad)).toBe(false)
  })

  test("takes https, and http only on the home network", () => {
    expect(serverUrlOk("https://example.com/mcp", false)).toBe(true)
    expect(serverUrlOk("http://192.168.1.5:8080/mcp", false)).toBe(false)
    expect(serverUrlOk("http://192.168.1.5:8080/mcp", true)).toBe(true)
    for (const bad of ["", "example.com", "ftp://example.com", "https://u:p@example.com", "https://example.com/#x"])
      expect(serverUrlOk(bad, true)).toBe(false)
  })

  test("needs a token for bearer sign-in", () => {
    const d = { ...EMPTY_DRAFT, name: "notes", url: "https://example.com/mcp" }
    expect(draftOk(d)).toBe(true)
    expect(draftOk({ ...d, auth: "bearer" })).toBe(false)
    expect(draftOk({ ...d, auth: "bearer", token: "t" })).toBe(true)
    expect(draftOk({ ...d, auth: "oauth" })).toBe(true)
  })

  test("says what a server needs", () => {
    expect(serverStatus(server({ enabled: false, error: "reach" }))).toBe("off")
    expect(serverStatus(server({ error: "reach" }))).toBe("error")
    expect(serverStatus(server({ checkedAt: 0 }))).toBe("never")
    expect(serverStatus(server({ tools: [{ ...tool, state: "changed" }] }))).toBe("waiting")
    expect(serverStatus(server({ tools: [{ ...tool, state: "ok" }] }))).toBe("ok")
  })

  test("names every failure with a string of its own", () => {
    expect(failureKey("auth")).toBe("agentp.mcpServers.failure.auth")
    expect(failureKey("sign-in")).toBe("agentp.mcpServers.failure.signIn")
    expect(failureKey("too-large")).toBe("agentp.mcpServers.failure.tooLarge")
    expect(failureKey(undefined)).toBe("agentp.mcpServers.failure.failed")
  })

  test("says when chats do not get a tool past the limit", () => {
    expect(overLimit(server({}), { ...tool, offered: false })).toBe(true)
    expect(overLimit(server({}), tool)).toBe(false)
    expect(overLimit(server({ enabled: false }), { ...tool, offered: false })).toBe(false)
    expect(overLimit(server({}), { ...tool, enabled: false, offered: false })).toBe(false)
    expect(overLimit(server({}), { ...tool, state: "new", offered: false })).toBe(false)
    expect(overLimit(server({ reach: "runtime" }), { ...tool, offered: false })).toBe(false)
    expect(overLimit(server({ reach: "both" }), { ...tool, offered: false })).toBe(true)
  })

  test("shows the schema the owner allows", () => {
    expect(schemaText({ type: "object", properties: { q: { type: "string" } } })).toBe(
      '{\n  "type": "object",\n  "properties": {\n    "q": {\n      "type": "string"\n    }\n  }\n}',
    )
    expect(schemaText(undefined)).toBe("{}")
  })
})

test("one word stands for whether a tool is on and asks", () => {
  for (const use of ["ask", "free"] as const) {
    const patch = toolPatch(use)
    expect(toolUse({ enabled: patch.enabled, ask: patch.ask ?? false })).toBe(use)
  }
  expect(toolUse({ enabled: false, ask: true })).toBe("off")
  expect(toolPatch("off")).toEqual({ enabled: false })
})
