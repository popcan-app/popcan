import { expect, mock, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import type { AgentStatus } from "../api/api.gen"
import { t } from "../i18n"
import { StatusProvider } from "../shell/status"
import { AgentLinks, agentPartLabel, ProblemNote } from "./settings-agents"
import { AGENT_PARTS, agentPartOf, agentPartPath } from "./settings-model"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { default: SettingsPage } = await import("./settings")

const draw = (params: Record<string, string>) =>
  renderToStaticMarkup(
    <StatusProvider>
      <SettingsPage match={{ params, query: new URLSearchParams() }} />
    </StatusProvider>,
  )

test("Settings › Agents links to every part and to the two pages beside it", () => {
  const links = [...renderToStaticMarkup(<AgentLinks />).matchAll(/href="([^"]*)"/g)].map((m) => m[1])
  expect(links).toEqual([...AGENT_PARTS.map((p) => agentPartPath(p)), "/settings/access", "/settings/claude"])
})

test("every part has an address, its name as a heading and a way back", () => {
  const there = Object.getOwnPropertyDescriptor(globalThis, "location")
  Object.defineProperty(globalThis, "location", { configurable: true, value: new URL("https://popcan.example/") })
  const pages = AGENT_PARTS.map((part) => [part, draw({ part })] as const)
  if (there) Object.defineProperty(globalThis, "location", there)
  else Reflect.deleteProperty(globalThis, "location")
  for (const [part, html] of pages) {
    expect([part, new RegExp(`<h2[^>]*>${agentPartLabel(part)}</h2>`).test(html)]).toEqual([part, true])
    expect(html).toContain(`aria-label="${t("agentp.part.back")}"`)
    expect(html).toMatch(/aria-current="page"[^>]*>(?:(?!<\/button>).)*Agents/)
  }
  expect(agentPartOf("nowhere")).toBeUndefined()
  for (const params of [{ tab: "agents" }, { part: "nowhere" }] as Record<string, string>[]) {
    const html = draw(params)
    expect(html).toMatch(/<h2[^>]*>Agents<\/h2>/)
    expect(html).not.toContain(t("agentp.part.back"))
  }
})

test("what keeps the agent from running is said with a way to mend it", () => {
  const status = { ready: false, enabled: false, connectionName: "" } as AgentStatus
  const html = renderToStaticMarkup(<ProblemNote status={status} connections={[]} />)
  expect(html).toContain(t("agentp.problem.disabled"))
  expect(html).toContain(t("agentp.problem.fix"))
  expect(renderToStaticMarkup(<ProblemNote status={{ ...status, ready: true }} connections={[]} />)).toBe("")
})
