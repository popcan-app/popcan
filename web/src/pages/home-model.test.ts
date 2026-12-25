import { expect, test } from "bun:test"
import type { HomeWidget, ServerStats, TapAnswer } from "../api/api.gen"
import {
  MAX_PROMPT,
  actionFields,
  actionTarget,
  actionsOf,
  failingLabels,
  widgetOf,
  agentPath,
  needsLook,
  openedPage,
  openedRun,
  promptOf,
  refOf,
  serverView,
  skillOf,
  skillPath,
  tapNotice,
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

test("a new chat starts on Home, with the prompt capped, trimmed and encoded", () => {
  expect(agentPath("  ")).toBe("/?prompt=")
  expect(agentPath("Change “Steps” & co")).toBe(`/?prompt=${encodeURIComponent("Change “Steps” & co")}`)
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

const definition = {
  version: 1,
  id: "promos",
  title: "Promos",
  blocks: [
    { type: "stat", value: "12", delta: "+3" },
    {
      type: "row",
      blocks: [
        {
          type: "button",
          label: "Top up",
          action: "card#topup",
          fields: [
            { kind: "number", name: "amount", label: "Amount", min: 1 },
            { kind: "select", name: "card", label: "Card", options: [{ value: "a", label: "A" }] },
          ],
        },
      ],
    },
    { type: "shortcuts", items: [{ id: "s", label: "Claim", icon: "gift", action: "card#claim" }] },
    { type: "gallery", items: [{ id: "g", label: "Cart", action: "run_abcdefghijklmnop" }] },
    { type: "cta", icon: "zap", text: "Open", label: "Go", action: "https://example.com" },
  ],
}

test("agent widgets parse their definition, built-in ones never do", () => {
  expect(widgetOf(widget({ definition: definition as HomeWidget["definition"] }))?.blocks).toHaveLength(5)
  expect(widgetOf(widget({ builtin: true, definition: definition as HomeWidget["definition"] }))).toBeUndefined()
  expect(widgetOf(widget({}))).toBeUndefined()
  expect(widgetOf(widget({ definition: { version: 2 } as unknown as HomeWidget["definition"] }))).toBeUndefined()
})

test("actions have a name, a form and the skill it goes to, or are nothing", () => {
  const w = widgetOf(widget({ definition: definition as HomeWidget["definition"] }))
  if (!w) throw new Error("no widget")
  const run = actionTarget(w, "card#topup", "blocks.1.blocks.0")
  expect(run).toMatchObject({ label: "Top up", skill: "card" })
  expect(run?.fields.map((f) => f.kind)).toEqual(["number", "select"])
  expect(actionTarget(w, "card#claim", "blocks.2")).toEqual({ skill: "card", label: "Claim", fields: [] })
  expect(actionTarget(w, "run_abcdefghijklmnop", "blocks.3")).toEqual({ label: "Cart", fields: [], skill: undefined })
  expect(actionTarget(w, "https://example.com", "blocks.4")).toBeUndefined()
  expect(actionTarget(w, "card#topup", "blocks.2")).toBeUndefined()
  expect(actionTarget(w, "card#topup", "blocks.9")).toBeUndefined()
})

test("only a page of the panel or a run is opened", () => {
  expect(openedPage({ outcome: "open", open: "/wallet" })).toBe("/wallet")
  expect(openedPage({ outcome: "open", open: "/pages/docs/scan?mode=qr" })).toBe("/pages/docs/scan?mode=qr")
  for (const open of ["https://example.com", "//example.com", "/a/../b", "", undefined, "/pages/docs/scan?b=1&a=2"])
    expect(openedPage({ outcome: "open", open })).toBeUndefined()
  expect(openedPage({ outcome: "refused", open: "/wallet" })).toBeUndefined()
  expect(openedRun({ outcome: "open", run: "run_abcdefghijklmnop" })).toBe("run_abcdefghijklmnop")
  expect(openedRun({ outcome: "open", run: "../x" })).toBeUndefined()
  expect(openedRun({ outcome: "started", run: "run_abcdefghijklmnop" })).toBeUndefined()
})

const say = (answer: TapAnswer, shows = false) => tapNotice({ kind: "answer", answer }, "Order", shows)

test("the owner hears what the card does not show", () => {
  expect(say({ outcome: "started" })).toEqual({ ok: true, text: "Order started" })
  expect(say({ outcome: "started" }, true)).toBeUndefined()
  expect(say({ outcome: "done" })).toBeUndefined()
  expect(say({ outcome: "confirm", inbox: "inb_1" })).toMatchObject({ ok: true, inbox: "inb_1" })
  expect(say({ outcome: "stale", reason: "changed" })).toMatchObject({ ok: false })
  for (const reason of [
    "changed",
    "input",
    "nothing_to_undo",
    "limit",
    "not_approved",
    "paused",
    "busy",
    "gone",
    "failed",
    "lost",
    "denied",
  ] as const) {
    const notice = say({ outcome: "refused", reason }, true)
    expect(notice?.ok).toBe(false)
    expect(notice?.text).toContain("Order")
    expect(notice?.text).not.toContain("home.tap")
  }
  expect(tapNotice({ kind: "lost" }, "Order", true)?.text).toContain("not known")
  expect(tapNotice({ kind: "failed" }, "Order", true)?.ok).toBe(false)
})

test("failing actions are named by their labels", () => {
  const w = widgetOf(widget({ definition: definition as HomeWidget["definition"] }))
  if (!w) throw new Error("no widget")
  expect(failingLabels(w, ["card#claim", "card#topup", "nope#x"])).toEqual(["Top up", "Claim"])
  expect(failingLabels(w, undefined)).toEqual([])
})

test("select fields without options are dropped", () => {
  expect(
    actionFields([
      { kind: "select", name: "x", label: "X" },
      { kind: "switch", name: "y", label: "Y" },
    ]),
  ).toEqual([{ kind: "switch", name: "y", label: "Y", description: undefined, required: undefined }])
})

test("a face's buttons, rows and blocks run their functions", () => {
  const water: unknown = {
    version: 1,
    id: "w",
    title: "Water",
    face: {
      buttons: [{ label: "Top up", action: "card#topup", fields: [{ kind: "number", name: "n", label: "N" }] }],
      rows: [{ title: "Order 1", action: "shop#open" }],
      s: { buttons: [{ label: "Short", action: "card#short" }] },
    },
    blocks: [
      { type: "counter", label: "Glasses", value: 1, action: "water#drink" },
      { type: "check", action: "shop#tick", items: [{ id: "a", title: "Milk" }] },
      { type: "scroll", items: [{ id: "a", title: "First", action: "shop#first" }] },
    ],
  }
  const w = widgetOf(widget({ definition: water as HomeWidget["definition"] }))
  if (!w) throw new Error("not read")
  const at = (action: string, path: string) => actionTarget(w, action, path)
  expect(at("card#topup", "face.buttons.0")).toMatchObject({ skill: "card", label: "Top up", fields: [{ name: "n" }] })
  expect(at("shop#open", "face.rows.0")).toMatchObject({ label: "Order 1" })
  expect(at("card#short", "face.s.buttons.0")).toMatchObject({ label: "Short" })
  expect(at("water#drink", "blocks.0")).toMatchObject({ label: "Glasses" })
  expect(at("shop#tick", "blocks.1")).toMatchObject({ label: "Water" })
  expect(at("shop#first", "blocks.2")).toMatchObject({ label: "First" })
  for (const [action, path] of [
    ["card#topup", "face.buttons.1"],
    ["card#topup", "face.rows.0"],
    ["bank#pay", "face.buttons.0"],
    ["bank#pay", "blocks.0"],
  ] as const)
    expect(at(action, path)).toBeUndefined()
  expect(failingLabels(w, ["card#topup", "shop#open", "water#drink", "shop#tick"])).toEqual([
    "Top up",
    "Order 1",
    "Glasses",
    "Water",
  ])
})
