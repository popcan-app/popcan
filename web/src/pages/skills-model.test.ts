import { expect, spyOn, test } from "bun:test"
import type { ReviewFile, ReviewSet, Skill, SkillRun } from "../api/api.gen"
import { ApiError } from "../api/request"
import { has } from "../i18n"
import {
  afterFailedSave,
  afterSave,
  approveBlocked,
  gateFailure,
  approveRequest,
  artifactData,
  capMessage,
  changesOf,
  commitsOf,
  conflictsOf,
  dropEdit,
  dropSkill,
  editFile,
  editorText,
  foldersOf,
  footprintLines,
  editingNotice,
  kindLabel,
  stateNotice,
  keepMine,
  languageOf,
  mergeFiles,
  newFileError,
  newFilePath,
  needKeys,
  outputOf,
  fileHookWords,
  permissionsFor,
  permissionsOf,
  problemsIn,
  problemsOf,
  remoteError,
  remoteProblem,
  REVIEW_LINES,
  reviewBasis,
  reviewDiff,
  reviewEntries,
  reviewError,
  reviewFailed,
  reviewKey,
  skillPath,
  skillRoute,
  afterClose,
  fileRoute,
  filePath,
  openFiles,
  placeOf,
  shownSkill,
  shownRun,
  startedBy,
  watchedRun,
  workOf,
  reviewOutdated,
  runSummary,
  showBlob,
  splitId,
  starterOf,
  template,
  treeOf,
  unseenFor,
  validSlug,
  type Edits,
} from "./skills-model"

const skill = (slug: string): Skill => ({
  slug,
  kind: "workflow",
  commit: "c",
  installed: true,
  treeHash: "t",
  state: "active",
  updatedAt: 0,
  functions: [],
  meta: { name: slug, hosts: [], needs: [] },
})

test("slugs follow the server's rule", () => {
  expect(validSlug("weather-2", [])).toBe(true)
  for (const bad of ["", "2x", "Weather", "a_b", "types", "x".repeat(65), "weather"])
    expect(validSlug(bad, ["weather"])).toBe(false)
})

test("the template names the skill and exports one function", () => {
  const [f] = template("parcel-tracker")
  expect(f?.path).toBe("index.ts")
  expect(f?.content).toContain('name: "Parcel Tracker"')
})

test("tree lists only the open skill's files, folders first, dirty marked", () => {
  const t = treeOf(
    [skill("weather"), skill("greenleaf")],
    "weather",
    ["index.ts", "fixtures/http.json", "a.test.ts"],
    new Map([
      ["weather/index.ts", "modified"],
      ["weather/fixtures/http.json", "added"],
    ]),
    { "weather/index.ts": { text: "x", base: "y" }, "greenleaf/index.ts": { text: "x", base: "y" } },
  )
  expect(t.map((n) => n.id)).toEqual(["greenleaf", "weather"])
  expect(t[0]?.children).toEqual([])
  const kids = t[1]?.children ?? []
  expect(kids.map((n) => n.name)).toEqual(["fixtures", "a.test.ts", "index.ts"])
  expect(kids[0]?.children?.[0]).toMatchObject({ id: "weather/fixtures/http.json", status: "added" })
  expect(t.map((n) => n.status)).toEqual(["modified", undefined])
  expect(kids[2]?.status).toBe("modified")
})

test("ids split into slug and path", () => {
  expect(splitId("weather")).toEqual({ slug: "weather", path: "" })
  expect(splitId("weather/fixtures/http.json")).toEqual({ slug: "weather", path: "fixtures/http.json" })
})

const run: SkillRun = {
  id: "run_1",
  caller: "owner",
  callerKind: "owner",
  display: 0,
  function: "today",
  logs: [
    { level: "info", text: "a" },
    { level: "warn", text: "b" },
    { level: "weird", text: "c" },
  ],
  profile: 0,
  queuedAt: 10,
  startedAt: 12,
  finishedAt: 15,
  ref: "weather#today",
  skill: "weather",
  status: "failed",
  error: "boom",
  steps: [],
}

