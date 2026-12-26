import { expect, test } from "bun:test"
import type { HomeWidget, InboxItem, ServerStats, TapAnswer } from "../api/api.gen"
import { MAX_PROMPT, agentPath } from "./addresses"
import {
  actionFields,
  actionTarget,
  actionsOf,
  failingLabels,
  widgetOf,
  answersAfter,
  cannotStart,
  greeting,
  needRows,
  needsOf,
  type HomeNeed,
  type NeedSources,
  openedPage,
  openedRun,
  promptOf,
  refOf,
  serverView,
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

test("the agent prompt is capped, trimmed and encoded", () => {
  expect(agentPath("  ")).toBe("/?prompt=")
  expect(agentPath("Change “Steps” & co")).toBe(`/?prompt=${encodeURIComponent("Change “Steps” & co")}`)
  const long = agentPath("x".repeat(MAX_PROMPT + 50))
  expect(promptOf(new URLSearchParams(long.split("?")[1]))?.length).toBe(MAX_PROMPT)
  expect(promptOf(new URLSearchParams("prompt=%20%20"))).toBe("")
  expect(promptOf(new URLSearchParams(""))).toBeUndefined()
})

test("skill paths only for valid slugs", () => {
  expect(skillPath("greenleaf")).toBe("/skills/greenleaf")
  expect(skillPath("../admin")).toBeUndefined()
  expect(skillPath(undefined)).toBeUndefined()
})

test("built-in widgets cannot be asked about or opened as skills", () => {
  expect(actionsOf(widget({ skill: "greenleaf" }))).toEqual({ ask: true, openSkill: "/skills/greenleaf" })
  expect(actionsOf(widget({ by: "agent" }))).toEqual({ ask: true, openSkill: undefined })
  expect(actionsOf(widget({ builtin: true, skill: "greenleaf" }))).toEqual({ ask: false, openSkill: undefined })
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
    uptimeDays: 21,
    uptimeHours: undefined,
    temperature: 54,
  })
  const fresh = serverView(
    stats({ uptimeSec: 7200, diskUsed: 10 * 1024 ** 3, tempC: 0, cpu: [Number.NaN, 5], cpuNow: Number.NaN }),
  )
  expect(fresh?.uptimeDays).toBeUndefined()
  expect(fresh?.uptimeHours).toBe(2)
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
  expect(at("card#topup", "face.buttons.0")).toMatchObject({
    skill: "card",
    label: "Top up",
    fields: [{ name: "n" }],
  })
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

const ask = (id: string, over: Partial<InboxItem> = {}): InboxItem =>
  ({ id, kind: "approval", status: "pending", body: "", createdAt: 1, needsYou: true, ...over }) as InboxItem
const ids = (needs: readonly HomeNeed[]) => needs.map((n) => n.id)

const readPrompt = (text: string) => promptOf(new URLSearchParams({ prompt: text }))

test("a prompt of an address shows all it says", () => {
  expect(readPrompt("a\u202eb\u200bc\u0007\ufeff")).toBe("abc")
  expect(readPrompt("Hi\u{e0041}\u{e0042}")).toBe("Hi")
  expect(readPrompt(`Hi${"\n".repeat(40)}and more`)).toBe("Hi\n\nand more")
  expect(readPrompt("one\ntwo")).toBe("one\ntwo")
  expect(readPrompt("\u200b \n")).toBe("")
})

const greetAt = (hour: number, name?: string) => greeting(new Date(2027, 0, 5, hour).getTime(), name)

test("the greeting follows the clock and works without a name", () => {
  expect(greetAt(5, "Ada")).toBe("Good morning, Ada")
  expect(greetAt(12, "Ada")).toBe("Good afternoon, Ada")
  expect(greetAt(18, "Ada")).toBe("Good evening, Ada")
  expect(greetAt(4)).toBe("Good evening")
  expect(greetAt(9, "  ")).toBe("Good morning")
})

test("suggested places are named until each was looked at, after everything else", () => {
  const suggested = [{ id: "nas" }, { id: "s3" }]
  expect(needsOf({ suggested, backups: { keySaved: false } }).map((n) => n.id)).toEqual(["key", "places"])
  expect(needsOf({ suggested, looked: ["nas"] }).map((n) => n.id)).toEqual(["places"])
  expect(needsOf({ suggested, looked: ["s3", "nas"] })).toEqual([])
  expect(needsOf({ suggested: [] })).toEqual([])
})

test("servers that wait to be taken over come first", () => {
  expect(needsOf({ taking: true, backups: { keySaved: false } }).map((n) => n.id)).toEqual(["servers", "key"])
  expect(needsOf({ taking: false })).toEqual([])
})

test("each thing waits once, the phone first and the key last", () => {
  const space = { lowSpace: true, diskBytes: 100 * 1024 ** 3, freeBytes: 20 * 1024 ** 3 }
  const needs = needsOf({
    inbox: [
      ask("a"),
      ask("b", { createdAt: 2 }),
      ask("b", { createdAt: 2 }),
      ask("c", { createdAt: 3, signIn: "s1" }),
      ask("s1", { createdAt: 3 }),
      ask("d", { needsYou: false }),
    ],
    device: { work: undefined, offSince: 5, state: "failed" } as unknown as NeedSources["device"],
    space,
    backups: { keySaved: false },
  })
  expect(ids(needs)).toEqual(["phone", "c", "b", "a", "space", "key"])
  expect(needs[0]).toMatchObject({ restart: true, gaveUp: false })
  expect(needs[4]).toMatchObject({ percent: 80, free: 20 })
  expect(needsOf({ space: { ...space, lowSpace: false } })).toEqual([])
})

test("the key is asked about until it is saved, and otherwise when it cannot be read", () => {
  expect(ids(needsOf({ backups: { keySaved: false } }))).toEqual(["key"])
  expect(needsOf({ backups: { keySaved: true } })).toEqual([])
  expect(needsOf({})).toEqual([])
  for (const keySaved of [true, false])
    expect(needsOf({ backups: { keySaved, blocked: "key" } })).toMatchObject([{ id: "key", broken: true }])
})

const ofPhone = (device: object) => ids(needsOf({ device: device as NeedSources["device"] }))

test("a phone that starts or works needs nothing", () => {
  expect(ofPhone({ work: "start", offSince: 5 })).toEqual([])
  expect(ofPhone({})).toEqual([])
  expect(ofPhone({ gaveUp: true })).toEqual(["phone"])
})

test("a phone whose server is away says only that", () => {
  const space = { lowSpace: false, diskBytes: 1, freeBytes: 1, phoneAway: "line" as const }
  const device = { offSince: 5, gaveUp: true } as NeedSources["device"]
  expect(needsOf({ space, device, setup: setupWith([], { off: false, ready: false, code: "host" }) })).toEqual([
    { id: "phone", kind: "away", code: "line" },
  ])
})

const setupWith = (open: string[], phone: object = { off: true, ready: false }) =>
  ({
    steps: ["access", "services", "agent"].map((step) => ({ step, done: !open.includes(step) })),
    phone,
  }) as NeedSources["setup"]

test("an unfinished setup waits on Home with its open steps", () => {
  const off = { offSince: 5 } as NeedSources["device"]
  expect(needsOf({ setup: setupWith([]) })).toEqual([])
  expect(needsOf({ setup: setupWith(["agent"]) })).toMatchObject([{ kind: "setup", open: ["agent"], of: 3 }])
  expect(ids(needsOf({ setup: setupWith(["services"]), device: off }))).toEqual(["setup"])
  expect(ids(needsOf({ setup: setupWith(["agent"]), device: off }))).toEqual(["phone", "setup"])
  const stuck = setupWith([], { off: false, ready: false, code: "host" })
  expect(needsOf({ setup: stuck, device: { gaveUp: true } as NeedSources["device"] })).toMatchObject([
    { id: "phone", kind: "setup", stuck: "host" },
  ])
  const again = { off: false, ready: false, code: "download", download: { state: "downloading" } }
  expect(needsOf({ setup: setupWith([], again) })).toEqual([])
  const ahead = (unpacking: boolean) =>
    needsOf({
      setup: setupWith(["services"], { off: true, ready: false, download: { state: "downloading", unpacking } }),
    })
  expect(ahead(false)).toMatchObject([{ kind: "setup", download: "getting" }])
  expect(ahead(true)).toMatchObject([{ kind: "setup", download: "unpacking" }])
})

test("an answered row stays in place until the same thing comes back", () => {
  const needs = needsOf({ inbox: [ask("a"), ask("b", { createdAt: 2 })] })
  const [b, a] = needs
  if (!b || !a) throw new Error("two wait")
  const answered = [{ need: b, done: "Allowed", gone: false }]
  expect(answersAfter(answered, needs)).toBe(answered)
  const shown = needRows(needs, answered, 0, new Set())
  expect(shown.rows.map((r) => r.done)).toEqual(["Allowed", undefined])
  expect(shown.waiting).toBe(1)
  const gone = answersAfter(answered, [a])
  expect(gone).toMatchObject([{ gone: true }])
  expect(answersAfter(gone, [a])).toBe(gone)
  expect(needRows([a], gone, 0, new Set()).rows).toHaveLength(2)
  expect(answersAfter(gone, needs)).toEqual([])
})

test("Home shows the newest four, those opened here, and counts the rest", () => {
  const needs = needsOf({ inbox: Array.from({ length: 8 }, (_, i) => ask(`i${i}`, { createdAt: i })) })
  const plain = needRows(needs, [], 0, new Set())
  expect(ids(plain.rows.map((r) => r.need))).toEqual(["i7", "i6", "i5", "i4"])
  expect(plain).toMatchObject({ waiting: 8, more: 4 })
  const opened = needRows(needs, [], 12, new Set(["i0"]))
  expect(opened.rows).toHaveLength(5)
  expect(opened).toMatchObject({ waiting: 20, more: 15 })
})

const phone = (over: object) => ({ phone: over }) as unknown as NeedSources["setup"]
const device = (over: object) => over as NeedSources["device"]

test("the task field goes only for a phone that stays down until the owner acts", () => {
  expect(cannotStart(undefined, undefined)).toBe(false)
  expect(cannotStart(undefined, device({ gaveUp: true }))).toBe(true)
  expect(cannotStart(undefined, device({ gaveUp: true, work: { kind: "restore" } }))).toBe(false)
  expect(cannotStart(undefined, device({ state: "stopped", desired: "stopped" }))).toBe(false)
  expect(cannotStart(phone({ code: "space", off: false, ready: false }), undefined)).toBe(true)
  expect(cannotStart(phone({ off: false, ready: true }), device({ state: "running" }))).toBe(false)
})
