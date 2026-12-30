import { afterEach, expect, mock, test } from "bun:test"
import type { ComponentProps } from "react"
import { mount, until, type Mounted } from "../testing/dom"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { restore, serve } = await import("../testing/page")
const { ReviewPane } = await import("./skills-review")
const { StatusProvider } = await import("../shell/status")

type Props = ComponentProps<typeof ReviewPane>

let app: Mounted | undefined

afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.replaceChildren()
  restore()
})

const nothing = { added: [], removed: [], unchanged: [] }
const hook = { on: "file", run: "keep", app: "com.example.browser", kind: "print", type: "application/pdf" } as const
const line = "Starts keep on a printed file of com.example.browser and gives it the name and place"

const skill = {
  slug: "papers",
  treeHash: "tree",
  state: "active",
  functions: [{ name: "keep", status: "pending", needs: [], newNeeds: [], newHosts: [] }],
  meta: { name: "Papers", hosts: [], needs: [], declared: { hooks: [hook] } },
} as unknown as Props["skill"]

const review = {
  slug: "papers",
  treeHash: "tree",
  reviewHash: "review",
  commits: [],
  problems: [],
  missed: [],
  hosts: nothing,
  needs: nothing,
  declared: { ...nothing, added: [line] },
  functions: [{ name: "keep", hosts: nothing, needs: { ...nothing, added: ["files.read", "files.write"] } }],
  files: [{ path: "index.ts", status: "added", before: "", after: "export {}", functions: ["keep"] }],
} as unknown as Props["review"]

const nobody = () => undefined
const text = () => document.body.textContent ?? ""

test("the approval of a skill says in plain words which file starts it and what it may do with files", async () => {
  serve({ "/apps/workspaces": { apps: [{ ...hook, package: hook.app, label: "Chrome", user: 0 }] } })
  app = mount(
    <StatusProvider>
      <ReviewPane
        skill={skill}
        review={review}
        latest={undefined}
        onLatest={nobody}
        onOpenFile={nobody}
        onClose={nobody}
        onDone={nobody}
        onStale={nobody}
      />
    </StatusProvider>,
  )
  await until(() => text().includes("When Chrome prints a PDF, it runs keep"), "the start in plain words")
  expect(text()).not.toContain(line)
  expect(text()).toContain("Read the files on the phone")
  expect(text()).toContain("Rename, move and delete files on the phone")
})
