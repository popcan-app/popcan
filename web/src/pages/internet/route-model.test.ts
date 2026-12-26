import { describe, expect, test } from "bun:test"
import type { Rule } from "../../api/api.gen"
import {
  applyDraft,
  applyKitRules,
  checkCondition,
  conditionValue,
  deepLink,
  defaultProblem,
  draftOf,
  draftProblems,
  draftReady,
  hitsText,
  joinAppTarget,
  joinTime,
  linkedApps,
  nextKey,
  nextRuleId,
  normalizeCondition,
  referencedExits,
  routingLink,
  ruleErrors,
  ruleOf,
  splitAppTarget,
  splitTime,
  staleText,
  testNote,
  testRuleNumber,
  testStamp,
  viewOf,
  viewPath,
} from "./route-model"

const rules: Rule[] = [
  { id: "r1", enabled: true, conditions: [{ kind: "app", value: "com.example.bank" }], exit: "direct" },
  { id: "r2", enabled: false, conditions: [{ kind: "domain", value: "example.com" }], exit: "wg", note: "Example" },
]

const appRule = (id: string, ...conditions: Rule["conditions"]): Rule => ({ id, enabled: true, exit: "wg", conditions })

describe("links", () => {
  test("view and app come from the query, bounded", () => {
    expect(deepLink(new URLSearchParams("view=route&app=com.example.tv"))).toEqual({
      view: "route",
      app: "com.example.tv",
    })
    expect(deepLink(new URLSearchParams("view=evil")).view).toBe("route")
    expect(deepLink(new URLSearchParams(`app=${"a".repeat(1000)}`)).app).toHaveLength(255)
    expect(viewOf(null)).toBe("route")
    expect(viewOf("vpn")).toBe("vpn")
  })

  test("the Apps page's Routing button opens the route test for the app", () => {
    const link = routingLink("com.example.tv@10")
    expect(link).toBe("/internet?app=com.example.tv%4010")
    expect(deepLink(new URLSearchParams(link.split("?")[1]))).toEqual({
      view: "route",
      app: "com.example.tv@10",
    })
  })

  test("switching views keeps the route test's prefill only on Rules", () => {
    const q = new URLSearchParams("view=route&app=com.example.tv")
    expect(viewPath("dns", q)).toBe("/internet?view=dns")
    expect(viewPath("vpn", q)).toBe("/internet?view=vpn")
    expect(viewPath("route", q)).toBe("/internet?app=com.example.tv")
    expect(viewPath("route")).toBe("/internet")
  })
})

describe("conditions", () => {
  test("values follow the server's rules", () => {
    const ok = [
      { kind: "app", value: "com.example.app" },
      { kind: "app", value: "com.example.app@10" },
      { kind: "domain", value: "*.Example.com." },
      { kind: "domain", value: "example.com" },
      { kind: "net", value: "local" },
      { kind: "net", value: "192.0.2.0/24" },
      { kind: "net", value: "2001:db8::/32" },
      { kind: "time", value: "22:00-07:00" },
      { kind: "time", value: "22:00 – 07:00" },
    ] as const
    for (const c of ok) expect(checkCondition(c)).toBe(true)
    const bad = [
      { kind: "app", value: "" },
      { kind: "app", value: "@10" },
      { kind: "app", value: "com.example.app@abc" },
      { kind: "app", value: "a".repeat(256) },
      { kind: "domain", value: "exa mple.com" },
      { kind: "domain", value: "*." },
      { kind: "net", value: "192.0.2.0" },
      { kind: "net", value: "192.0.2.0/33" },
      { kind: "net", value: "300.0.2.0/24" },
      { kind: "net", value: "2001:db8::/129" },
      { kind: "time", value: "24:00-07:00" },
      { kind: "time", value: "7:00-8:00" },
    ] as const
    for (const c of bad) expect(checkCondition(c)).toBe(false)
  })

  test("app target splits and joins optional profile", () => {
    expect(splitAppTarget("com.example.app")).toEqual({ pkg: "com.example.app", user: "" })
    expect(splitAppTarget("com.example.app@10")).toEqual({ pkg: "com.example.app", user: "10" })
    expect(joinAppTarget("com.example.app", "*")).toBe("com.example.app")
    expect(joinAppTarget("com.example.app", "0")).toBe("com.example.app")
    expect(joinAppTarget("com.example.app", "10")).toBe("com.example.app@10")
  })

  test("normalizing lowercases domains and tidies times", () => {
    expect(normalizeCondition({ kind: "domain", value: " Ads.Example.COM. " })).toEqual({
      kind: "domain",
      value: "ads.example.com",
    })
    expect(normalizeCondition({ kind: "time", value: "22:00 – 07:00" })).toEqual({ kind: "time", value: "22:00-07:00" })
    expect(normalizeCondition({ kind: "app", value: " com.example " })).toEqual({ kind: "app", value: "com.example" })
  })

  test("time splits and joins", () => {
    expect(splitTime("22:00-07:00")).toEqual(["22:00", "07:00"])
    expect(splitTime("")).toEqual(["", ""])
    expect(joinTime("08:00", "17:30")).toBe("08:00-17:30")
  })

  test("shown values use names", () => {
    const names = { app: () => "Bankly" }
    expect(conditionValue({ kind: "app", value: "com.example.bank" }, names)).toBe("Bankly")
    expect(conditionValue({ kind: "net", value: "local" }, names)).toBe("Local network")
    expect(conditionValue({ kind: "net", value: "192.0.2.0/24" }, names)).toBe("192.0.2.0/24")
    expect(conditionValue({ kind: "time", value: "22:00-07:00" }, names)).toBe("22:00–07:00")
    expect(conditionValue({ kind: "domain", value: "*.example.com" }, names)).toBe("*.example.com")
  })
})

