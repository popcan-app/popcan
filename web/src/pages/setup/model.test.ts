import { expect, test } from "bun:test"
import { readFileSync } from "node:fs"
import type { Setting, SetupPhone, SetupProgress } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { accessOf, draftOf, rulesRead, unread, BLANK } from "./draft"
import {
  accessChanges,
  connectionOf,
  connectionProblem,
  downloaded,
  draftOfAnswer,
  isStuck,
  lookChanges,
  lookOf,
  missingChanges,
  nextStep,
  phoneView,
  staysOff,
  stepOf,
  unasked,
} from "./model"
import { PAINT } from "./stage"

const NAMES = ["languages", "access", "services", "backups", "agent", "allow", "stash"] as const
const phoneOff: SetupPhone = { off: true, ready: false }
const progress = (...done: string[]): SetupProgress => ({
  steps: NAMES.map((step) => ({ step, done: done.includes(step), doneAt: done.includes(step) ? 1 : undefined })),
  finished: done.length === NAMES.length,
  agentReady: false,
  phone: phoneOff,
})
const settings = (values: Record<string, string>) =>
  new Map(Object.entries(values).map(([key, value]) => [key, { key, value } as Setting]))

test("after a step comes what is still open, and the phone comes after its services", () => {
  expect(nextStep("languages", progress("languages"))).toBe("access")
  expect(nextStep("access", progress("access"))).toBe("services")
  expect(nextStep("services", progress("access", "services"))).toBe("power")
  expect(nextStep("power", progress("access", "services"))).toBe("backups")
  expect(nextStep("access", progress("access", "services", "backups", "agent"))).toBe("allow")
  expect(nextStep("stash", progress(...NAMES))).toBe("done")
  expect(stepOf("/setup?step=allow")).toBe("allow")
  expect(stepOf("/setup?step=you")).toBeUndefined()
  expect(stepOf("/setup")).toBeUndefined()
})

const view = (phone: Partial<SetupPhone>, state = "starting", still = 0) =>
  phoneView({ off: false, ready: false, ...phone }, { state: state as "starting" }, still)

test("the phone is described by what stops it", () => {
  const downloading = { state: "downloading", bytes: 1, since: 900, movedAt: 995 } as const
  expect(view({ off: true })).toBe("off")
  expect(view({ ready: true })).toBe("on")
  expect(view({ code: "host" })).toBe("host")
  expect(view({ code: "download", download: downloading })).toBe("getting")
  expect(view({ download: downloading }, "starting", 21_000)).toBe("slow")
  expect(view({ download: { ...downloading, unpacking: true } }, "starting", 21_000)).toBe("unpacking")
  expect(view({ off: true, download: downloading })).toBe("off")
  expect(view({ download: { ...downloading, state: "failed", code: "space" } })).toBe("space")
  expect(view({ download: { ...downloading, state: "failed", code: "failed" } })).toBe("failed")
  expect(view({ download: { ...downloading, state: "failed", code: "signature" } })).toBe("fault")
  expect(view({ code: "silent" }, "running")).toBe("waking")
  expect(view({ code: "memory" })).toBe("fault")
  expect((["off", "getting", "slow", "starting", "waking", "on"] as const).some(isStuck)).toBe(false)
  expect(downloaded({ ...downloading, bytes: 50, total: 200 })).toBe(25)
  expect(downloaded(downloading)).toBe(0)
})

test("the answers about access set the look and what the phone lists", () => {
  expect(lookOf(["largeText"], {})).toEqual({ large: true, contrast: true, still: false })
  expect(lookOf(["switch"], { still: false })).toEqual({ large: true, contrast: false, still: false })
  const reader = accessChanges(["screenReader"], lookOf(["screenReader"], {}))
  expect(reader).toContainEqual(["a11y.view", "text"])
  expect(reader).toContainEqual(["a11y.reading", "visible"])
  expect(accessChanges([], lookOf([], {}))).toContainEqual(["a11y.reading", "hidden"])
  expect(
    missingChanges(
      [
        ["a", "1"],
        ["b", "2"],
      ],
      settings({ a: "1" }),
    ),
  ).toEqual([["b", "2"]])
  for (const profiles of [[], ["largeText"], ["screenReader"], ["switch"], ["voice"]] as const) {
    const back = accessOf(settings(Object.fromEntries(accessChanges(profiles, lookOf(profiles, {})))))
    expect(back).toEqual({ profiles: [...profiles], own: {} })
  }
})

