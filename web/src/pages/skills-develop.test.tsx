import { afterEach, beforeEach, expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import type { Skill, SkillRun } from "../api/api.gen"
import type { Query } from "../lib/use-query"
import { StatusProvider } from "../shell/status"
import SkillsPage from "./skills"
import { RunBox, RunButton } from "./skills-run"
import { GitSide, SkillInfo, SkillNotices } from "./skills-side"
import { heldFunctions, heldParams } from "./skills-store"
import { SkillsTree } from "./skills-tree"

const real = globalThis.window
beforeEach(() => {
  globalThis.window = { addEventListener: () => {}, removeEventListener: () => {} } as unknown as typeof window
})
afterEach(() => {
  heldParams.change(() => ({}))
  heldFunctions.change(() => ({}))
  globalThis.window = real
})

const nothing = () => {}
const fn = (name: string, more: Partial<Skill["functions"][number]> = {}) =>
  ({ name, why: "", status: "approved", needs: [], newNeeds: [], newHosts: [], ...more }) as Skill["functions"][number]
const skill: Skill = {
  slug: "shop",
  kind: "app",
  app: "com.example.greenleaf",
  commit: "c",
  installed: true,
  treeHash: "abcdef0123456789",
  state: "active",
  updatedAt: 0,
  functions: [fn("promos"), fn("news", { status: "pending" })],
  meta: { name: "Greenleaf", hosts: [], needs: [] },
}
const answered = <T,>(data: T): Query<T> => ({ data, error: undefined, loading: false, updated: 1, reload: nothing })
const failed = <T,>(): Query<T> => ({
  data: undefined,
  error: new Error("no"),
  loading: false,
  updated: undefined,
  reload: nothing,
})
const page = () =>
  renderToStaticMarkup(
    <StatusProvider>
      <SkillsPage match={{ params: { "*": "shop/index.ts" }, query: new URLSearchParams() }} />
    </StatusProvider>,
  )

test("Develop shows the editor, the panel below and the side with the changes, not a live picture", () => {
  const html = page()
  for (const slot of ["develop-frame-editor", "develop-frame-panel", "develop-frame-side"])
    expect(html).toContain(`data-slot="${slot}"`)
  const tabs = [...html.matchAll(/role="tab"[^>]*data-state="(\w+)"[^>]*>.*?<span class="truncate">([^<]*)</g)]
  expect(tabs.map((m) => `${m[2]} ${m[1]}`)).toEqual([
    "Runs active",
    "Output inactive",
    "Problems inactive",
    "Phone inactive",
    "Changes active",
    "Skill inactive",
  ])
})

const box = () => renderToStaticMarkup(<RunBox skill={skill} unsaved onStarted={nothing} />)

test("Run is offered only for functions that run on their own, and typed parameters outlive the box", () => {
  heldParams.change(() => ({ "shop#promos": '{"limit":3}' }))
  expect(box()).toContain("limit")
  expect(box()).toContain("saved version")
  const views = { ...skill, functions: [fn("card", { view: { kind: "widget" } as never })] }
  expect(renderToStaticMarkup(<RunButton skill={views} unsaved={false} onStarted={nothing} />)).toBe("")
  expect(renderToStaticMarkup(<RunButton skill={skill} unsaved={false} onStarted={nothing} />)).toContain("Run")
})

test("the function chosen last is chosen again when the box opens", () => {
  heldParams.change(() => ({ "shop#news": '{"news":1}' }))
  expect(box()).not.toContain("news")
  heldFunctions.change(() => ({ shop: "news" }))
  expect(box()).toContain("news")
  heldFunctions.change(() => ({ shop: "gone" }))
  expect(box()).not.toContain("news")
})

test("a held skill and somebody editing it are told above the code", () => {
  const held = renderToStaticMarkup(<SkillNotices skill={{ ...skill, state: "held" }} onChange={nothing} />)
  expect(held).toContain("Resume")
  const busy = { ...skill, editing: { actor: "agent", by: "Built-in agent", background: false } as Skill["editing"] }
  expect(renderToStaticMarkup(<SkillNotices skill={busy} onChange={nothing} />)).toContain("Take over")
  expect(renderToStaticMarkup(<SkillNotices skill={skill} onChange={nothing} />)).toBe("")
})

const info = (runs: Query<SkillRun[]>) =>
  renderToStaticMarkup(
    <SkillInfo
      skill={skill}
      runs={runs}
      review={undefined}
      onReview={nothing}
      onRetryReview={nothing}
      onChange={nothing}
      onRan={nothing}
      saving={false}
      onDeleted={nothing}
    />,
  )

test("the skill's tab keeps its facts, functions, health, tests, artifacts and the way to delete it", () => {
  const html = info(answered<SkillRun[]>([]))
  for (const text of [
    "Greenleaf",
    "promos",
    "Revoke",
    "Load the changes again",
    "Health",
    "Run tests",
    "Artifacts",
    "Delete skill",
  ])
    expect(html).toContain(text)
})

const git = (remote: Parameters<typeof GitSide>[0]["remote"]) =>
  renderToStaticMarkup(
    <GitSide
      skill={skill}
      changes={[{ path: "index.ts", status: "modified" }]}
      message="Skip promos"
      onMessageChange={nothing}
      onCommit={nothing}
      committing={false}
      blocked={false}
      error={undefined}
      onOpenChange={nothing}
      remote={remote}
      onRemoteChanged={nothing}
      onReverted={nothing}
    />,
  )

test("runs and the mirror that could not be read are failures, not empty lists", () => {
  expect(info(failed())).toContain('data-slot="load-error"')
  expect(git(failed())).toContain('data-slot="load-error"')
  expect(git(failed())).not.toContain("No mirror")
  const ok = git(answered({ configured: false, ahead: 0, branch: "main", lastError: "" } as never))
  for (const text of ["No mirror", "Set up a mirror", "Skip promos", "index.ts", "History"]) expect(ok).toContain(text)
})

test("the tree stands on its own, with the way to a new folder", () => {
  const html = renderToStaticMarkup(<SkillsTree current="/agent-data" onOpen={nothing} />)
  expect(html).toMatch(/aria-label="New folder"[^>]*disabled|disabled[^>]*aria-label="New folder"/)
  expect(html).toContain('role="status"')
})
