import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import { chatCard } from "./chat-cards"
import { SkillDiffCard } from "./skill-diff"
import { patchLines, readChangedFiles, readSkillDiff } from "./skill-diff-model"
import { DRAWN, mutate } from "./testkit"

const patch =
  "@@ -3,2 +3,3 @@\n same\n-old <b>\n+new\n+++ plus\n\\ No newline at end of file\n@@ -40 +41 @@ fn()\n-a\n+b\n"
const card = (over: Record<string, unknown> = {}) => ({
  slug: "com-shop",
  state: "review",
  files: [{ path: "index.ts", status: "modified", added: 3, removed: 2, patch }],
  moreFiles: 0,
  checked: true,
  problems: [{ file: "index.ts", line: 4, error: true, message: "no <i>" }],
  moreProblems: 2,
  tests: "failed",
  failedTests: ["reads points"],
  reasons: ["new host example.com"],
  link: "https://phone.example/skills/com-shop",
  readAt: 1_800_000_000,
  ...over,
})
const draw = (over?: Record<string, unknown>, props = {}) =>
  renderToStaticMarkup(<SkillDiffCard data={{ card: card(over) }} {...props} />)

test("a patch becomes numbered lines", () => {
  expect(patchLines(patch)).toEqual([
    { kind: "context", text: "same", oldNumber: 3, newNumber: 3 },
    { kind: "remove", text: "old <b>", oldNumber: 4 },
    { kind: "add", text: "new", newNumber: 4 },
    { kind: "add", text: "++ plus", newNumber: 5 },
    { kind: "remove", text: "a", oldNumber: 40 },
    { kind: "add", text: "b", newNumber: 41 },
  ])
  expect(patchLines("--- a/x\n+++ b/x\n+loose")).toEqual([])
  expect(patchLines(`@@ -0,0 +1 @@\n${"+x\n".repeat(5000)}`).length).toBe(400)
})

test("the card shows the lines, the checks and the tests, and grants nothing", () => {
  const html = draw({}, { call: () => Promise.resolve({ text: "" }) })
  for (const text of [
    "com-shop",
    "Needs review",
    "old &lt;b&gt;",
    "3 added, 2 removed",
    "3 problems",
    "index.ts:4",
    "no &lt;i&gt;",
    "Tests failed",
    "reads points",
    "new host example.com",
    'href="https://phone.example/skills/com-shop"',
    "As of",
  ])
    expect(html).toContain(text)
  expect(html).not.toMatch(/<button(?![^>]*role="radio")/)
})

test("states, cuts and an empty change", () => {
  expect(draw({ state: "applied", problems: [], moreProblems: 0, tests: "passed" })).toContain("No problems found")
  expect(draw({ files: [], state: "saved" })).toContain("No changed files")
  expect(draw({ files: [{ ...card().files[0], cut: true }], moreFiles: 4 })).toContain("Only part of this file")
  expect(draw({ moreFiles: 1 })).toContain("1 more changed file")
  expect(draw({ checked: false })).not.toContain("Tests")
  expect(draw({ link: "javascript:alert(1)" })).not.toContain("href")
  for (const bad of [undefined, {}, { card: card({ state: "x" }) }])
    expect(renderToStaticMarkup(<SkillDiffCard data={bad} />)).toContain("can&#x27;t be shown here")
})

test("no data breaks the card", () => {
  let drawn = 0
  for (const raw of mutate({ card: card() }, 1500)) {
    if (readSkillDiff(raw) && (drawn += 1) <= DRAWN) renderToStaticMarkup(<SkillDiffCard data={raw} />)
  }
  let seed = 3
  const alphabet = ["@@ -1 +1 @@", "@@ -9", "+", "-", " ", "\\", "\r", "\ud800", "x", "\n", "\n"]
  for (let i = 0; i < 2000; i += 1) {
    let text = ""
    for (let j = 0; j < 30; j += 1) {
      seed = (Math.imul(seed, 1_103_515_245) + 12_345) >>> 0
      text += alphabet[(seed >>> 8) % alphabet.length] ?? ""
    }
    for (const line of patchLines(text)) expect(line.text).not.toContain("\n")
  }
})

test("the panel's chat draws it with a way to the skill", () => {
  const html = renderToStaticMarkup(<>{chatCard("c", "1.0", { name: "skill-diff", data: { card: card() } })}</>)
  expect(html).toContain("Open in Popcan")
  expect(html).not.toContain("phone.example")
})

test("a path named twice is shown once", () => {
  const files = readChangedFiles([
    { path: "a.ts", status: "added", patch: "" },
    { path: "a.ts", status: "deleted", patch: "" },
    { path: "b.ts", status: "modified", patch: "" },
  ])
  expect(files.map((f) => [f.path, f.status])).toEqual([
    ["a.ts", "added"],
    ["b.ts", "modified"],
  ])
})