test("runs and output", () => {
  const s = runSummary(run, (at) => `at${at}`)
  expect(s).toMatchObject({ result: "failed", durationMs: 3000, startedText: "at12", device: "You" })
  expect(
    runSummary({ ...run, status: "queued", startedAt: undefined, finishedAt: undefined }, String).durationMs,
  ).toBeNull()
  expect(runSummary({ ...run, status: "queued-timeout" }, String).result).toBe("cancelled")
  expect(outputOf(run).map((l) => l.level)).toEqual(["info", "warn", "info", "error"])
  expect(outputOf(undefined)).toEqual([])
})

const files = [
  { path: "index.ts", content: "one" },
  { path: "lib/a.ts", content: "a\r\nb\r\n" },
]

const type = (edits: Edits, id: string, text: string, saved = files) =>
  editFile(edits, id, text, saved.find((f) => `weather/${f.path}` === id)?.content)

test("edits show as changes, going back to the saved text is no change", () => {
  let e = type({}, "weather/index.ts", "two")
  e = type(e, "weather/new/x.md", "")
  e = type(e, "greenleaf/index.ts", "other skill")
  expect(changesOf(e, "weather", files)).toEqual([
    { path: "index.ts", status: "modified" },
    { path: "new/x.md", status: "added" },
  ])
  expect(mergeFiles(files, e, "weather")).toEqual([
    { path: "index.ts", content: "two" },
    { path: "lib/a.ts", content: "a\r\nb\r\n" },
    { path: "new/x.md", content: "" },
  ])
  expect(conflictsOf(e, "weather", files)).toEqual([])
  expect(changesOf(type(e, "weather/index.ts", "one"), "weather", files)).toEqual([
    { path: "new/x.md", status: "added" },
  ])
  expect(changesOf(type({}, "weather/lib/a.ts", editorText("a\r\nb\r\n")), "weather", files)).toEqual([])
  expect(Object.keys(dropSkill(e, "weather"))).toEqual(["greenleaf/index.ts"])
})

test("text typed while a save is in flight stays an edit on top of what was saved", () => {
  const before = type(type({}, "weather/index.ts", "two"), "greenleaf/index.ts", "mine")
  const sent = mergeFiles(files, before, "weather")
  const during = editFile(before, "weather/index.ts", "three", "one", true)
  const after = afterSave(during, "weather", sent)
  expect(after["weather/index.ts"]).toEqual({ text: "three", base: "two" })
  expect(after["greenleaf/index.ts"]?.text).toBe("mine")
  expect(conflictsOf(after, "weather", sent)).toEqual([])
  expect(Object.keys(afterSave(before, "weather", sent))).toEqual(["greenleaf/index.ts"])
})

test("undoing to the old text while a save is in flight is not lost", () => {
  const before = type({}, "weather/index.ts", "two")
  const sent = mergeFiles(files, before, "weather")
  const during = editFile(before, "weather/index.ts", "one", "one", true)
  expect(changesOf(afterSave(during, "weather", sent), "weather", sent)).toEqual([
    { path: "index.ts", status: "modified" },
  ])
  expect(afterFailedSave(during, "weather", files)).toEqual({})
})

test("a failed save keeps every edit", () => {
  const e = type(type({}, "weather/index.ts", "two"), "greenleaf/index.ts", "mine")
  expect(afterFailedSave(e, "weather", files)).toEqual(e)
})

test("a revert, a reject or another writer turns an edit into a conflict until the owner decides", () => {
  const e = type(type({}, "weather/index.ts", "two"), "weather/lib/a.ts", "mine")
  const reverted = [{ path: "index.ts", content: "zero" }]
  expect(conflictsOf(e, "weather", reverted)).toEqual(["index.ts", "lib/a.ts"])
  const typed = type(e, "weather/index.ts", "two!", reverted)
  expect(conflictsOf(typed, "weather", reverted)).toContain("index.ts")
  const kept = keepMine(typed, "weather/index.ts", "zero")
  expect(conflictsOf(kept, "weather", reverted)).toEqual(["lib/a.ts"])
  const done = dropEdit(kept, "weather/lib/a.ts")
  expect(conflictsOf(done, "weather", reverted)).toEqual([])
  expect(mergeFiles(reverted, done, "weather")).toEqual([{ path: "index.ts", content: "two!" }])
  expect(keepMine({}, "weather/index.ts", "x")).toEqual({})
})

