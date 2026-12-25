import { afterEach, expect, test } from "bun:test"
import { click, until } from "../../testing/dom"
import { field, openPage, says, there, type } from "../../testing/settings-page"
import { Agents } from "./agents"
import { Models } from "./models"

let page: ReturnType<typeof openPage> | undefined
afterEach(() => {
  page?.close()
  page = undefined
})

const model = {
  id: "m1",
  provider: "openai",
  name: "Home key",
  kind: "api",
  model: "gpt-5",
  baseUrl: "https://api.openai.com/v1",
  default: true,
  state: "ready",
  local: false,
  created: 1,
  usedToday: 1200,
  keySet: true,
}
const app = {
  ...model,
  id: "a1",
  provider: "codex",
  name: "Codex",
  kind: "external",
  model: "",
  baseUrl: "",
  default: false,
  state: "sign-in",
}
const tool = (name: string, state: string) => ({
  name,
  title: "",
  description: `What ${name} does`,
  state,
  enabled: false,
  ask: false,
  mutates: false,
})
const server = {
  id: "s1",
  name: "house",
  url: "https://house.example/mcp",
  private: false,
  enabled: true,
  reach: "chat",
  auth: "none",
  hasToken: false,
  created: 1,
  checkedAt: 2,
  tools: [tool("lights", "new")],
}
const answers = {
  "GET /api/v1/agent/connections": [model, app],
  "GET /api/v1/agent/externals": [],
  "GET /api/v1/agent/mcp-servers": [server],
  "GET /api/v1/models/roles": [
    { role: "agent", usedModel: "gpt-5", connectionName: "Home key", address: "api.openai.com", local: false },
    { role: "stt", problem: "none" },
  ],
}
const settings = {
  "agent.consent": { value: "true", options: [] },
  "models.consent": { value: "false", options: [] },
  "agent.enabled": { value: "true", options: [] },
}

for (const narrow of [false, true])
  test(`connections say what each of them needs (${narrow ? "phone" : "desk"})`, async () => {
    page = openPage(Models, answers, { settings, narrow })
    await says("Home key")
    await says("Not signed in")
    await says("New tool waits")
    await says("Goes to api.openai.com")
    expect(document.querySelector('a[href="/settings/agents/models/s1"]')).not.toBeNull()
  })

test("a model key is added in one dialog and its page opens", async () => {
  page = openPage(Models, { ...answers, "POST /api/v1/agent/connections": { ...model, id: "m2" } }, { settings })
  await click(await there("Add a connection"))
  await says("What do you want to connect?")
  await click(
    [...document.querySelectorAll("[role=dialog] button")].find((b) => b.textContent?.startsWith("Model key"))!,
  )
  await type(await field("Name"), "Second")
  await type(await field("Key"), "sk-test")
  await click(await there("Connect"))
  expect(page.asked).toHaveLength(1)
  expect(page.asked[0]).toMatchObject({ method: "POST", path: "/api/v1/agent/connections", body: { name: "Second" } })
})

test("a tool that waits is allowed on the page of its server", async () => {
  page = openPage(Models, answers, { settings, item: "s1" })
  await says("Waits for you")
  await click(await there("Allow lights"))
  expect(page.asked.length).toBe(1)
  expect(page.asked[0]!.path).toBe("/api/v1/agent/mcp-servers/s1/tools/lights")
})

test("removing a model key asks first", async () => {
  page = openPage(Models, answers, { settings, item: "m1" })
  await says("Does it work")
  await click(await there("Remove Home key"))
  await says("Remove Home key?")
  expect(page.asked).toEqual([])
  await click(await there("Remove"))
  expect(page.asked[0]).toMatchObject({ method: "DELETE", path: "/api/v1/agent/connections/m1" })
})

test("agents are paused with one switch", async () => {
  page = openPage(
    Agents,
    { "GET /api/v1/agent/connections": [], "GET /api/v1/tokens": [] },
    {
      settings: { "agents.work": { value: "true", options: [] } },
      narrow: true,
    },
  )
  await click(await until(() => document.querySelector("[role=switch]:not([disabled])"), "the switch"))
  expect(page.asked).toEqual([{ method: "PUT", path: "/api/v1/settings/agents.work", body: { value: "false" } }])
})
