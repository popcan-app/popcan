import { expect, test } from "bun:test"
import type { AdminToken } from "../api/api.gen"
import {
  actorOf,
  cleanable,
  cleanupKind,
  expiryDays,
  formatHosts,
  parseHosts,
  splitTokens,
  storageParts,
  timeZones,
  usedPercent,
} from "./settings-model"

const tok = (id: string, scopes: string[], revoked?: number): AdminToken => ({
  id,
  name: `n-${id}`,
  scopes,
  created: 1,
  revoked,
})

test("storage parts drop empty kinds and keep known tones", () => {
  const parts = storageParts([
    { id: "database", bytes: 10 },
    { id: "logs", bytes: 0 },
    { id: "weird", bytes: 5 },
  ])
  expect(parts).toEqual([
    { id: "database", bytes: 10, tone: "primary" },
    { id: "weird", bytes: 5, tone: "muted" },
  ])
  expect(usedPercent(1000, 150)).toBe(85)
  expect(usedPercent(0, 0)).toBe(0)
  expect(usedPercent(10, 20)).toBe(0)
})

test("cleanup kinds are a closed list", () => {
  expect(cleanupKind("recordings")).toBe("recordings")
  expect(cleanupKind("<img>")).toBe("other")
  expect(
    cleanable([
      { id: "a", kind: "logs", count: 0, bytes: 9 },
      { id: "b", kind: "logs", count: 1, bytes: 0 },
    ]).map((x) => x.id),
  ).toEqual(["b"])
})

test("tokens split into MCP clients and API tokens, revoked ones hidden", () => {
  const { mcp, api } = splitTokens([tok("a", ["mcp.use"]), tok("b", ["devices.read"]), tok("c", ["mcp.use"], 5)])
  expect(mcp.map((x) => x.id)).toEqual(["a"])
  expect(api.map((x) => x.id)).toEqual(["b"])
  expect(expiryDays(30)).toEqual([7, 30])
  expect(expiryDays(1)).toEqual([])
})

test("audit actors", () => {
  expect(actorOf("owner", []).kind).toBe("owner")
  expect(actorOf("token:a", [tok("a", [])])).toEqual({ kind: "token", name: "n-a" })
  expect(actorOf("token:gone", [])).toEqual({ kind: "token", name: "gone" })
  expect(actorOf("", []).kind).toBe("other")
})

test("hosts list parses, dedupes, caps and refuses hostile input", () => {
  const { hosts, invalid } = parseHosts(
    "API.example.com, api.example.com\n*.example.org  bad_host  http://x.example  ‮evil.example ",
  )
  expect(hosts).toEqual(["api.example.com", "*.example.org"])
  expect(invalid).toEqual(["bad_host", "http://x.example", "‮evil.example"])
  expect(parseHosts(Array.from({ length: 300 }, (_, i) => `h${i}.example`).join(" ")).hosts).toHaveLength(100)
  expect(parseHosts("a".repeat(300)).invalid).toHaveLength(1)
  expect(formatHosts("b.example,a.example")).toBe("b.example\na.example")
  expect(parseHosts("").hosts).toEqual([])
  expect(parseHosts("* **").hosts).toEqual(["*"])
})

test("time zones keep the current value", () => {
  expect(timeZones("Mars/Base", ["UTC"])).toEqual(["Mars/Base", "UTC"])
  expect(timeZones("", ["UTC"])).toEqual(["UTC"])
})
