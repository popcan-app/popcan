import { describe, expect, test } from "bun:test"
import type { ExternalServer } from "../api/api.gen"
import { draftOk, EMPTY_DRAFT, serverNameOk, serverStatus, serverUrlOk } from "./agent-mcp-servers-model"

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
  })

  test("says what a server needs", () => {
    const tool = {
      name: "find",
      description: "",
      schema: {},
      enabled: true,
      mutates: true,
      ask: true,
    }
    expect(serverStatus(server({ enabled: false, error: "x" }))).toBe("off")
    expect(serverStatus(server({ error: "the MCP server cannot be reached" }))).toBe("error")
    expect(serverStatus(server({ checkedAt: 0 }))).toBe("never")
    expect(serverStatus(server({ tools: [{ ...tool, state: "changed" }] }))).toBe("waiting")
    expect(serverStatus(server({ tools: [{ ...tool, state: "ok" }] }))).toBe("ok")
  })
})
