import { expect, test } from "bun:test"
import { permitted } from "./licences"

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
