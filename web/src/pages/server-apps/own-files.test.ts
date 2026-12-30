import { expect, test } from "bun:test"
import type { ServerAppFileChange, ServerAppOwnFile } from "../../api/api.gen"
import {
  changesOf,
  cleanName,
  idsAt,
  nameFault,
  nextNew,
  ownNow,
  rebased,
  renamed,
  treeOf,
  withEdit,
  withoutFile,
  withoutText,
  type OwnEdits,
} from "./own-files"

const kept = (...paths: string[]): ServerAppOwnFile[] =>
  paths.map((path) => ({ path, size: 1, text: true, run: false, used: false, fill: false }))

/** What the server does with the changes: in their order, and a taken name is an error. */
function applied(paths: readonly string[], changes: readonly ServerAppFileChange[]) {
  const files = new Map(paths.map((p) => [p, p]))
  for (const c of changes) {
    if (c.do === "remove") files.delete(c.path)
    if (c.do === "put") files.set(c.path, c.text ?? c.upload ?? "")
    if (c.do === "rename") {
      if (files.has(c.to ?? "")) throw new Error(`${c.to} is taken`)
      files.set(c.to ?? "", files.get(c.path) ?? "")
      files.delete(c.path)
    }
  }
  return Object.fromEntries([...files].toSorted(([a], [b]) => (a < b ? -1 : 1)))
}

test("no file lies where agents look for directions", () => {
  for (const path of ["a/CLAUDE.md", ".claude/settings.json", "x/.Agents/rules/a.md", "skills/a/SKILL.md", ".mcp.json"])
    expect(nameFault(path, [])).toBe("serverapps.files.name.kept")
  for (const path of ["claude.conf", ".config/mcp.json"]) expect(nameFault(path, [])).toBeUndefined()
})

test("two files change their names with each other", () => {
  const edits: OwnEdits = { a: { path: "b" }, b: { path: "a" }, c: { path: "d", text: "new" }, d: { removed: true } }
  expect(applied(["a", "b", "c", "d"], changesOf(kept("a", "b", "c", "d"), edits))).toEqual({
    a: "b",
    b: "a",
    d: "new",
  })
})

test("a chain of names needs no name in between", () => {
  const changes = changesOf(kept("a", "b"), { a: { path: "b" }, b: { path: "c" } })
  expect(changes).toEqual([
    { do: "rename", path: "b", to: "c" },
    { do: "rename", path: "a", to: "b" },
  ])
})

test("a folder takes its files along, and going back leaves no edit", () => {
  const files = kept("conf/a", "conf/b", "confetti")
  const edits = renamed({}, ownNow(files, {}), "conf", "etc")
  expect(ownNow(files, edits).map((f) => f.path)).toEqual(["confetti", "etc/a", "etc/b"])
  expect(renamed(edits, ownNow(files, edits), "etc", "conf")).toEqual({})
  expect(idsAt(ownNow(files, edits), "etc")).toEqual(["conf/a", "conf/b"])
})

test("new files, marks and text go out as they are", () => {
  let edits: OwnEdits = { [nextNew({})]: { path: "run.sh", text: "#!/bin/sh\n" } }
  edits = withEdit(edits, "a", { run: true })
  expect(ownNow(kept("a"), edits)).toMatchObject([
    { path: "a", run: true, state: "changed" },
    { path: "run.sh", run: true, state: "new", size: 10 },
  ])
  expect(changesOf(kept("a"), edits)).toEqual([
    { do: "mark", path: "a", run: true },
    { do: "put", path: "run.sh", text: "#!/bin/sh\n" },
  ])
  expect(withoutText(withEdit(edits, "a", { text: "x" }), "a")).toEqual(edits)
  expect(withoutFile(edits, "new:1")).toEqual({ a: { run: true } })
})

test("a new content is sent anew", () => {
  const sent = withEdit({}, "a", { blob: new Blob(["x"]), upload: { app: "notes", id: "u1" } })
  expect(withEdit(sent, "a", { blob: new Blob(["y"]) })["a"]?.upload).toBeUndefined()
  expect(withEdit(sent, "a", { text: "y" })["a"]).toEqual({ text: "y" })
})

test("what somebody else removed stays when it has a content of the owner", () => {
  const edits: OwnEdits = { a: { text: "mine" }, b: { path: "c" }, "new:1": { path: "n", text: "" } }
  expect(rebased(kept(), edits)).toEqual({ "new:1": { path: "n", text: "" }, "new:2": { path: "a", text: "mine" } })
})

test("names a file cannot have", () => {
  const cases: [string, string | undefined][] = [
    ["app.conf", undefined],
    [".env", undefined],
    ["conf/site 1.conf", undefined],
    ["", "empty"],
    ["conf/", "empty"],
    ["x".repeat(201), "long"],
    ["налаштування.conf", "letters"],
    ["a:b", "signs"],
    ["$HOME", "signs"],
    ["../a", "signs"],
    ["/a", "signs"],
    ["a//b", "signs"],
    ["a.", "signs"],
    [".gitignore", "kept"],
    ["x/node_modules/a", "kept"],
    ["claude.md", "kept"],
    ["Conf/A", "taken"],
    ["conf", "taken"],
    ["conf/a/b", "taken"],
  ]
  for (const [name, fault] of cases)
    expect([name, nameFault(name, ["conf/a"])]).toEqual([name, fault && `serverapps.files.name.${fault}`] as never)
})

test("a file goes into an empty folder and never takes its name", () => {
  expect(nameFault("conf/a", [], ["conf"])).toBeUndefined()
  expect(nameFault("Conf", [], ["conf/deep"])).toBe("serverapps.files.name.taken")
})

test("a cleaned name is one a file can have", () => {
  expect(cleanName("Größe & Maße.conf")).toBe("Gro-e & Ma-e.conf")
  for (const name of ["é/ü?.txt ", "a:b|c", "..a../b", " x"]) expect(nameFault(cleanName(name), [])).toBeUndefined()
})

test("the tree has folders first, also empty ones", () => {
  const tree = treeOf(ownNow(kept("z", "conf/a"), {}), ["conf/empty"])
  expect(tree.map((n) => n.name)).toEqual(["conf", "z"])
  expect(tree[0]?.children?.map((n) => n.name)).toEqual(["empty", "a"])
})