test("commit messages are capped without cutting a character", () => {
  expect(capMessage("ok")).toBe("ok")
  expect(Array.from(capMessage("😀".repeat(300)))).toHaveLength(200)
})

test("a new folder comes with a first file the server accepts", () => {
  const taken = ["index.ts", "lib/a.ts"]
  expect(newFilePath(" lib/parsers/ ", " b.ts ")).toBe("lib/parsers/b.ts")
  expect(newFileError("lib", "b.ts", taken)).toBeUndefined()
  for (const [folder, file] of [
    ["", "a.ts"],
    [".git", "a.ts"],
    ["lib", ".keep"],
    ["..", "a.ts"],
    ["a//b", "a.ts"],
    ["/a", "a.ts"],
    ["a", ""],
    ["a", "b/c.ts"],
    ["a\\b", "c.ts"],
    ["a".repeat(200), "c.ts"],
  ] as const)
    expect(newFileError(folder, file, taken)).toBe("name")
  for (const [folder, file] of [
    ["lib", "a.ts"],
    ["index.ts", "a.ts"],
  ] as const)
    expect(newFileError(folder, file, taken)).toBe("taken")
  expect(["a/x.ts", "a/x.json", "a/x.md"].map(starterOf)).toEqual(["export {}\n", "{}\n", ""])
  expect(foldersOf("weather/lib/deep/a.ts")).toEqual(["weather/lib", "weather/lib/deep"])
  expect(foldersOf("weather/index.ts")).toEqual([])
})

test("languages by extension", () => {
  expect(["a.ts", "a.mjs", "a.json", "README.md", "x.txt", "ts"].map(languageOf)).toEqual([
    "typescript",
    "typescript",
    "json",
    "markdown",
    "plain",
    "plain",
  ])
})

const problem = { id: "p1", file: "lib/a.ts", line: 2, column: 3, severity: "error" as const, message: "nope" }

test("problems come from the error body and go stale with the text", () => {
  expect(problemsIn({ detail: "x", problems: [problem, { id: 1 }, null] })).toEqual([problem])
  for (const body of [undefined, null, "x", {}, { problems: "x" }]) expect(problemsIn(body)).toBeUndefined()
  const s = skill("weather")
  expect(problemsOf(s, { files, problems: [problem] }, [...files])).toEqual([{ ...problem, file: "weather/lib/a.ts" }])
  const edited = mergeFiles(files, type({}, "weather/index.ts", "two"), "weather")
  expect(problemsOf(s, { files, problems: [problem] }, edited)).toEqual([])
  expect(problemsOf(undefined, undefined, [])).toEqual([])
})

test("failed tests are problems only for the version they ran on", () => {
  const tests = {
    ranAt: 0,
    treeHash: "t",
    results: [
      { name: "lib/a.ts › ok", ok: true, millis: 1 },
      { name: "lib/a.ts › bad", ok: false, millis: 1, error: "nope" },
      { name: "gone.test.ts › bad", ok: false, millis: 1 },
    ],
  }
  const got = problemsOf({ ...skill("weather"), tests }, undefined, files)
  expect(got.map((p) => p.file)).toEqual(["weather/lib/a.ts", undefined])
  expect(problemsOf({ ...skill("weather"), treeHash: "other", tests }, undefined, files)).toEqual([])
})

test("a review says when a file is not shown whole", () => {
  const small = reviewDiff({ before: "a\nb", after: "a\nc" })
  expect(small.lines.map((l) => l.kind)).toEqual(["context", "remove", "add"])
  expect(small.partial).toBe(false)
  expect(reviewDiff({ before: "", after: "x".repeat(4001) }).partial).toBe(true)
  expect(reviewDiff({ before: "", after: "x\n".repeat(REVIEW_LINES + 1) }).partial).toBe(true)
})

