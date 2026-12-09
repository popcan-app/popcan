import { expect, test } from "bun:test"
import type { HomeWidget, ServerStats } from "../api/api.gen"
import {
  MAX_PROMPT,
  actionsOf,
  agentPath,
  needsLook,
  promptOf,
  refOf,
  serverCount,
  serverView,
  skillOf,
  skillPath,
} from "./home-model"

const widget = (over: Partial<HomeWidget>): HomeWidget => ({
  id: "agents:w",
  source: "agents",
  title: "W",
  icon: "star",
  accent: "ok",
  size: "s",
  tone: "plain",
  by: "skill:greenleaf",
  hidden: false,
  builtin: false,
  body: { kind: "text" },
  ...over,
})

test("refs follow the server's slug and function rules", () => {
  expect(refOf("greenleaf#activate")).toEqual({ slug: "greenleaf", fn: "activate" })
  for (const bad of [
    undefined,
    "",
    "greenleaf",
    "greenleaf#meta",
    "types#x",
    "Green#x",
    "green-#x",
    "g#9x",
    "javascript:alert(1)#x",
    "../x#y",
    "a#b#c",
    `a#${"x".repeat(65)}`,
  ])
    expect(refOf(bad)).toBeUndefined()
})

test("the agent prompt is capped, trimmed and encoded", () => {
  expect(agentPath("  ")).toBe("/agent")
  expect(agentPath("Change “Steps” & co")).toBe(`/agent?prompt=${encodeURIComponent("Change “Steps” & co")}`)
  const long = agentPath("x".repeat(MAX_PROMPT + 50))
  expect(promptOf(new URLSearchParams(long.split("?")[1]))?.length).toBe(MAX_PROMPT)
  expect(promptOf(new URLSearchParams("prompt=%20%20"))).toBeUndefined()
  expect(promptOf(new URLSearchParams(""))).toBeUndefined()
})

test("skill paths only for valid slugs", () => {
  expect(skillPath("greenleaf")).toBe("/skills/greenleaf")
  expect(skillPath("../admin")).toBeUndefined()
  expect(skillPath(undefined)).toBeUndefined()
  expect(skillOf("greenleaf/index.ts")).toBe("greenleaf")
  expect(skillOf("")).toBeUndefined()
  expect(skillOf("Bad")).toBeUndefined()
})

test("built-in widgets cannot be asked about or opened as skills", () => {
  expect(actionsOf(widget({ skill: "greenleaf" }))).toEqual({ ask: true, openSkill: "/skills/greenleaf" })
  expect(actionsOf(widget({ by: "agent" }))).toEqual({ ask: true, openSkill: undefined })
  expect(actionsOf(widget({ builtin: true, skill: "greenleaf" }))).toEqual({ ask: false, openSkill: undefined })
})

test("needs-you items get a tone and icon by kind", () => {
  expect(needsLook({ kind: "approval" })).toEqual({ tone: "agent", icon: "shield" })
  expect(needsLook({ kind: "question" })).toEqual({ tone: "primary", icon: "key" })
  expect(needsLook({ kind: "message" })).toEqual({ tone: "ok", icon: "chat" })
  expect(needsLook({ kind: "info" })).toEqual({ tone: "neutral", icon: "bell" })
})

const stats = (over: Partial<ServerStats>): ServerStats => ({
  available: true,
  cpu: [10, 20],
  cpuNow: 20,
  memoryUsed: 8 * 1024 ** 3,
  memoryTotal: 16 * 1024 ** 3,
  diskUsed: 79 * 1024 ** 3,
  diskTotal: 100 * 1024 ** 3,
  uptimeSec: 21 * 86_400 + 5,
  tempC: 54.4,
  ...over,
})

test("server stats become card values", () => {
  expect(serverView(stats({ available: false }))).toBeUndefined()
  const v = serverView(stats({}))
  expect(v).toEqual({
    cpu: [10, 20],
    cpuNow: 20,
    memory: { used: 8, total: 16 },
    disk: { used: 79, total: 100 },
    diskPercent: 79,
    diskWarn: true,
    uptimeDays: 21,
    uptimeHours: undefined,
    temperature: 54,
  })
  const fresh = serverView(
    stats({ uptimeSec: 7200, diskUsed: 10 * 1024 ** 3, tempC: 0, cpu: [Number.NaN, 5], cpuNow: Number.NaN }),
  )
  expect(fresh?.uptimeDays).toBeUndefined()
  expect(fresh?.uptimeHours).toBe(2)
  expect(fresh?.diskWarn).toBe(false)
  expect(fresh?.temperature).toBeUndefined()
  expect(fresh?.cpu).toEqual([5])
  expect(fresh?.cpuNow).toBe(0)
  expect(serverView(stats({ diskTotal: 0, diskUsed: 0, memoryTotal: -1 }))?.disk).toEqual({ used: 0, total: 0 })
})

const server = (id: string) => ({ id, name: id, role: "member", short: id, address: "", addedAt: "", epoch: 0 })

test("the server count includes this server once", () => {
  expect(serverCount(undefined)).toBe(1)
  expect(
    serverCount({ id: "a", short: "a", publicKey: "", relay: "off", rotating: false, keySince: "", servers: [] }),
  ).toBe(1)
  expect(
    serverCount({
      id: "a",
      short: "a",
      publicKey: "",
      relay: "off",
      rotating: false,
      keySince: "",
      servers: [server("a"), server("b"), server("c")],
    }),
  ).toBe(3)
})
