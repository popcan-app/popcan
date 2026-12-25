import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import { limitsDraft } from "./settings/send-limits-model"
import { NEW_TOKEN_MODE, newTokenRequest } from "./settings/model"
import { NewTokenMode } from "./settings/tokens"
import { NewTaskForm } from "./tasks-new"
import { newTask } from "./tasks-model"

test("a new task can be made with limits of its own", () => {
  const html = renderToStaticMarkup(
    <NewTaskForm refs={["shop#pay"]} onCancel={() => undefined} onCreated={() => undefined} />,
  )
  for (const label of ["SMS per day", "SMS per month", "Mail recipients per week", "No limit", "0 always asks"])
    expect(html).toContain(label)
  expect(html).not.toContain('role="alert"')
})

test("the limits go with the request that makes the task", () => {
  const limits = limitsDraft(undefined)
  const draft = { name: "Digest", kind: "script", ref: "shop#pay", prompt: "", limits } as const
  expect(newTask(draft)).toEqual({
    name: "Digest",
    kind: "script",
    enabled: false,
    cron: "0 9 * * *",
    ref: "shop#pay",
    prompt: undefined,
    sendLimits: { sms: {}, mail: {} },
  })
  const some = { sms: { ...limits.sms, day: "0" }, mail: { ...limits.mail, month: " 20 " } }
  expect(newTask({ ...draft, kind: "agent", prompt: "Say hi", limits: some })).toMatchObject({
    ref: undefined,
    prompt: "Say hi",
    sendLimits: { sms: { day: 0 }, mail: { month: 20 } },
  })
  expect(newTask({ ...draft, limits: { ...some, sms: { ...limits.sms, week: "many" } } })).toBeUndefined()
})

test("a new token starts as an everyday one and the choice is sent", () => {
  expect(NEW_TOKEN_MODE).toBe("lite")
  const v = { name: "Claude", capabilities: ["mcp.use"], expiry: "7" }
  expect(newTokenRequest(v, NEW_TOKEN_MODE, 30)).toEqual({ name: "Claude", mode: "lite", scopes: ["mcp.use"], days: 7 })
  expect(newTokenRequest({ ...v, expiry: "" }, "dev", 30)).toMatchObject({ mode: "dev", days: 30 })
})

const modeField = (mode: "lite" | "dev", mcp: boolean) =>
  renderToStaticMarkup(<NewTokenMode mode={mode} mcp={mcp} onChange={() => undefined} />)

test("the choice of mode says what each one opens", () => {
  expect(modeField("lite", true)).toContain("chats with your agent")
  expect(modeField("lite", false)).toContain("Wallet, calendar and contacts")
  expect(modeField("lite", false)).not.toContain("chats with your agent")
  expect(modeField("dev", true)).toContain("tools that write code")
})