test("a change at the end of a long file is shown", () => {
  const pad = "// padding\n".repeat(REVIEW_LINES * 3)
  const { lines, partial } = reviewDiff({ before: `${pad}safe()\n${pad}`, after: `${pad}evil()\n${pad}` })
  expect(partial).toBe(false)
  expect(lines.filter((l) => l.kind !== "context").map((l) => l.text)).toEqual(["safe()", "evil()"])
  expect(lines.length).toBe(42)
  expect(lines[0]?.newNumber).toBe(REVIEW_LINES * 3 - 19)
})

const reviewed = (path: string, functions: string[]): ReviewFile => ({
  path,
  functions,
  status: "modified",
  before: "a",
  after: "b",
})

test("a file reviewed against two approvals has an entry for each", () => {
  expect(reviewEntries([reviewed("a.ts", ["x", "y"]), reviewed("b.ts", ["x", "y"])]).map((e) => e.label)).toEqual([
    "a.ts",
    "b.ts",
  ])
  const two = reviewEntries([reviewed("a.ts", ["x"]), reviewed("a.ts", ["y"])])
  expect(two.map((e) => e.label)).toEqual(["a.ts (x)", "a.ts (y)"])
  expect(new Set(two.map((e) => e.id)).size).toBe(2)
})

const none = { added: [], removed: [], unchanged: [] }
const waiting = (name: string, approvedAt?: number) => ({ name, approvedAt, needs: none, hosts: none })

test("a review says what it compares with", () => {
  expect(reviewBasis({ functions: [waiting("a"), waiting("b")] })).toBe("first")
  expect(reviewBasis({ functions: [waiting("a", 1), waiting("b", 2)] })).toBe("since")
  expect(reviewBasis({ functions: [waiting("a", 1), waiting("b")] })).toBe("mixed")
})

const fn = (name: string, status: "approved" | "pending", approvedAt?: number): Skill["functions"][number] => ({
  name,
  status,
  approvedAt,
  why: "",
  needs: [],
  risk: [],
  mutates: false,
  approvedNeeds: [],
  newNeeds: [],
  newHosts: [],
})

test("a review is loaded again when other functions wait", () => {
  const keys = [
    [fn("a", "pending", 1), fn("b", "approved", 2)],
    [fn("a", "approved", 3), fn("b", "pending", 2)],
    [fn("a", "approved", 3), fn("b", "pending")],
  ].map((functions) => reviewKey({ ...skill("demo"), functions }))
  expect(new Set(keys).size).toBe(3)
  expect(reviewKey({ ...skill("demo"), functions: [fn("a", "approved", 1)] })).toBe("")
  expect(reviewKey(undefined)).toBe("")
})

const demoWith = (...functions: Skill["functions"]): Skill => ({ ...skill("demo"), functions })

test("a review is outdated when other functions wait or their last approval changed", () => {
  const review = { slug: "demo", treeHash: "t", reviewHash: "r1", functions: [waiting("b", 2)] }
  const same = demoWith(fn("a", "approved", 1), fn("b", "pending", 2))
  expect(reviewOutdated(review, same, undefined)).toBe(false)
  expect(reviewOutdated(review, same, { reviewHash: "r1" })).toBe(false)
  expect(reviewOutdated(review, same, { reviewHash: "r2" })).toBe(true)
  expect(reviewOutdated(review, demoWith(fn("a", "pending"), fn("b", "pending", 2)), undefined)).toBe(true)
  expect(reviewOutdated(review, demoWith(fn("a", "approved", 1), fn("b", "pending")), undefined)).toBe(true)
  expect(reviewOutdated(review, demoWith(fn("a", "approved", 1), fn("b", "approved", 3)), undefined)).toBe(true)
  expect(reviewOutdated(review, { ...same, treeHash: "u" }, undefined)).toBe(true)
})

