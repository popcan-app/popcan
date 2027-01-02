import { afterEach, expect, mock, test } from "bun:test"
import type { Task } from "../api/api.gen"
import { click, press, type, until, type Mounted } from "../testing/dom"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { heading, holding, named, openPage, restore, serve, setNarrow } = await import("../testing/page")
const { t } = await import("../i18n")
const { default: Tasks } = await import("./tasks")

let app: Mounted | undefined

afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.replaceChildren()
  restore()
})

const task = {
  id: "task_1",
  name: "Morning check",
  kind: "agent",
  enabled: true,
  profile: 0,
  prompt: "Look for parcels that arrive today.",
  cron: "0 8 * * *",
  updatedAt: 1,
} as unknown as Task
const chat = {
  id: "chat_1",
  title: "Morning check",
  source: "task",
  taskId: "task_1",
  status: "done",
  createdAt: 1_760_000_000,
  updatedAt: 1_760_000_060,
  inputTokens: 1200,
  outputTokens: 300,
}

const tasks = (more: object = {}, last: object = {}, state = "done") =>
  serve({
    "/tasks": [{ ...task, ...more }],
    "/agent/chats": [{ ...chat, ...last }],
    "/tasks-recent": { items: [{ kind: "chat", id: "chat_1", at: 1, title: "Morning check", state }] },
    "/settings": [],
    "/skills": [],
    "PUT /tasks/task_1": (sent: { body: unknown }) => sent.body,
    "POST /tasks/task_1/run": {},
    "DELETE /tasks/task_1": {},
    "/apps/workspaces": {
      apps: [{ app: "com.example.browser", package: "com.example.browser", label: "Chrome", user: 0 }],
    },
  })

const dock = () => document.querySelector<HTMLElement>('[data-slot="page-dock"]')
const more = () => document.querySelector<HTMLElement>('[data-slot="page-header-extra"] [data-slot="more-menu"]')

test("on a narrow screen a task has its one button under the thumb and Delete in the menu", async () => {
  setNarrow(true)
  const sent = tasks()
  app = await openPage("/tasks/task_1", Tasks)
  await until(() => heading() === "Morning check", "the task")
  await click(await until(() => dock() && named(t("tasks.detail.runNow"), "button", dock()!), "Run now"))
  await until(() => sent.some((s) => s.method === "POST"), "the run")
  await click(await until(more, "More"))
  await click(await until(() => named(t("common.action.delete"), "[role=menuitem]"), "Delete"))
  await until(() => document.querySelector('[role="alertdialog"]'), "the question")
  expect(sent.some((s) => s.method === "DELETE")).toBe(false)
  await click(named(t("common.action.delete"), "button", document.querySelector('[role="alertdialog"]')!)!)
  await until(() => sent.some((s) => s.method === "DELETE"), "the deletion")
})

test("on a wide screen the button is in the top line and there is no dock", async () => {
  setNarrow(false)
  tasks()
  app = await openPage("/tasks/task_1", Tasks)
  await until(() => named(t("tasks.detail.runNow"), "button", document.querySelector("header")!), "Run now")
  await click(await until(() => holding(t("tasks.when.title")), "When"))
  await until(() => document.querySelector('[role="dialog"]'), "the time")
  expect(document.querySelector('[role="dialog"]')?.textContent).toContain(t("tasks.when.schedule"))
})

test("a change of the text keeps the rest of the task", async () => {
  setNarrow(true)
  const sent = tasks()
  app = await openPage("/tasks/task_1", Tasks)
  await click(await until(() => named(t("common.action.edit")), "Edit"))
  const box = await until(() => document.querySelector('[role="dialog"]'), "the text")
  expect(box.querySelector("textarea")?.value).toBe("Look for parcels that arrive today.")
  await click(named(t("common.action.save"), "button", box)!)
  await until(() => sent.some((s) => s.method === "PUT"), "the save")
  expect(sent.find((s) => s.method === "PUT")?.body).toMatchObject({
    name: task.name,
    prompt: task.prompt,
    cron: "0 8 * * *",
  })
  await until(() => !document.querySelector('[role="dialog"]'), "the end of the question")
})

test("a dialog sends only its part and leaves the rest as the server has it", async () => {
  setNarrow(true)
  const kept = { every: "monthly", cron: undefined, params: undefined, sendLimits: { sms: 1 } }
  const sent = tasks(kept)
  app = await openPage("/tasks/task_1", Tasks)
  await click(await until(() => named(t("common.action.edit")), "Edit"))
  const box = await until(() => document.querySelector('[role="dialog"]'), "the text")
  await click(named(t("common.action.save"), "button", box)!)
  await until(() => sent.some((s) => s.method === "PUT"), "the save")
  const body = sent.find((s) => s.method === "PUT")?.body
  expect(body).toMatchObject({ prompt: task.prompt, every: "monthly" })
  expect(body).not.toHaveProperty("sendLimits")
})

