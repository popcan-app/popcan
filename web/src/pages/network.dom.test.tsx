import { afterEach, expect, mock, test } from "bun:test"
import { click, until, type Mounted } from "../testing/dom"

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
  app = await openPage("/internet?view=route", Network)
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
  app = await openPage("/internet?view=route", Network)
  await click(await until(() => named(words.enabled(1), "[role=switch]"), "the switch"))
  const put = await until(() => sent.find((s) => s.method === "PUT"), "the change")
  expect((put.body as typeof rules).rules.map((r) => r.enabled)).toEqual([false, true])
  await click(holding(t("internetp.route.testTitle"))!)
  await until(() => dialog()?.querySelector("input"), "the test")
})
