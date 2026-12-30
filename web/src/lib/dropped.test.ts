import { expect, test } from "bun:test"
import { chosenFiles, droppedFiles } from "./dropped"

const file = (name: string) => new File(["x"], name)
const fileEntry = (name: string) => ({
  name,
  isFile: true,
  isDirectory: false,
  file: (done: (f: File) => void) => done(file(name)),
})
const folder = (name: string, inner: unknown[]) => ({
  name,
  isFile: false,
  isDirectory: true,
  createReader: () => {
    const left = [...inner]
    return { readEntries: (done: (e: unknown[]) => void) => done(left.splice(0, 1)) }
  },
})
const data = (entries: unknown[]) =>
  ({ items: entries.map((e) => ({ webkitGetAsEntry: () => e })), files: [] }) as unknown as DataTransfer

test("a dropped folder brings all that is in it, but not its git", async () => {
  const found = await droppedFiles(
    data([
      fileEntry("a.conf"),
      folder("conf", [fileEntry("b"), folder("deep", [fileEntry("c")]), fileEntry(".DS_Store")]),
      folder(".git", [fileEntry("config")]),
    ]),
  )
  expect(found.map((f) => f.path)).toEqual(["a.conf", "conf/b", "conf/deep/c"])
})

test("chosen files keep the folder they came from", () => {
  const inner = file("b")
  Object.defineProperty(inner, "webkitRelativePath", { value: "conf/b" })
  const git = file("HEAD")
  Object.defineProperty(git, "webkitRelativePath", { value: "conf/.git/HEAD" })
  expect(chosenFiles([git, file("a"), inner] as unknown as FileList).map((f) => f.path)).toEqual(["a", "conf/b"])
  expect(chosenFiles(null)).toEqual([])
})
