import { expect, test } from "bun:test"
import { t } from "../../i18n"
import { batchWords, EXAMPLE } from "./sent-model"

const under = (prefix: string, names: string) => names.split(" ").map((n) => prefix + n)

const COUNTERS = [
  ...under("setup.step.", "access services backups agent allow stash power"),
  ...under("fail.phone.", "host engine refused memory exited silent download space"),
  ...under("fail.agent.", "key-refused provider-busy model-needed provider-failed"),
  ...under(
    "section.",
    "home inbox phone apps files network backups mail calls contacts calendar pages wallet vault data agentdata browsersessions tasks skills usage settings achievements news hosting support",
  ),
  ...under("agent.tokens.", "claude codex antigravity copilot anthropic openai gemini compatible other"),
  ...under("phone.", "ready_minutes watch_minutes updates rollbacks comebacks takeovers log_opened"),
  ...under("backups.", "made away failed restored restore_dropped moved_out moved_in"),
  ...under(
    "",
    "panel.small panel.wide look.changed net.rules inbox.app_notes inbox.replies used.calls used.sms used.device_speech",
  ),
  ...under("", "agent.day chats.started used.mcp tasks.runs skills.runs skills.runs_ok repairs.done repairs.fixed"),
]
const GAUGES = under("", "phone.apps skills.count server_apps.count machines.count")

const all = (names: string[]) => Object.fromEntries(names.map((n) => [n, n === "phone.ready_minutes" ? 1380 : 1]))

const batch = (day: object, server: object = { version: "1", arch: "arm64", kind: "mac" }) =>
  JSON.stringify({ v: 2, instance: "in_sample", seq: 7, server, days: [{ date: "2026-12-29", ...day }] })

const groups = (body: string) =>
  Object.fromEntries((batchWords(body)?.days[0]?.groups ?? []).map((g) => [g.group, g.lines]))

test("every number of the contract has words", () => {
  const said = groups(batch({ counters: all(COUNTERS), gauges: all(GAUGES) }))
  expect(said.other).toBeUndefined()
  expect(said.phone).toContain("Up for at least 23 hours")
  expect(said.agents).toContain("GitHub Copilot: up to 1 tokens")
})

test("a number without words stands under its own name", () => {
  expect(groups(batch({ counters: { "phone.dreams": 3, "section.attic": 1, "agent.day": 2 } })).other).toEqual([
    "phone.dreams: 3",
    "section.attic: 1",
    "agent.day: 2",
  ])
})

test("the example says what it holds, the name of the installation too", () => {
  const words = batchWords(EXAMPLE)
  expect(words?.server).toEqual([
    "Popcan 0.7.0 on amd64",
    "Server",
    "Server apps: Immich and others",
    "A random name for this installation, in_5kq2w8c9x3m1t7ba, and the number of the batch, 1",
  ])
  const said = groups(EXAMPLE)
  expect(said.opened).toEqual(["Home, Phone, Tasks, Usage, in a wide window"])
  expect(said.alone).toContain("14 skill runs, 13 of them good")
  expect(said.agents).toContain("Model claude-opus-5-6: up to 400,000 tokens")
  expect(said.agents).toContain(`Model ${t("stats.agent.otherName")}: up to 20,000 tokens`)
})

test("a day without anything, and what is no batch, break nothing", () => {
  expect(batchWords(batch({}))?.days).toEqual([{ date: "2026-12-29", groups: [] }])
  expect(batchWords("{")).toBeUndefined()
  expect(batchWords("[]")).toBeUndefined()
  expect(batchWords('{"days":[null],"server":{}}')?.days).toEqual([{ date: "", groups: [] }])
})
