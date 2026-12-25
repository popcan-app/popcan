import { afterEach, expect, mock, test } from "bun:test"
import { click, press, settle, until } from "../../testing/dom"
import { control, field, openPage, Refusal, says, there, type } from "../../testing/settings-page"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { Agents } = await import("./agents")
const { Keys } = await import("./keys")
const { PopcanLink } = await import("./popcan")
const { Rules } = await import("./rules")

let page: ReturnType<typeof openPage> | undefined
afterEach(() => {
  page?.close()
  page = undefined
})

const words = "amber basket canal drift ember forest garden harbour island jacket kettle ladder"

async function leave(input: HTMLInputElement) {
  input.dispatchEvent(new FocusEvent("focusout", { bubbles: true }))
  for (let i = 0; i < 5; i++) await settle()
}

const setting = (value: string) => ({ value, options: [] })

const input = (name: string) =>
  until(() => {
    const found = control(name) as HTMLInputElement | undefined
    return found?.value ? found : undefined
  }, name)

test("the 12 words stay until they are saved", async () => {
  page = openPage(PopcanLink, {
    "GET /api/v1/link": { bundleVersion: 1, enabled: true, identity: false, pinned: true, receives: [] },
    "POST /api/v1/link/id/create": { phrase: words, id: "x", shortId: "x" },
  })
  await click(await there("Make an ID"))
  await click(await there("Make it"))
  await says("Your 12 words")
  await press("Escape")
  await settle()
  expect(document.body.textContent).toContain("Your 12 words")
})

test("a key that is being made is not lost by closing its dialog", async () => {
  const made = Promise.withResolvers<unknown>()
  page = openPage(Keys, {
    "GET /api/v1/tokens": [],
    "POST /api/v1/tokens": () => made.promise,
  })
  await click(await there("New key"))
  await type(await field("Name of the program"), "Reader")
  await click(await there("Make the key"))
  await click(await there("Cancel"))
  made.resolve({ id: "k", token: "shown-once" })
  await says("shown-once")
})

test("a limit the server refused does not stay in the field", async () => {
  page = openPage(
    Agents,
    { "PUT /api/v1/settings/agents.smsDay": new Refusal(422, { detail: "no" }) },
    {
      settings: {
        "agents.work": setting("true"),
        "agents.send": setting("limit"),
        "agents.smsDay": setting("5"),
        "agents.mailDay": setting("20"),
      },
    },
  )
  const limit = await input("SMS per day")
  await type(limit, "50")
  await leave(limit)
  expect(page.asked).toHaveLength(1)
  expect(limit.value).toBe("5")
})

test("a package source the server refused does not stay in the field", async () => {
  page = openPage(
    Rules,
    { "PUT /api/v1/settings/npm.registry": new Refusal(422, { detail: "no" }) },
    { settings: { "npm.registry": "https://registry.example", "agent.httpAllow": "*" } },
  )
  const source = await input("Package source")
  await type(source, "https://other.example")
  await leave(source)
  expect(page.asked).toHaveLength(1)
  expect(source.value).toBe("https://registry.example")
})
