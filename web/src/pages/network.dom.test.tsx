import { afterEach, expect, mock, test } from "bun:test"
import { click, type, until, type Mounted } from "../testing/dom"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { holding, named, openPage, restore, serve, setNarrow } = await import("../testing/page")
const { t } = await import("../i18n")
const { kit } = await import("../i18n/kit.gen")
const { default: Network } = await import("./network")

let app: Mounted | undefined

afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.replaceChildren()
  restore()
})

const rule = (id: string, value: string) => ({
  id,
  enabled: true,
  exit: "direct",
  conditions: [{ kind: "domain", value }],
})
const rules = {
  default: "direct",
  version: 3,
  hits: {},
  problems: {},
  rules: [rule("r1", "one.example"), rule("r2", "two.example")],
}

const internet = () =>
  serve({
    "/network/rules": rules,
    "/network/exits": [],
    "/network/resolvers": [],
    "/network/traffic/today": undefined,
    "PUT /network/rules": rules,
  })

const words = kit.routingRuleEditor
const dialog = () => document.querySelector('[role="dialog"]')

test("on a narrow screen a rule is moved and deleted in what its row opens", async () => {
  setNarrow(true)
  const sent = internet()
  app = await openPage("/internet", Network)
  await click(await until(() => holding("two.example"), "the rule"))
  await click(await until(() => dialog() && named(words.moveUp(2), "button", dialog()!), "Move up"))
  await click(named(t("common.action.save"), "button", dialog()!)!)
  const put = await until(() => sent.find((s) => s.method === "PUT"), "the new order")
  expect((put.body as typeof rules).rules.map((r) => r.id)).toEqual(["r2", "r1"])
  await until(() => !dialog(), "the list")
  sent.length = 0
  await click(await until(() => holding("one.example"), "the other rule"))
  await click(await until(() => named(t("internetp.rule.delete"), "button"), "Delete"))
  const box = await until(() => document.querySelector('[role="alertdialog"]'), "the question")
  expect(sent).toEqual([])
  await click(named(t("common.action.delete"), "button", box)!)
  const gone = await until(() => sent.find((s) => s.method === "PUT"), "the deletion")
  expect((gone.body as typeof rules).rules.map((r) => r.id)).not.toContain("r1")
})

test("on a narrow screen a rule is switched in its row, and the test of an address opens below", async () => {
  setNarrow(true)
  const sent = internet()
  app = await openPage("/internet", Network)
  await click(await until(() => named(words.enabled(1), "[role=switch]"), "the switch"))
  const put = await until(() => sent.find((s) => s.method === "PUT"), "the change")
  expect((put.body as typeof rules).rules.map((r) => r.enabled)).toEqual([false, true])
  await click(holding(t("internetp.route.testTitle"))!)
  await until(() => dialog()?.querySelector("input"), "the test")
})

const said = (key: "internetp.downloads.waitTitle" | "internetp.downloads.shared") => () =>
  document.body.textContent?.includes(t(key))

test("Rules and VPN say that downloads wait, for which apps and what helps", async () => {
  const downloads = { state: "waiting", why: "apps", apps: ["com.example.tv"] }
  serve({
    "/network/rules": rules,
    "/network/exits": [],
    "/network/resolvers": [],
    "/network/traffic/today": undefined,
    "/network/status": { generation: 1, applied: 1, error: "", held: [], features: [], warnings: [], downloads },
  })
  app = await openPage("/internet", Network)
  await until(said("internetp.downloads.waitTitle"), "the note")
  expect(document.body.textContent).toContain("com.example.tv")
  const tabs = await until(() => named(t("internet.tabs.label"), "[role=radiogroup]"), "the tabs")
  await click(tabs.querySelectorAll('[role="radio"]')[1]!)
  await until(said("internetp.downloads.shared"), "the note beside the VPNs")
})

for (const narrow of [false, true])
  test(`Internet opens on Rules, and Blocking has an address of its own (${narrow ? "phone" : "desk"})`, async () => {
    setNarrow(narrow)
    internet()
    app = await openPage("/internet", Network)
    const tabs = await until(() => named(t("internet.tabs.label"), "[role=radiogroup]"), "the tabs")
    const all = [...tabs.querySelectorAll('[role="radio"]')]
    expect(all.map((tab) => tab.textContent)).toEqual(["Rules", "VPN", "Blocking"])
    expect(all.map((tab) => tab.getAttribute("aria-checked"))).toEqual(["true", "false", "false"])
    await until(() => document.body.textContent?.includes("two.example"), "the rules")
    await click(all[2]!)
    expect(location.pathname + location.search).toBe("/internet?view=dns")
  })

