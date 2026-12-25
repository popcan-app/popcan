import { expect, test } from "bun:test"
import type { AdminToken } from "../../api/api.gen"
import {
  actorOf,
  chatsWithAgent,
  cleanable,
  diskFull,
  restOfDisk,
  expiryDays,
  formatHosts,
  hookProblem,
  parseHosts,
  servesMcp,
  splitTokens,
  storageParts,
  timeZones,
  toggleEvent,
  usedPercent,
  WEBHOOK_EVENTS,
  webhookStatus,
} from "./model"

const tok = (id: string, scopes: string[], revoked?: number): AdminToken => ({
  id,
  name: `n-${id}`,
  scopes,
  created: 1,
  revoked,
  autonomous: false,
  cards: false,
  mode: "lite",
  chatRights: "token",
})

test("storage parts drop empty kinds, the largest first", () => {
  const parts = storageParts([
    { id: "database", bytes: 10 },
    { id: "traces", bytes: 0 },
    { id: "weird", bytes: 15 },
  ])
  expect(parts).toEqual([
    { id: "weird", bytes: 15 },
    { id: "database", bytes: 10 },
  ])
  expect(usedPercent(1000, 150)).toBe(85)
  expect(usedPercent(0, 0)).toBe(0)
  expect(usedPercent(10, 20)).toBe(0)
})

test("the rest of the disk is what no part counts", () => {
  const parts = [{ id: "database", bytes: 100 }]
  expect(restOfDisk({ diskTotal: 1000, diskFree: 400, parts })).toBe(500)
  expect(restOfDisk({ diskTotal: 1000, diskFree: 950, parts })).toBe(0)
  expect(diskFull({ diskTotal: 1000, diskFree: 150, threshold: 85 })).toBe(true)
  expect(diskFull({ diskTotal: 1000, diskFree: 160, threshold: 85 })).toBe(false)
})

test("only what has something to clean up is offered", () => {
  expect(
    cleanable([
      { id: "a", kind: "logs", count: 0, bytes: 9 },
      { id: "b", kind: "logs", count: 1, bytes: 0 },
    ]).map((x) => x.id),
  ).toEqual(["b"])
})

test("only lite MCP tokens that may chat have chat rights to pick", () => {
  expect(chatsWithAgent(tok("a", ["mcp.use", "agent.chat"]))).toBe(true)
  expect(chatsWithAgent(tok("b", ["mcp.use", "agent.*"]))).toBe(true)
  expect(chatsWithAgent(tok("c", ["*"]))).toBe(true)
  expect(chatsWithAgent(tok("d", ["mcp.use", "agent.read"]))).toBe(false)
  expect(servesMcp(tok("e", ["agent.chat"]))).toBe(false)
  expect(chatsWithAgent(tok("e", ["agent.chat"]))).toBe(false)
  expect(chatsWithAgent({ ...tok("f", ["mcp.use", "agent.chat"]), mode: "dev" })).toBe(false)
})

test("tokens split into MCP clients and API tokens, revoked ones hidden", () => {
  const { mcp, api, pictures } = splitTokens([
    tok("a", ["mcp.use"]),
    tok("b", ["devices.read"]),
    tok("c", ["mcp.use"], 5),
    { ...tok("d", ["widgets.picture"]), widget: "tide" },
  ])
  expect(pictures.map((x) => x.id)).toEqual(["d"])
  expect(mcp.map((x) => x.id)).toEqual(["a"])
  expect(api.map((x) => x.id)).toEqual(["b"])
  expect(expiryDays(30)).toEqual([7, 30])
  expect(expiryDays(1)).toEqual([])
})

test("audit actors", () => {
  expect(actorOf("owner", []).kind).toBe("owner")
  expect(actorOf("token:a", [tok("a", [])])).toEqual({ kind: "token", name: "n-a" })
  expect(actorOf("token:gone", [])).toEqual({ kind: "token", name: "gone" })
  expect(actorOf("agent:builtin", [])).toEqual({ kind: "other", name: "agent:builtin" })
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

test("webhook forms need a name, a plain http address and an event", () => {
  const all = [...WEBHOOK_EVENTS]
  expect(hookProblem("Chat", "https://hooks.example.com/x?t=1", all, false)).toBeUndefined()
  expect(hookProblem("Chat", "", all, true)).toBeUndefined()
  expect(hookProblem(" ", "https://example.com", all, false)).toBe("name")
  for (const url of ["", "javascript:alert(1)", "https://u:p@example.com", "https://example.com/#x", "nope"])
    expect(hookProblem("Chat", url, all, false)).toBe("url")
  expect(hookProblem("Chat", "https://example.com", [], false)).toBe("events")
})

test("webhook events keep their order and the tone follows failures", () => {
  expect(toggleEvent(["backup.failed"], "task.failed", true)).toEqual(["task.failed", "backup.failed"])
  expect(toggleEvent(["backup.failed"], "backup.failed", false)).toEqual([])
  const w = { id: "h", name: "Chat", host: "example.com", events: [], enabled: true, failures: 0, pending: 0 }
  expect(webhookStatus(w)).toBe("off")
  expect(webhookStatus({ ...w, lastOk: 1 })).toBe("ok")
  expect(webhookStatus({ ...w, failures: 2 })).toBe("warn")
  expect(webhookStatus({ ...w, enabled: false, failures: 2 })).toBe("off")
})