test("an approval names only what was shown and chosen", () => {
  const review = { treeHash: "t", reviewHash: "r", functions: [waiting("a"), waiting("b")] }
  expect(approveRequest(review, new Set(["b", "other"]))).toEqual({ functions: ["b"], treeHash: "t", reviewHash: "r" })
  expect(approveRequest(review, new Set(["b", "a"])).functions).toEqual(["a", "b"])
})

test("approving waits for the files of the chosen functions", () => {
  const entries = reviewEntries([reviewed("a.ts", ["a"]), reviewed("b.ts", ["a", "b"]), reviewed("c.ts", ["c"])])
  expect(unseenFor(entries, new Set(["0"]), new Set(["a", "b", "c"]))).toBe(2)
  expect(unseenFor(entries, new Set(["0"]), new Set(["b"]))).toBe(1)
  expect(unseenFor(entries, new Set(["0", "1"]), new Set(["a"]))).toBe(0)
  const ok = { outdated: false, problems: 0, chosen: 1, unseen: 0 }
  expect(approveBlocked(ok)).toBeUndefined()
  const reasons = [{ outdated: true }, { problems: 1 }, { chosen: 0 }, { unseen: 2 }].map((s) =>
    approveBlocked({ ...ok, ...s }),
  )
  expect(reasons).not.toContain(undefined)
  expect(new Set(reasons).size).toBe(4)
})

test("permissions are those of the chosen functions", () => {
  const set = (s: Partial<ReviewSet>): ReviewSet => ({ ...none, ...s })
  const review = {
    functions: [
      { name: "a", needs: set({ added: ["sms.send"], removed: ["kv"] }), hosts: none },
      { name: "b", needs: set({ unchanged: ["kv", "sms.send"] }), hosts: set({ added: ["b.example"] }) },
    ],
    declared: none,
  }
  const ids = (...chosen: string[]) => {
    const p = permissionsFor(review, new Set(chosen))
    return [p.added, p.removed, p.unchanged].map((l) => l.map((i) => i.id))
  }
  expect(ids("a", "b")).toEqual([["need:sms.send", "host:b.example"], [], ["need:kv"]])
  expect(ids("a")).toEqual([["need:sms.send"], ["need:kv"], []])
  expect(ids()).toEqual([[], [], []])
  const declared = { added: ["a.b has no network"], removed: ["Runs use a screen"], unchanged: [] }
  const p = permissionsFor({ ...review, declared }, new Set())
  expect([p.added, p.removed, p.unchanged].map((l) => l.map((i) => i.label))).toEqual([
    ["a.b has no network"],
    ["Runs use a screen"],
    [],
  ])
})

const called = (app: string) => (app === "com.example.browser" ? "Chrome" : app)

test("a file that starts a function is said in the owner's words, unless a line fits two hooks", () => {
  const line = "Starts keep on a file of com.example.browser"
  const other = "Starts read on mail from a@shop.example and gives it the text"
  const hook = { on: "file", run: "keep", app: "com.example.browser", kind: "print", type: "application/pdf" } as const
  const mail = { on: "mail", run: "read", from: ["a@shop.example"] } as const
  const declared = { added: [line, other], removed: [], unchanged: [] }
  const words = fileHookWords(declared, [hook, { ...mail, from: [...mail.from] }], called)
  const shown = permissionsFor({ functions: [], declared }, new Set(), words).added.map((x) => x.label)
  expect(shown).toEqual(["When Chrome prints a PDF, it runs keep", other])
  expect(fileHookWords(declared, [hook, { ...hook, kind: "saved" }], called).size).toBe(0)
  expect(fileHookWords({ ...none, added: [line, `${line} too`] }, [hook], called).size).toBe(0)
  expect(fileHookWords(none, [hook], called).size).toBe(0)
})

test("a review that did not load can be retried", () => {
  const error = new Error("offline")
  expect(reviewFailed("demo:t:a@0", { data: undefined, error })).toBe(true)
  expect(reviewFailed("demo:t:a@0", { data: undefined, error: undefined })).toBe(false)
  expect(reviewFailed("demo:t:a@0", { data: {}, error })).toBe(false)
  expect(reviewFailed("", { data: undefined, error })).toBe(false)
})