const dns = {
  all: false,
  allow: ["shop.example"],
  blocks: { ads: true, adult: false, malware: true },
  custom: [],
  fallback: false,
  lists: [
    { id: "ads", enabled: true, domains: 10, updatedAt: "2026-12-05T04:00:00Z" },
    { id: "malware", enabled: true, domains: 5, updatedAt: "2026-12-05T04:00:00Z", error: "timeout" },
  ],
  protocol: "doh",
  resolver: "quad9",
  version: 7,
}
const resolvers = [
  { id: "default", name: "", servers: [], tags: [] },
  { id: "quad9", name: "Quad9", servers: ["9.9.9.9"], tags: ["malware"] },
  { id: "custom", name: "", servers: [], tags: [] },
]
const looked = (id: string, name: string, blocked: boolean) => ({
  id,
  name,
  blocked,
  package: "",
  time: "2026-12-05T04:00:00Z",
})

const blocking = () => {
  let now = { ...dns }
  return serve({
    "/network/rules": rules,
    "/network/exits": [],
    "/network/resolvers": resolvers,
    "/network/dns": () => now,
    "PUT /network/dns": ({ body }: { body: unknown }) => (now = { ...now, ...(body as object) }),
    "POST /network/dns/allow": ({ body }: { body: unknown }) =>
      (now = { ...now, allow: [...now.allow, (body as { domain: string }).domain] }),
    "/network/dns/stats": {
      total: 200,
      blocked: 32,
      averageMs: 12,
      domains: [{ domain: "maps.example", queries: 9, blocked: 0 }],
      domainsTotal: 1,
      page: 1,
      pageSize: 10,
      trend: [],
    },
    "/network/dns/log": (_: unknown, url: URL) =>
      [looked("1", "ads.example", true), looked("2", "maps.example", false)].filter(
        (q) => q.blocked || url.searchParams.get("blocked") !== "true",
      ),
  })
}

for (const narrow of [true, false])
  test(`Blocking says how much was stopped and switches each list in its row (${narrow ? "phone" : "desk"})`, async () => {
    setNarrow(narrow)
    const sent = blocking()
    app = await openPage("/internet?view=dns", Network)
    await until(() => document.body.textContent?.includes(t("internetp.dns.today.blocked", { total: 200 })), "today")
    expect(document.querySelector('[role="meter"]')?.getAttribute("aria-valuetext")).toContain("16%")
    expect(document.body.textContent).toContain(t("internet.dns.blocking.lists.summary", { lists: 2, domains: 15 }))
    await click(named(t("internet.dns.blocking.adult.label"), "[role=switch]")!)
    const put = await until(() => sent.find((s) => s.method === "PUT"), "the change")
    expect(put.body).toMatchObject({ blocks: { ads: true, adult: true, malware: true }, resolver: "quad9" })
  })

test("a blocked site is allowed from the lookups and says so from then on", async () => {
  setNarrow(true)
  const sent = blocking()
  app = await openPage("/internet?view=dns", Network)
  await click(await until(() => holding(t("internetp.dns.log.title")), "Recent lookups"))
  await until(() => dialog()?.textContent?.includes("maps.example"), "all lookups")
  await click(named(t("internetp.dns.log.blockedOnly"), "[role=switch]", dialog()!)!)
  await until(() => !dialog()?.textContent?.includes("maps.example"), "only blocked")
  await click(
    await until(() => named(t("internetp.dns.log.allow", { domain: "ads.example" }), "button", dialog()!), "Allow"),
  )
  await until(() => sent.length === 1, "the change")
  expect(sent[0]?.body).toEqual({ domain: "ads.example" })
  await until(() => dialog()?.textContent?.includes(t("internetp.dns.log.allowed")), "allowed")
  expect(named(t("internetp.dns.log.allow", { domain: "ads.example" }), "button", dialog()!)).toBeUndefined()
})

test("the name service is one row, and changes all at once when it is saved", async () => {
  setNarrow(true)
  const sent = blocking()
  app = await openPage("/internet?view=dns", Network)
  const row = await until(() => holding("Quad9"), "the name service")
  expect(row.textContent).toContain(t("internetp.dns.service.doh"))
  await click(row)
  await click(await until(() => dialog()?.querySelector('[role="radio"][value="custom"]'), "own servers"))
  await until(() => dialog()?.textContent?.includes(t("internetp.dns.protocol.custom")), "how they are asked")
  await click(named(t("common.action.save"), "button", dialog()!)!)
  await until(() => dialog()?.textContent?.includes(t("internetp.dns.custom.missing")), "what is missing")
  expect(sent).toEqual([])
  await type('[role="dialog"] input[dir="ltr"]', "192.0.2.1")
  await click(named(t("common.action.save"), "button", dialog()!)!)
  const put = await until(() => sent.find((s) => s.method === "PUT"), "the change")
  expect(put.body).toMatchObject({ resolver: "custom", custom: ["192.0.2.1"], protocol: "doh" })
  await until(() => !dialog(), "the page")
})

test("the sites asked for most are one press away", async () => {
  setNarrow(false)
  blocking()
  app = await openPage("/internet?view=dns", Network)
  await click(await until(() => holding(t("internetp.dns.today.more")), "Lookups of today"))
  await until(() => dialog()?.textContent?.includes("maps.example"), "the sites")
})