describe("rule drafts", () => {
  test("a new draft has one empty app condition and is not ready", () => {
    const d = draftOf(undefined, "r3", "wg")
    expect(d).toEqual({
      id: "r3",
      enabled: true,
      conditions: [{ kind: "app", value: "", key: 0 }],
      exit: "wg",
      note: "",
    })
    expect(draftProblems(d)).toEqual([0])
    expect(draftReady(d)).toBe(false)
  })

  test("editing keeps the rule and saving normalizes it", () => {
    const d = draftOf(rules[1], "ignored", "x")
    expect(d.id).toBe("r2")
    expect(d.note).toBe("Example")
    expect(draftReady(d)).toBe(true)
    d.conditions.push({ kind: "domain", value: "Ads.Example.com", key: nextKey(d.conditions) })
    d.note = "  "
    const r = ruleOf(d)
    expect(r).toEqual({
      id: "r2",
      enabled: false,
      exit: "wg",
      conditions: [
        { kind: "domain", value: "example.com" },
        { kind: "domain", value: "ads.example.com" },
      ],
    })
    expect(r).not.toHaveProperty("note")
  })

  test("caps on conditions and notes", () => {
    const d = draftOf(undefined, "r1", "direct")
    d.conditions = Array.from({ length: 9 }, (_, key) => ({ kind: "domain" as const, value: "example.com", key }))
    expect(draftReady(d)).toBe(false)
    d.conditions = d.conditions.slice(0, 8)
    expect(draftReady(d)).toBe(true)
    d.note = "n".repeat(201)
    expect(draftReady(d)).toBe(false)
  })

  test("new ids are unique and match the server's pattern", () => {
    expect(nextRuleId([])).toBe("r1")
    expect(nextRuleId(rules)).toBe("r3")
    expect(nextRuleId([{ id: "r9" }, { id: "custom" }])).toBe("r10")
    expect(nextRuleId([{ id: "r1" }, { id: "r2" }, { id: "r99999999999" }])).toBe("r3")
    expect(/^[a-z0-9-]{1,32}$/.test(nextRuleId([{ id: "r999999999" }]))).toBe(true)
  })

  const base = { default: "direct", rules, version: 4, hits: {}, problems: {} }

  test("a new rule is always appended with an id of its own", () => {
    const draft = draftOf(undefined, "r1", "block")
    draft.conditions = [{ kind: "domain", value: "Example.com", key: 0 }]
    const saved = applyDraft(base, draft, true)
    expect(saved.body.rules.slice(0, 2)).toEqual(rules)
    expect(saved.body.rules[2]).toMatchObject({ id: "r3", exit: "block" })
    expect(saved).toMatchObject({ index: 2, body: { version: 4, default: "direct" } })
  })

  test("an edit replaces its rule in place and sends the version it started from", () => {
    const saved = applyDraft(base, { ...draftOf(rules[0], "", ""), exit: "block" }, false)
    expect(saved.body.rules.map((r) => [r.id, r.exit])).toEqual([
      ["r1", "block"],
      ["r2", "wg"],
    ])
    expect(saved).toMatchObject({ index: 0, body: { version: 4 } })
  })

  test("an edit of a rule that is gone adds it back", () => {
    const saved = applyDraft({ ...base, rules: [rules[1]!], version: 5 }, draftOf(rules[0], "", ""), false)
    expect(saved.body.rules.map((r) => r.id)).toEqual(["r2", "r1"])
    expect(saved).toMatchObject({ index: 1, body: { version: 5 } })
  })
})

