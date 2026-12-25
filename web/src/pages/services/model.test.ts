import { expect, test } from "bun:test"
import type { McpService, McpServiceTool, SkillApply } from "../../api/api.gen"
import {
  addedWords,
  addressOf,
  chosenTools,
  configOf,
  goodReceivers,
  inputOf,
  limitOf,
  newWords,
  onlyTo,
  pendingOf,
  placeOf,
  riskOf,
  servicePath,
  slugOf,
  stateOf,
  toolLine,
  withReceiver,
  withRights,
} from "./model"

const rights = { hosts: [], needs: [], risk: [], mutates: false }
const tool: McpServiceTool = {
  name: "mail_search",
  ready: "mail_search",
  description: "Find mail",
  input: { properties: { query: {} } },
  mutates: false,
  new: [],
  reads: ["mail"],
  rights,
  sends: [],
  state: "ready",
}
const send: McpServiceTool = {
  ...tool,
  name: "mail_send",
  ready: "mail_send",
  reads: [],
  sends: ["mail"],
  mutates: true,
}
const service: McpService = {
  name: "mail-desk",
  title: "Mail desk",
  path: "/mcp/mail-desk",
  enabled: true,
  callsToday: 0,
  keys: [],
  limits: { perMinute: 60, perDay: 2000, sendsPerDay: 20 },
  readsAndSends: true,
  schedules: [],
  tools: [tool, send],
  updated: 1,
}
const code: McpService = {
  ...service,
  file: "services/mail-desk",
  tools: [{ ...tool, ready: undefined, function: "mail-desk#find" }],
}

test("an address in Settings names a service, a part of it, or a page no service can be called", () => {
  expect(placeOf(undefined)).toEqual({ kind: "list" })
  expect(placeOf("~new")).toEqual({ kind: "new" })
  expect(placeOf("~draft-bins")).toEqual({ kind: "draft", name: "bins" })
  expect(placeOf("bins")).toEqual({ kind: "service", name: "bins", part: undefined })
  expect(placeOf("bins~tools")).toEqual({ kind: "service", name: "bins", part: "tools" })
  expect(servicePath("bins", "ask")).toBe("/settings/agents/services/bins~ask")
})

test("the name in the address follows the title", () => {
  expect(slugOf("Work calendar")).toBe("work-calendar")
  expect(slugOf("2 Büros!")).toBe("b-ros")
  expect(slugOf("12")).toBe("")
  expect(slugOf("a".repeat(31) + " b")).toBe("a".repeat(31))
})

test("a program connects at the panel's address", () => {
  expect(addressOf("/mcp/bins", "https://lab.example.net")).toBe("https://lab.example.net/mcp/bins")
  expect(JSON.parse(configOf("bins", "https://x.example/mcp/bins"))).toMatchObject({
    mcpServers: { bins: { url: "https://x.example/mcp/bins" } },
  })
})

test("the state is what the owner has to know first", () => {
  const check = { tool: "find", next: 9, ok: false, repairing: false, at: 5 }
  expect(stateOf(code)).toBe("ok")
  expect(stateOf({ ...code, check: { ...check, at: undefined } })).toBe("ok")
  expect(stateOf({ ...code, check })).toBe("fails")
  expect(stateOf({ ...code, check: { ...check, class: "away" } })).toBe("away")
  expect(stateOf({ ...code, check: { ...check, class: "owner" } })).toBe("owner")
  expect(stateOf({ ...code, check, tools: [{ ...tool, state: "waiting" }] })).toBe("waiting")
  expect(stateOf({ ...code, check, enabled: false })).toBe("off")
})

test("only a change of the service's own code waits on it", () => {
  const apply = { slug: "mail-desk", status: "pending" } as SkillApply
  expect(pendingOf(code, [apply])).toBe(apply)
  expect(pendingOf(service, [apply])).toBeUndefined()
  expect(pendingOf(code, [{ ...apply, status: "taken" }])).toBeUndefined()
})

