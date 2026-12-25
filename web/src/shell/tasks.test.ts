import { expect, test } from "bun:test"
import type { Skill } from "../api/api.gen"
import { skillNodes, withParents } from "./skill-tree"
import { recentLook, recentPath } from "./tasks"

const skill = (slug: string) =>
  ({ slug, functions: [], meta: { name: slug, hosts: [], needs: [] } }) as unknown as Skill

test("a row opens its chat, its task or its skill", () => {
  expect(recentPath({ id: "c 1", kind: "chat" })).toBe("/agent/c%201")
  expect(recentPath({ id: "r1", kind: "run", task: "t1", skill: "plants" })).toBe("/tasks/t1?run=r1")
  expect(recentPath({ id: "r1", kind: "run", skill: "plants" })).toBe("/skills/plants?run=r1")
})

test("a run in the queue and a stopped one say so in words", () => {
  expect(recentLook("live")).toEqual({ state: "live" })
  expect(recentLook("queued")).toEqual({ state: "waiting", waitingLabel: "In the queue" })
  expect(recentLook("stopped")).toEqual({ state: "done", doneLabel: "Stopped" })
})

test("the tree shows the files of the skills whose files are known", () => {
  const files = { a: { treeHash: "t", files: [{ path: "lib/x.ts", content: "" }] } }
  const nodes = skillNodes([skill("a"), skill("b")], files, {})
  expect(nodes.map((n) => n.id)).toEqual(["a", "b"])
  expect(JSON.stringify(nodes[0])).toContain("a/lib/x.ts")
  expect(withParents("a/lib/x.ts")).toEqual(["a", "a/lib"])
  expect(withParents("a")).toEqual(["a"])
})
