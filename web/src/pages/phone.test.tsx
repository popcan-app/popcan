import { expect, mock, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import { StatusProvider } from "../shell/status"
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

test("Settings › Agents links to where the agent settings are", () => {
  const links = [...renderToStaticMarkup(<AgentLinks />).matchAll(/href="([^"]*)"/g)].map((m) => m[1])
  expect(links).toEqual(["/agent?tab=connections", "/agent?tab=settings", "/settings/access", "/settings/claude"])
})