test("a task that waits leads to its chat, and one that works can be stopped", async () => {
  setNarrow(true)
  tasks({}, { status: "running" }, "waiting")
  app = await openPage("/tasks/task_1", Tasks)
  await click(await until(() => dock() && named(t("tasks.detail.answer"), "button", dock()!), "Answer"))
  expect(location.pathname).toBe("/agent/chat_1")
  app.unmount()
  tasks({}, { status: "running" }, "running")
  app = await openPage("/tasks/task_1", Tasks)
  await until(() => dock() && named(t("common.action.stop"), "button", dock()!), "Stop")
})

const script = {
  kind: "script",
  prompt: undefined,
  ref: "weather#today",
  params: { city: "Riga", code: "20" },
}
const question = () => document.querySelector('[role="alertdialog"]')

async function askDelete() {
  await click(await until(more, "More"))
  await click(await until(() => named(t("common.action.delete"), "[role=menuitem]"), "Delete"))
  return (await until(question, "the question")).textContent
}

test("the question before a task is deleted says what goes with it and what stays", async () => {
  setNarrow(false)
  tasks({}, { status: "running" }, "running")
  app = await openPage("/tasks/task_1", Tasks)
  await until(() => holding(t("common.action.stop")), "Stop")
  const running = await askDelete()
  expect(running).toContain(t("tasks.delete.title", { name: task.name }))
  expect(running).toContain(t("tasks.delete.agent"))
  expect(running).toContain(t("tasks.delete.running"))
  app.unmount()
  document.body.replaceChildren()
  tasks(script)
  app = await openPage("/tasks/task_1", Tasks)
  const still = await askDelete()
  expect(still).toContain(t("tasks.delete.script"))
  expect(still).not.toContain(t("tasks.delete.running"))
})

const field = (label: string) => `[role="dialog"] [aria-label="${label}"]`

test("the values of a function are rows of a name and a value", async () => {
  setNarrow(true)
  const sent = tasks(script)
  app = await openPage("/tasks/task_1", Tasks)
  await click(await until(() => holding('city Riga, code "20"'), "the values in the row"))
  const box = await until(() => document.querySelector('[role="dialog"]'), "the values")
  await click(named(t("tasks.values.remove", { number: 1 }), "button", box)!)
  await click(named(t("tasks.values.add"), "button", box)!)
  expect(document.activeElement?.getAttribute("aria-label")).toBe(t("tasks.values.nameOf", { number: 2 }))
  await type(field(t("tasks.values.valueOf", { number: 2 })), "3")
  await until(() => box.textContent?.includes(t("tasks.values.unnamed")), "what is missing")
  expect(named(t("common.action.save"), "button", box)?.hasAttribute("disabled")).toBe(true)
  await type(field(t("tasks.values.nameOf", { number: 2 })), "days")
  await click(named(t("common.action.save"), "button", box)!)
  const put = await until(() => sent.find((s) => s.method === "PUT"), "the save")
  expect(put.body).toMatchObject({ ref: "weather#today", params: { code: "20", days: 3 } })
})

test("another change leaves the values of a function as they are, whatever their form", async () => {
  const params = { text: "x".repeat(9000) }
  for (const kept of [["Riga", 3], params]) {
    setNarrow(false)
    const sent = tasks({ ...script, params: kept })
    app = await openPage("/tasks/task_1", Tasks)
    await click(await until(() => holding(t("tasks.edit.profile")), "the row"))
    const box = await until(() => document.querySelector('[role="dialog"]'), "the values")
    await click(named(t("common.action.save"), "button", box)!)
    const put = await until(() => sent.find((s) => s.method === "PUT"), "the save")
    expect(put.body).toMatchObject({ params: kept })
    app.unmount()
    document.body.replaceChildren()
  }
})

const settingsOf = async () => {
  await click(await until(() => holding(t("tasks.edit.profile")), "the row"))
  const box = await until(() => document.querySelector('[role="dialog"]'), "the settings")
  return { box, leave: await until(() => box.querySelector<HTMLElement>('[role="switch"]'), "the switch") }
}