test("an artifact image holds an object URL only while it is shown", async () => {
  const create = spyOn(URL, "createObjectURL").mockReturnValue("blob:1")
  const revoke = spyOn(URL, "revokeObjectURL").mockImplementation(() => undefined)
  try {
    const bytes = new TextEncoder().encode("hi").buffer
    expect(artifactData("text", bytes)).toEqual({ text: "hi" })
    const { image } = artifactData("png", bytes)
    expect(image?.type).toBe("image/png")
    expect(create).not.toHaveBeenCalled()
    const img = { src: "" }
    const hide = showBlob(img, image ?? new Blob())
    expect(img.src).toBe("blob:1")
    expect(revoke).not.toHaveBeenCalled()
    hide()
    expect(revoke.mock.calls).toEqual([["blob:1"]])
    const source = await Bun.file(new URL("skills-artifacts.tsx", import.meta.url)).text()
    expect(source).not.toContain("createObjectURL")
  } finally {
    create.mockRestore()
    revoke.mockRestore()
  }
})

test("every need the server knows has a readable label", async () => {
  const go = await Bun.file(new URL("../../../internal/skills/skills.go", import.meta.url)).text()
  const list = /var Needs = \[\]string\{([^}]*)\}/.exec(go)?.[1] ?? ""
  const needs = [...list.matchAll(/"([^"]+)"/g)].map((m) => m[1] ?? "")
  expect(needs.length).toBeGreaterThan(10)
  expect(needs.filter((n) => !Object.hasOwn(needKeys, n))).toEqual([])
  const p = permissionsOf(
    {
      added: [
        "sms.send",
        "apps:*",
        "apps:com.example.a",
        "appdata:com.example.a",
        "db:read:parcels",
        "mcp:notes",
        "odd",
        "stash.otp:bank",
      ],
      removed: ["kv"],
      unchanged: [],
    },
    { added: ["*.example.com"], removed: [], unchanged: ["api.example.com"] },
  )
  expect(p.added.map((x) => x.label)).toEqual([
    "Send text messages",
    "Open and stop any app",
    "Open and stop com.example.a",
    "Read the databases of com.example.a",
    "Read the database of parcels",
    "Call the tools of your MCP server notes",
    "odd",
    "Generate codes from the Stash entry bank",
    "Connect to any subdomain of example.com",
  ])
  expect(p.added.map((x) => x.risky ?? false)).toEqual([true, true, false, true, true, true, false, true, false])
  expect(p.removed.map((x) => x.id)).toEqual(["need:kv"])
  expect(p.unchanged.map((x) => x.label)).toEqual(["Connect to api.example.com"])
})

test("each mirror failure has its own text", () => {
  const cases = [
    [409, "rejected: the remote branch has commits", "rejected"],
    [409, "hostKeyChanged: differs", "hostKeyChanged"],
    [502, "refused: the key", "auth"],
    [502, "notFound: none", "notFound"],
    [502, "unreachable: no", "unreachable"],
    [502, "failed: the push failed", "failed"],
    [504, "timeout: slow", "timeout"],
    [409, "changed: push again", "changed"],
    [409, "running: another push", "running"],
    [409, "no remote is configured", "notConfigured"],
    [409, "the skills repository has no commits yet", "noCommits"],
    [422, "invalid skill: remote url must use ssh", "invalidUrl"],
    [422, "invalid skill: branch name", "invalidBranch"],
    [503, "the Stash is unavailable", "stash"],
    [500, "boom", "unknown"],
  ] as const
  const texts = new Set<string>()
  for (const [status, detail, want] of cases) {
    expect(remoteProblem(status, detail)).toBe(want)
    expect(has(`skillsp.remote.error.${want}`)).toBe(true)
    texts.add(remoteError(new ApiError(status, detail)))
  }
  expect(texts.size).toBe(cases.length)
})