test("a finer choice from Settings stays until something bigger is asked for", () => {
  const now = settings({ "a11y.density": "compact", "a11y.contrast": "standard", "a11y.reduceMotion": "system" })
  expect(missingChanges(lookChanges({ large: false, contrast: false, still: true }), now)).toEqual([
    ["a11y.reduceMotion", "on"],
  ])
  expect(missingChanges(lookChanges({ large: true, contrast: true, still: false }), now)).toEqual([
    ["a11y.density", "large"],
    ["a11y.contrast", "more"],
  ])
})

const say = (code: string) => connectionProblem(new ApiError(422, "", [], { code }), "openai")

test("a key left empty makes no connection", () => {
  const d = draftOfAnswer(undefined)
  expect(d.kind).toBe("key")
  expect(connectionOf(d)).toBeUndefined()
  expect(connectionOf({ ...d, keys: { anthropic: " k " } })).toMatchObject({ provider: "anthropic", apiKey: "k" })
  expect(connectionOf({ ...d, kind: "none", keys: { anthropic: "k" } })).toBeUndefined()
  const own = { ...d, provider: "compatible", keys: { compatible: "k" } } as const
  expect(connectionOf(own)).toBeUndefined()
  expect(connectionOf({ ...own, address: "http://10.0.0.2:8000/v1" })).toMatchObject({ model: undefined, apiKey: "k" })
  expect(new Set(["key-refused", "provider-busy", "provider-failed"].map(say)).size).toBe(3)
})

test("an owner who comes back finds the saved answers, and a changed receiver needs the rules again", () => {
  const consents = (["apps", "stash"] as const).map((id) => ({
    id,
    version: 1,
    text: `${id}V1`,
    pending: id === "stash",
  }))
  const services = (["microg", "store"] as const).map((service) => ({
    service,
    version: 1,
    text: "",
    on: false,
    pending: false,
    state: "off" as const,
    acceptedAt: service === "store" ? 5 : undefined,
  }))
  const p = progress("access", "agent")
  p.steps[4]!.answer = "openai"
  const d = draftOf(p, settings({ "network.mitm": "false" }), { services, consents, pending: false, leftover: false })
  expect(d.agent).toMatchObject({ kind: "key", provider: "openai" })
  expect(d).toMatchObject({
    traffic: false,
    grants: true,
    stash: false,
    ask: undefined,
    services: { microg: true, store: false },
  })
  expect(rulesRead(d)).toBe(true)
  expect(rulesRead({ ...d, agent: { ...d.agent, provider: "gemini" } })).toBe(false)
  expect(unread(BLANK, services).length).toBe(2)
  expect(unread({ ...BLANK, read: { microg: 1 }, services: { microg: true, store: false } }, services)).toEqual([])
  const off = settings({ "agent.enabled": "false" })
  expect(unasked(p, off)).toBe(false)
  expect(unasked(progress("access"), off)).toBe(true)
  expect(unasked(progress("access"), settings({ "agent.enabled": "true" }))).toBe(false)
  expect(unasked(undefined, off)).toBe(false)
})

test("it says what stays off while steps are open", () => {
  expect(
    new Set([staysOff(["services"]), staysOff(["agent"]), staysOff(["services", "agent"]), staysOff(["stash"])]).size,
  ).toBe(4)
})

const css = readFileSync(new URL("../../../vendor/label/tokens/src/theme.css", import.meta.url), "utf8")
const hex = (token: string) =>
  /#([0-9a-f]{6})/.exec(new RegExp(`--color-${token}: (#[0-9a-f]{6})`).exec(css)?.[1] ?? "")?.[1]
function light(color: string): number {
  const [r = 0, g = 0, b = 0] = [0, 2, 4].map((i) => {
    const v = Number.parseInt(color.slice(i, i + 2), 16) / 255
    return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4
  })
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

test("words on the colours of the pictures can be read", () => {
  const pairs = Object.values(PAINT).filter((p) => !p.includes("stage"))
  const covers = ["bg-app-yellow text-app-ink-dark", "bg-app-teal text-app-ink", "bg-app-sky text-app-ink"]
  for (const pair of [...pairs, ...covers]) {
    const [, on = "", ink = ""] = /^bg-(\S+) text-(\S+)$/.exec(pair) ?? []
    const [a, b] = [light(hex(on) ?? ""), light(hex(ink) ?? "")]
    expect((Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05)).toBeGreaterThanOrEqual(4.5)
  }
})