for (const [kind, of] of [
  ["a prompt", {}],
  ["a function", script],
] as const)
  test(`the app of ${kind} is left open only when the owner says so`, async () => {
    setNarrow(true)
    const sent = tasks(of)
    app = await openPage("/tasks/task_1", Tasks)
    const { box, leave } = await settingsOf()
    expect(document.querySelector(`label[for="${leave.id}"]`)?.textContent).toBe(t("tasks.edit.leaveOpen"))
    expect(leave.getAttribute("aria-checked")).toBe("false")
    await click(named(t("common.action.save"), "button", box)!)
    const plain = await until(() => sent.find((s) => s.method === "PUT"), "the first save")
    expect(plain.body).not.toHaveProperty("leaveOpen")
    await until(() => !document.querySelector('[role="dialog"]'), "the end of the first save")
    const again = await settingsOf()
    await click(again.leave)
    await click(named(t("common.action.save"), "button", again.box)!)
    const put = await until(() => sent.filter((s) => s.method === "PUT")[1], "the second save")
    expect(put.body).toMatchObject({ leaveOpen: true, name: task.name })
  })

test("a task that leaves its app open says so, keeps it through another change, and can stop doing it", async () => {
  setNarrow(false)
  const sent = tasks({ leaveOpen: true })
  app = await openPage("/tasks/task_1", Tasks)
  await until(() => holding(t("tasks.edit.leaveOpen")), "the choice in the row")
  await click(await until(() => named(t("common.action.edit")), "Edit"))
  const text = await until(() => document.querySelector('[role="dialog"]'), "the text")
  await click(named(t("common.action.save"), "button", text)!)
  const kept = await until(() => sent.find((s) => s.method === "PUT"), "the first save")
  expect(kept.body).toMatchObject({ leaveOpen: true })
  await until(() => !document.querySelector('[role="dialog"]'), "the end of the first save")
  const { box, leave } = await settingsOf()
  expect(leave.getAttribute("aria-checked")).toBe("true")
  await click(leave)
  await click(named(t("common.action.save"), "button", box)!)
  const put = await until(() => sent.filter((s) => s.method === "PUT")[1], "the second save")
  expect(put.body).not.toHaveProperty("leaveOpen")
})

const recent = (id: string, title: string, state: string) => ({ kind: "chat", id, at: 1, title, state })

test("work that waits for the owner stands first, then what goes on", async () => {
  setNarrow(true)
  serve({
    "/tasks": [task],
    "/skills": [],
    "/tasks-recent": {
      items: [recent("a", "Ended", "done"), recent("b", "Goes on", "running"), recent("c", "Asks", "waiting")],
    },
  })
  app = await openPage("/tasks", Tasks)
  await until(() => holding("Asks", "a"), "the rows")
  const order = [...document.querySelectorAll("section h2, section h3")].map((e) => e.textContent)
  expect(order).toEqual([
    t("tasks.group.waiting"),
    t("tasks.group.working"),
    t("tasks.scheduled.title"),
    t("tasks.recent.title"),
  ])
})

const printed = {
  cron: undefined,
  hook: { on: "file", app: "com.example.browser", kind: "print", type: "application/pdf" },
}

for (const narrow of [true, false])
  test(`a task that a file starts says so in plain words, on a ${narrow ? "narrow" : "wide"} screen`, async () => {
    setNarrow(narrow)
    tasks(printed)
    app = await openPage("/tasks/task_1", Tasks)
    await until(() => holding("When Chrome prints a PDF"), "the start of the task")
    app.unmount()
    app = await openPage("/tasks", Tasks)
    await until(() => document.body.textContent?.includes("When Chrome prints a PDF"), "the start in the list")
  })

const choose = async (label: string, option: string) => {
  const name = await until(() => [...document.querySelectorAll("label")].find((l) => l.textContent === label), label)
  document.getElementById(name.htmlFor)?.focus()
  await press("Enter")
  await click(await until(() => holding(option, "[role=option]"), option))
}

test("a task is made to start when an app downloads a file", async () => {
  setNarrow(false)
  const sent = tasks(printed)
  app = await openPage("/tasks/task_1", Tasks)
  await click(await until(() => holding(t("tasks.when.title")), "When"))
  await choose(t("tasks.hook.file.by"), t("tasks.hook.file.byDownload"))
  await choose(t("tasks.hook.type.label"), t("tasks.hook.type.any"))
  await click(named(t("common.action.save"), "button", document.querySelector('[role="dialog"]')!)!)
  await until(() => sent.some((s) => s.method === "PUT"), "the save")
  expect(sent.find((s) => s.method === "PUT")?.body).toMatchObject({
    hook: { on: "file", app: "com.example.browser", kind: "download" },
  })
})