test("a review conflict reads as a changed skill", () => {
  expect(reviewError(new ApiError(409, "x"))).toContain("changed")
  expect(reviewError(new ApiError(409, "the waiting functions were never approved"))).toBe(
    "Nothing to discard to: the waiting functions were never approved. Restore an older version from the history instead.",
  )
  expect(reviewError(new ApiError(500, "boom"))).toBe("boom")
})

test("commits show as not pushed only when a mirror exists", () => {
  const list = [{ hash: "abc", message: "m", author: "Owner", at: 5, pushed: false }]
  expect(commitsOf(list, (at) => `t${at}`)[0]).toMatchObject({
    authorKind: "person",
    timeText: "t5",
    pushed: undefined,
  })
  expect(commitsOf(list, String, true)[0]?.pushed).toBe(false)
})

test("gateFailure picks the reasons of an approval a gate refused", () => {
  expect(gateFailure(new ApiError(422, "tests failed: claim"))).toBe("tests failed: claim")
  expect(gateFailure(new ApiError(422, ""))).toBe("The checks did not pass, so the change was not approved")
  expect(gateFailure(new ApiError(409, "changed"))).toBeUndefined()
  expect(gateFailure(new Error("x"))).toBeUndefined()
})

test("skill routes", () => {
  const cases: [string | undefined, string | undefined][] = [
    [undefined, undefined],
    ["", undefined],
    ["hi", "hi"],
    ["hi/index.ts", "hi"],
    ["Bad Slug", undefined],
    ["../etc", undefined],
  ]
  for (const [rest, slug] of cases) expect(skillRoute(rest)).toBe(slug)
  expect(skillPath("hi")).toBe("/skills/hi")
  expect(skillPath(undefined)).toBe("/skills")
  expect(skillRoute(skillPath("my-skill").slice("/skills/".length))).toBe("my-skill")
})

test("footprintLines lists only what the delete removes", () => {
  const f = {
    slug: "lt-iki-app",
    app: "lt.iki.app",
    code: true,
    functions: ["refresh"],
    drafts: 0,
    tasks: ["Morning", "Evening"],
    walletItems: 3,
    sealedCodes: 0,
    widgets: [],
    assets: 0,
    data: [{ name: "points.db", bytes: 10 }],
    storage: 2,
    storageBytes: 20,
  }
  expect(footprintLines(f)).toEqual(["1 function", "2 tasks", "3 Wallet items", "1 database", "2 stored files"])
})

test("every kind of module has its own name", () => {
  const names = (["app", "browser", "workflow", "widget", "service"] as const).map((kind) => kindLabel({ kind }))
  expect(names).toEqual(["App skill", "Browser skill", "Workflow", "Widget module", "Service"])
})

test("editingNotice offers the owner to take over or to finish", () => {
  const editing = { actor: "agent:tok_1", by: "Claude Code", background: false, since: 1, until: 2 }
  const base = { slug: "weather", kind: "workflow" } as Skill
  expect(editingNotice(base)).toBeUndefined()
  expect(editingNotice({ ...base, editing })?.title).toContain("Claude Code is editing")
  expect(editingNotice({ ...base, editing })?.action).toBe("take")
  expect(editingNotice({ ...base, editing: { ...editing, background: true } })?.title).toContain("in the background")
  expect(editingNotice({ ...base, editing: { ...editing, actor: "owner", by: "You" } })?.action).toBe("end")
})

test("stateNotice speaks only for paused and held skills", () => {
  const base = { slug: "lt-iki-app", app: "lt.iki.app", state: "active" } as Skill
  expect(stateNotice(base)).toBeUndefined()
  expect(stateNotice({ ...base, state: "paused" })).toContain("lt.iki.app is not installed on the phone")
  expect(stateNotice({ ...base, state: "held" })).toContain("different signing key")
  expect(stateNotice({ ...base, app: undefined, state: "paused" })).toBeUndefined()
})

const by = (r: Partial<SkillRun>) => startedBy({ callerKind: "owner", caller: "Owner", profile: 0, ...r })

