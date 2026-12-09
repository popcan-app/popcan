import { expect, test } from "bun:test"
import { parseTree, permitted, refused, render } from "./licences"

test("permissive expressions pass", () => {
  for (const e of [
    "MIT",
    "MIT/Apache-2.0",
    "Apache-2.0 AND ISC",
    "(MIT OR Apache-2.0) AND Unicode-3.0",
    "GPL-3.0-only OR MIT",
    "Apache-2.0 WITH LLVM-exception",
  ]) {
    expect(permitted(e)).toBe(true)
  }
})

test("copyleft, unknown and malformed expressions are refused", () => {
  for (const e of [
    "",
    "GPL-3.0-only",
    "MPL-2.0",
    "LGPL-2.1-or-later",
    "MIT AND GPL-2.0-only",
    "(MIT OR Apache-2.0) AND MPL-2.0",
    "GPL-2.0-only WITH Classpath-exception-2.0",
    "(MIT",
    "MIT)",
    "MIT Apache-2.0",
  ]) {
    expect(permitted(e)).toBe(false)
  }
})

test("the tree is deduplicated and sorted", () => {
  const crates = parseTree(
    "popcan-link v0.1.0 (/src)|Apache-2.0\nb v1.0.0|MIT\na v2.0.0 (proc-macro)|GPL-3.0-only\nb v1.0.0|MIT (*)\n\na v1.0.0|\n",
  )
  expect(render(crates)).toBe("a v1.0.0 \na v2.0.0 GPL-3.0-only\nb v1.0.0 MIT\n")
  expect(refused(crates).map((c) => c.version)).toEqual(["v1.0.0", "v2.0.0"])
})