test("a conflict says whether the edited rule still exists", () => {
  expect(staleText({ rules }, "r1", false)).toContain("your version")
  expect(staleText({ rules }, "r9", false)).toContain("add it back")
  expect(staleText({ rules }, "", true)).toContain("your version")
  expect(staleText(undefined, "r1", false)).toContain("your version")
})

describe("editor changes", () => {
  test("order, switches and exits from the kit go back to the server's rules", () => {
    const next = applyKitRules(rules, [
      { id: "r2", enabled: true, exitId: "block" },
      { id: "r1", enabled: false, exitId: "direct" },
      { id: "unknown", enabled: true, exitId: "direct" },
    ])
    expect(next.map((r) => [r.id, r.enabled, r.exit])).toEqual([
      ["r2", true, "block"],
      ["r1", false, "direct"],
    ])
    expect(next[0]?.note).toBe("Example")
    expect(applyKitRules(rules, [{ id: "r1", enabled: true, exitId: "direct" }])).toHaveLength(1)
  })

  test("problems become messages, the default's goes to the editor", () => {
    expect(ruleErrors({ r1: "exit", r2: "other", default: "exit" })).toEqual({
      r1: "This VPN was removed. Pick another exit.",
      r2: "This rule cannot be used as it is. Edit it.",
    })
    expect(defaultProblem({ default: "exit" })).toBe("The VPN for everything else was removed. Pick another exit.")
    expect(defaultProblem({})).toBeUndefined()
  })

  test("hits for today, off for disabled rules", () => {
    expect(hitsText(rules[0]!, { r1: 1212 })).toBe("1,212 today")
    expect(hitsText(rules[0]!, {})).toBe("0 today")
    expect(hitsText(rules[1]!, { r2: 5 })).toBe("Off")
  })

  test("removed exits that rules still use are offered", () => {
    expect(referencedExits({ default: "gone", rules })).toEqual(["gone", "wg"])
    expect(referencedExits(undefined)).toEqual([])
  })
})

describe("route test", () => {
  test("a result belongs to one version of the rules and one link", () => {
    const link = { view: "route" as const, app: "com.example.tv" }
    expect(testStamp(1, link)).toBe(testStamp(1, { ...link }))
    expect(testStamp(1, link)).not.toBe(testStamp(2, link))
    expect(testStamp(1, link)).not.toBe(testStamp(1, { ...link, app: "com.example.bank" }))
  })

  test("apps named in the rules lead to their own pages", () => {
    const named = [
      appRule("r1", { kind: "app", value: "com.example.bank@10" }, { kind: "domain", value: "example.com" }),
      appRule("r2", { kind: "app", value: "com.example.tv" }),
      appRule("r3", { kind: "app", value: "" }),
    ]
    expect(linkedApps(named, "")).toEqual(["com.example.bank@10", "com.example.tv"])
    expect(linkedApps(named, "com.example.tv")).toEqual(["com.example.tv", "com.example.bank@10"])
    expect(linkedApps(named, "", 1)).toHaveLength(1)
  })

  test("rule numbers and notes", () => {
    expect(testRuleNumber({ exit: "wg", wanted: "wg", index: 1, rule: "r2", source: "rule" })).toBe(2)
    expect(testRuleNumber({ exit: "direct", wanted: "direct", index: -1, source: "default" })).toBeNull()
    expect(testRuleNumber({ exit: "wg", wanted: "wg", index: -1, source: "app" })).toBeNull()
    expect(testNote({ exit: "block", wanted: "gone", index: 0, source: "rule", reason: "exit-missing" })).toContain(
      "kill switch",
    )
    expect(testNote({ exit: "block", wanted: "block", index: -1, source: "uid", reason: "uid-unknown" })).toContain(
      "unknown app",
    )
    expect(testNote({ exit: "direct", wanted: "direct", index: -1, source: "phone" })).toContain(
      "whatever the rules say",
    )
    expect(testNote({ exit: "wg", wanted: "wg", index: -1, source: "app" })).toBe("the app's own choice")
    expect(testNote({ exit: "direct", wanted: "direct", index: -1, source: "default" })).toBeUndefined()
  })
})