test("a run names who started it, and the profile it ran in", () => {
  expect(by({})).toBe("You")
  expect(by({ callerKind: "agent", caller: "Built-in agent" })).toBe("Agent")
  expect(by({ callerKind: "agent", caller: "Built-in agent", event: "message" })).toBe("Agent")
  expect(by({ callerKind: "task", caller: "Morning promos" })).toBe("Task: Morning promos")
  expect(by({ callerKind: "task", caller: "" })).toBe("Task")
  expect(by({ callerKind: "task", caller: "New mail", event: "mail" })).toBe("Event: New mail")
  expect(by({ callerKind: "visitor", caller: "Call the bank" })).toBe("Visitor")
  expect(by({ callerKind: "something new" })).toBe("Popcan")
  expect(by({ profile: 10 })).toMatch(/^You, .*10/)
})

test("a file of a skill has an address of its own", () => {
  expect(filePath("shop/lib/a b.ts")).toBe("/skills/shop/lib/a%20b.ts")
  expect(placeOf(filePath("shop/lib/a b.ts"))).toEqual({ slug: "shop", file: "shop/lib/a b.ts" })
  expect(placeOf("/skills/shop")).toEqual({ slug: "shop", file: undefined })
  expect(placeOf("/skills")).toEqual({ slug: undefined, file: undefined })
  expect(placeOf("/agent-data")).toBeUndefined()
  expect(fileRoute("../x/y")).toBeUndefined()
  expect(shownSkill([skill("a"), skill("b")], "b")?.slug).toBe("b")
  expect(shownSkill([skill("a"), skill("b")], undefined)?.slug).toBe("a")
})

test("the editor shows the file asked for, then the last one, then the start of the skill", () => {
  const all = [{ path: "index.ts" }, { path: "a.ts" }, { path: "b.ts" }]
  expect(openFiles("s", all, [], undefined, undefined)).toEqual({ file: "s/index.ts", tabs: ["s/index.ts"] })
  expect(openFiles("s", all, ["s/a.ts", "other/x.ts"], "s/b.ts", undefined)).toEqual({
    file: "s/b.ts",
    tabs: ["s/a.ts", "s/b.ts"],
  })
  expect(openFiles("s", all, ["s/a.ts", "s/b.ts"], undefined, "s/b.ts").file).toBe("s/b.ts")
  expect(openFiles("s", all, ["s/a.ts"], "s/gone.ts", "s/gone.ts").file).toBe("s/a.ts")
  expect(openFiles("s", [{ path: "index.tsx" }], [], undefined, undefined).file).toBe("s/index.tsx")
  expect(openFiles("s", [], [], undefined, undefined)).toEqual({ file: undefined, tabs: [] })
  expect(afterClose(["a", "b", "c"], "b")).toBe("c")
  expect(afterClose(["a", "b"], "b")).toBe("a")
  expect(afterClose(["a"], "a")).toBeUndefined()
})

test("what is typed stands over the saved files", () => {
  const w = workOf("weather", files, type({}, "weather/index.ts", "two"))
  expect([...w.statuses]).toEqual([["weather/index.ts", "modified"]])
  expect(w.base.get("weather/index.ts")).toBe("one")
  expect(w.current.find((f) => f.path === "index.ts")?.content).toBe("two")
  expect(w.conflicts).toEqual([])
})

test("the phone beside the code follows the run at work", () => {
  expect(watchedRun([run])).toBeUndefined()
  expect(watchedRun([run, { ...run, id: "run_2", status: "running", display: 7 }])?.display).toBe(7)
})

test("a run just started shows its own output before the list has it", () => {
  const fresh = { ...run, id: "run_9", status: "queued" as const }
  expect(shownRun([run], run.skill, "run_9", fresh)?.id).toBe("run_9")
  expect(shownRun([run, { ...fresh, status: "done" }], run.skill, "run_9", fresh)?.status).toBe("done")
  expect(shownRun([run], "other", "run_9", fresh)?.id).toBe(run.id)
  expect(shownRun([run], run.skill, undefined, undefined)?.id).toBe(run.id)
})
