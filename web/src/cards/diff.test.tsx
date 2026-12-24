import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import { chatCard } from "./chat-cards"
import { DiffCard } from "./diff"
import { keepDiffMode, readDiffMode } from "./diff-mode"
import { readDiff } from "./diff-model"
import { DRAWN, mutate } from "./testkit"

const card = (over: Record<string, unknown> = {}) => ({
  files: [
    {
      path: "shared/money.ts",
      status: "modified",
      added: 1,
      removed: 1,
      patch: "@@ -1 +1 @@\n-export const rate = 2 <i>\n+export const rate = 3 <i>\n",
    },
  ],
  moreFiles: 0,
  changed: 2,
  conflicts: [],
  problems: [],
  moreProblems: 0,
  readAt: 1_800_000_000,
  ...over,
})
const draw = (over?: Record<string, unknown>) => renderToStaticMarkup(<DiffCard data={{ card: card(over) }} />)

test("the card shows the changed lines word by word and grants nothing", () => {
  const html = draw()
  for (const text of [
    "Changes to the workspace",
    "shared/money.ts",
    "1 added, 1 removed",
    "2 files differ from main in the draft",
    "No problems found",
    "rate = ",
    "&lt;i&gt;",
    "As of",
  ])
    expect(html).toContain(text)
  expect(html).not.toContain("<i>")
  expect(html).toMatch(/<mark[^>]*>3<\/mark>|data-word/)
})

test("problems, conflicts and cuts", () => {
  const html = draw({
    problems: [{ file: "shared/money.ts", line: 1, error: true, message: "no rate" }],
    moreProblems: 1,
    conflicts: ["shared/money.ts"],
    moreFiles: 2,
  })
  for (const text of [
    "2 problems",
    "shared/money.ts:1",
    "no rate",
    "Main changed these files too",
    "2 more changed files",
  ])
    expect(html).toContain(text)
  expect(draw({ files: [] })).toContain("No changed files")
  expect(draw({ changed: 1 })).toContain("1 file differs")
})

test("the layout the owner picked is kept, and a host without storage shows it unified", () => {
  const kept = new Map<string, string>()
  const storage = {
    getItem: (k: string) => kept.get(k) ?? null,
    setItem: (k: string, v: string) => void kept.set(k, v),
  }
  expect(readDiffMode(storage)).toBe("unified")
  keepDiffMode("split", storage)
  expect(readDiffMode(storage)).toBe("split")
  const broken = {
    getItem: () => {
      throw new Error("blocked")
    },
    setItem: () => {
      throw new Error("blocked")
    },
  }
  expect(readDiffMode(broken)).toBe("unified")
  keepDiffMode("split", broken)
  expect(readDiffMode(undefined)).toBe("unified")
})

test("no data breaks the card", () => {
  for (const bad of [undefined, {}, { card: { files: "x" } }])
    expect(renderToStaticMarkup(<DiffCard data={bad} />)).toContain("can&#x27;t be shown here")
  let drawn = 0
  for (const raw of mutate({ card: card() }, 1000)) {
    if (readDiff(raw) && (drawn += 1) <= DRAWN) renderToStaticMarkup(<DiffCard data={raw} />)
  }
})

test("the panel's chat draws it", () => {
  const html = renderToStaticMarkup(<>{chatCard("c", "1.0", { name: "diff", data: { card: card() } })}</>)
  expect(html).toContain("Changes to the workspace")
})