test("new rights are said in words, hosts apart from needs", () => {
  expect(newWords({ ...tool, new: ["mail.send", "mail.example.com", "mutates"] })).toEqual([
    "Send mail",
    "Connect to mail.example.com",
    "Changes things",
  ])
  const added = ["host:a.example", "app:com.shop", "calendar.read"].map((name) => ({ name, skill: "x" }))
  expect(addedWords({ added } as unknown as SkillApply)).toEqual([
    "Open and stop com.shop",
    "Read your calendar, with titles, places and notes",
    "Connect to a.example",
  ])
})

test("risks of a tool are said in words, and allowing takes all it asks for", () => {
  const asks = { ...tool.rights, risk: ["pays"], mutates: true }
  const waits = { ...tool, state: "waiting" as const, new: ["pays", "mutates"], asks }
  expect(newWords(waits)).toEqual(["Pay", "Changes things"])
  const other = { ...tool, name: "other" }
  const body = withRights({ ...code, tools: [waits, other] }, waits)
  expect(body.tools?.map((x) => x.rights)).toEqual([asks, undefined])
})

test("a fixed value is told with its own name", () => {
  const names = { boxes: new Map([["ma_1", "me@example.net"]]) }
  expect(toolLine({ ...tool, fixed: { mailbox: "ma_1" } }, names)).toBe("Uses your mail. Mailbox: only me@example.net")
})

test("the form asks for what was chosen, and reading a mail follows the search", () => {
  const values = {
    mail_search: { mailbox: "ma_1", query: " " },
    mail_read: { mailbox: "ma_2" },
    mail_send: { to: "a@example.net, b@example.net" },
    contacts_list: { favorites: "true" },
  }
  const [search, read, sends, contacts] = chosenTools(
    ["mail_search", "mail_read", "mail_send", "contacts_list"],
    values,
  )
  expect(search?.fixed).toEqual({ mailbox: "ma_1" })
  expect(read?.fixed).toBeUndefined()
  expect(sends?.fixed).toEqual({ to: ["a@example.net", "b@example.net"] })
  expect(contacts?.fixed).toEqual({ favorites: true })
  expect(chosenTools(["mail_read"], values)[0]?.fixed).toEqual({ mailbox: "ma_2" })
  const anywhere = { ...values, mail_search: { query: "order" } }
  expect(chosenTools(["mail_search", "mail_read"], anywhere)[1]?.fixed).toEqual({ mailbox: "ma_2" })
})

test("tools from a skill stay when the others change", () => {
  const own = { ...tool, name: "find", ready: undefined, function: "bins#find" }
  expect(chosenTools([], {}, [own])).toEqual([
    { name: "find", description: "Find mail", fixed: undefined, ready: undefined, function: "bins#find" },
  ])
})

test("reading what others wrote and writing to anybody is a risk until one address is fixed", () => {
  expect(riskOf(["mail_search", "mail_send"], {})).toBe("mail from others")
  expect(riskOf(["mail_send"], {})).toBeUndefined()
  expect(riskOf(["mail_search", "mail_send"], { mail_send: { to: "a@example.net" } })).toBeUndefined()
  expect(onlyTo(service)).toBeUndefined()
  const fixed = { ...service, readsAndSends: false, tools: [tool, { ...send, sends: [], sendsTo: ["a@example.net"] }] }
  expect(onlyTo(fixed)).toBe("a@example.net")
  expect(goodReceivers("a@example.net")).toBe(true)
  expect(goodReceivers("a@example")).toBe(false)
})

test("a service from code sends no tools when it changes", () => {
  expect(inputOf(code, { enabled: false })).toMatchObject({ enabled: false, tools: [] })
  expect(inputOf(service).tools).toHaveLength(2)
  expect(withReceiver(service, "a@example.net").tools[1]?.fixed).toEqual({ to: ["a@example.net"] })
})

test("limits are whole numbers in the server's range", () => {
  expect(limitOf("perMinute", "600")).toBe(600)
  expect(limitOf("perMinute", "601")).toBeUndefined()
  expect(limitOf("perMinute", "")).toBeUndefined()
  expect(limitOf("sendsPerDay", "0")).toBe(0)
  expect(limitOf("perDay", "1.5")).toBeUndefined()
})
