import { expect, test } from "bun:test"
import { readFileSync } from "node:fs"
import { join } from "node:path"
import { renderToStaticMarkup } from "react-dom/server"
import { PromptRules } from "../pages/settings/agent-rules"
import { ConfirmDelete } from "./confirm-delete"

test("deleting starts with a closed question", () => {
  let gone = 0
  const html = renderToStaticMarkup(<ConfirmDelete question="Delete it for good?" onConfirm={() => gone++} />)
  expect(html).toContain('data-slot="inline-confirm-trigger"')
  expect(html).not.toContain("Delete it for good?")
  expect(gone).toBe(0)
})

test("the owner's rules are not dropped by one press", () => {
  const html = renderToStaticMarkup(<PromptRules setting={undefined} status={undefined} onSaved={() => undefined} />)
  expect(html).toContain('data-slot="inline-confirm-trigger"')
})

test("what is deleted for good is asked about first", () => {
  const deletes = {
    "agent.tsx": "state.remove(",
    "tasks.tsx": "tasksDelete({",
    "contacts.tsx": "contactsDelete({",
    "calendar.tsx": "calendarDelete({",
    "settings/agent-rules.tsx": "settingsReset({",
    "settings/repair.tsx": "a11yFixesDelete({",
  }
  for (const [file, call] of Object.entries(deletes)) {
    const src = readFileSync(join(import.meta.dir, "../pages", file), "utf8")
    const parts = src.split(call)
    expect([file, parts.length]).toEqual([file, 2])
    const before = parts[0] ?? ""
    expect([file, before.lastIndexOf("onConfirm=") > before.lastIndexOf("onClick=")]).toEqual([file, true])
  }
})
