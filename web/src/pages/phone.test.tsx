import { expect, mock, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import { StatusProvider } from "../shell/status"
import { SECTIONS } from "../shell/sections"
import { t } from "../i18n"
import { AgentLinks } from "./settings-agents"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { default: PhonePage } = await import("./phone")

const html = renderToStaticMarkup(
  <StatusProvider>
    <PhonePage />
  </StatusProvider>,
)

test("the phone has a page of its own with its name as a heading", () => {
  expect(html).toMatch(/<h1[^>]*>Phone<\/h1>/)
  expect(html).toMatch(/<h1[^>]*>The phone<\/h1>/)
  expect(html).not.toContain('data-slot="phone-layout-list"')
})

test("the sidebar lists every section under its placement", () => {
  for (const s of SECTIONS) expect(html).toContain(t(`shell.section.${s.id}`))
  for (const group of ["yours", "tasks", "develop", "phoneSetup", "account"] as const)
    expect(html).toContain(t(`shell.group.${group}`))
})

test("Settings › Agents links to where the agent settings are", () => {
  const links = [...renderToStaticMarkup(<AgentLinks />).matchAll(/href="([^"]*)"/g)].map((m) => m[1])
  expect(links).toEqual(["/agent?tab=connections", "/agent?tab=settings", "/settings/access", "/settings/claude"])
})
